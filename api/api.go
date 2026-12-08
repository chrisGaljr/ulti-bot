// Package api serves the Ulti bot over HTTP/JSON for web and mobile clients.
// It is a thin HTTP layer: the JSON format is package wire and the logic is
// package service, both shared with the command line.
//
//	GET  /api/v1/health        liveness, model status
//	GET  /api/v1/meta          codes of cards, suits, components, bids
//	POST /api/v1/bot/decision  stateless bot decision (wire.DecisionRequest)
//	POST /api/v1/sim           bot-only simulation (wire.SimRequest)
//
// Security is deliberately minimal for now (CORS allow-list, body size limit,
// simulation size limit, concurrency limit, per-request time limit). Authentication, rate limiting
// and TLS are meant to be added in front of / around Handler later.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"slices"
	"time"

	"ulti/bot"
	"ulti/service"
	"ulti/wire"
)

// Config configures the API.
type Config struct {
	Model          *bot.Model    // learned model (nil: none)
	AllowedOrigins []string      // CORS origins; "*" allows any; empty: no CORS headers
	MaxSimDeals    int           // largest simulation accepted (default 2000)
	MaxSimLogs     int           // most deal logs one simulation may return (default 20)
	MaxBodyBytes   int64         // largest request body (default 1 MiB)
	MaxConcurrent  int           // CPU-heavy requests running at once (default: CPUs)
	RequestTimeout time.Duration // time limit for a CPU-heavy request, queueing included (default 60s)
	Logger         *log.Logger   // request log (nil: no logging)
}

type server struct {
	cfg        Config
	slot       chan struct{} // semaphore for decisions and simulations
	simWorkers int           // worker goroutines per simulation
}

// Handler returns the API's HTTP handler.
func Handler(cfg Config) http.Handler {
	if cfg.MaxSimDeals <= 0 {
		cfg.MaxSimDeals = 2000
	}
	if cfg.MaxSimLogs <= 0 {
		cfg.MaxSimLogs = 20
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 1 << 20
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = runtime.NumCPU()
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 60 * time.Second
	}
	// Share the CPUs among the simulations that may run at once, so that
	// MaxConcurrent bounds the busy goroutines and not only the requests.
	s := &server{cfg: cfg, slot: make(chan struct{}, cfg.MaxConcurrent),
		simWorkers: max(1, runtime.NumCPU()/cfg.MaxConcurrent)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/meta", s.meta)
	mux.HandleFunc("POST /api/v1/bot/decision", s.decision)
	mux.HandleFunc("POST /api/v1/sim", s.sim)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint: "+r.Method+" "+r.URL.Path)
	})
	return s.recoverer(s.logger(s.cors(mux)))
}

// ---------- handlers ----------

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "model_loaded": s.cfg.Model != nil})
}

func (s *server) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, wire.Meta())
}

func (s *server) decision(w http.ResponseWriter, r *http.Request) {
	var req wire.DecisionRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.RequestTimeout)
	defer cancel()
	if !s.acquire(ctx, w) {
		return
	}
	defer s.release()
	resp, err := wire.Decide(req, s.cfg.Model)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) sim(w http.ResponseWriter, r *http.Request) {
	var req wire.SimRequest
	if !s.decode(w, r, &req) {
		return
	}
	p := req.Params()
	if p.N > s.cfg.MaxSimDeals {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("at most %d deals can be simulated (n)", s.cfg.MaxSimDeals))
		return
	}
	if p.Verbose > s.cfg.MaxSimLogs {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("at most %d deal logs can be returned (verbose)", s.cfg.MaxSimLogs))
		return
	}
	p.Workers = s.simWorkers
	if req.UseModel {
		if s.cfg.Model == nil {
			writeError(w, http.StatusBadRequest, "bad_request", "no learned model is loaded on the server")
			return
		}
		p.Model = s.cfg.Model
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.RequestTimeout)
	defer cancel()
	if !s.acquire(ctx, w) {
		return
	}
	defer s.release()
	rep, err := service.Simulate(ctx, p)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, wire.NewSimResponse(rep))
}

// ---------- helpers ----------

// decode reads a JSON body strictly (unknown fields are errors).
func (s *server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_json", "invalid JSON: "+err.Error())
		return false
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, "bad_json", "invalid JSON: more than one value in the body")
		return false
	}
	return true
}

// acquire waits for a free slot for CPU-heavy work, until ctx ends.
func (s *server) acquire(ctx context.Context, w http.ResponseWriter) bool {
	select {
	case s.slot <- struct{}{}:
		return true
	case <-ctx.Done():
		writeError(w, http.StatusServiceUnavailable, "busy", "the server is busy, try again")
		return false
	}
}

func (s *server) release() { <-s.slot }

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b errorBody
	b.Error.Code, b.Error.Message = code, msg
	writeJSON(w, status, b)
}

// writeServiceError maps service errors to HTTP: game-rule violations are
// 422 with the Hungarian (player-facing) message, malformed input is 400,
// a time-out 503, anything else 500 with a generic message (the error itself
// is only logged, as it may expose internal details).
func (s *server) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var in *service.InputError
	var rule *service.RuleError
	switch {
	case errors.As(err, &rule):
		writeError(w, http.StatusUnprocessableEntity, "rule_violation", rule.Msg)
	case errors.As(err, &in):
		writeError(w, http.StatusBadRequest, "bad_request", in.Msg)
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusServiceUnavailable, "timeout", "the request took too long; try a smaller one")
	case errors.Is(err, context.Canceled):
		writeError(w, http.StatusServiceUnavailable, "canceled", "the request was canceled")
	default:
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("error: %s %s: %v", r.Method, r.URL.Path, err)
		}
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// ---------- middleware ----------

func (s *server) cors(next http.Handler) http.Handler {
	allowAll := slices.Contains(s.cfg.AllowedOrigins, "*")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (allowAll || slices.Contains(s.cfg.AllowedOrigins, origin)) {
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *server) logger(next http.Handler) http.Handler {
	if s.cfg.Logger == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t0 := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.cfg.Logger.Printf("%s %s %d %v", r.Method, r.URL.Path, sw.status, time.Since(t0).Round(time.Millisecond))
	})
}

func (s *server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("panic: %s %s: %v", r.Method, r.URL.Path, v)
				}
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
