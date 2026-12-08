package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ulti/wire"
)

func do(t *testing.T, h http.Handler, method, path, body string, hdr map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: not JSON: %s", method, path, raw)
		}
	}
	return res, out
}

func TestEndpoints(t *testing.T) {
	h := Handler(Config{AllowedOrigins: []string{"https://app.example"}, MaxSimDeals: 10})

	res, body := do(t, h, "GET", "/api/v1/health", "", nil)
	if res.StatusCode != 200 || body["status"] != "ok" {
		t.Errorf("health: %d %v", res.StatusCode, body)
	}

	res, body = do(t, h, "GET", "/api/v1/meta", "", nil)
	if res.StatusCode != 200 || len(body["cards"].([]any)) != 32 || len(body["bids"].([]any)) != 54 {
		t.Errorf("meta: %d", res.StatusCode)
	}

	// First bidder (dealer 0 → seat 1) with 12 cards.
	dec := `{"decision":"bid","seat":1,"dealer":0,"hand":[0,1,2,3,7,15,14,13,23,22,31,30],"fast":true,"seed":3}`
	res, body = do(t, h, "POST", "/api/v1/bot/decision", dec, nil)
	if res.StatusCode != 200 || body["bid"] == nil || len(body["discard"].([]any)) != 2 {
		t.Errorf("decision: %d %v", res.StatusCode, body)
	}
	// Same as the command line / service.
	var req wire.DecisionRequest
	json.Unmarshal([]byte(dec), &req)
	want, _ := wire.Decide(req, nil)
	if int(body["bid"].(map[string]any)["id"].(float64)) != want.Bid.ID {
		t.Errorf("API and service disagree")
	}

	// A game-rule problem: 422, code rule_violation, Hungarian message.
	res, body = do(t, h, "POST", "/api/v1/bot/decision", `{"decision":"play","seat":1}`, nil)
	if e, _ := body["error"].(map[string]any); res.StatusCode != 422 || e["code"] != "rule_violation" ||
		!strings.Contains(e["message"].(string), "lejátszás") {
		t.Errorf("rule violation: %d %v", res.StatusCode, body)
	}
	// A malformed request: 400, English message.
	res, body = do(t, h, "POST", "/api/v1/bot/decision", `{"decision":"play","seat":1,"hand":[99]}`, nil)
	if e, _ := body["error"].(map[string]any); res.StatusCode != 400 || e["code"] != "bad_request" ||
		!strings.Contains(e["message"].(string), "invalid card id") {
		t.Errorf("bad input: %d %v", res.StatusCode, body)
	}
	res, _ = do(t, h, "POST", "/api/v1/bot/decision", `{"decision":"bid","oops":1}`, nil)
	if res.StatusCode != 400 {
		t.Errorf("unknown field: %d", res.StatusCode)
	}
	res, _ = do(t, h, "POST", "/api/v1/bot/decision", `{bad`, nil)
	if res.StatusCode != 400 {
		t.Errorf("bad json: %d", res.StatusCode)
	}

	res, body = do(t, h, "POST", "/api/v1/sim", `{"n":4,"seed":5,"fast":true,"verbose":1}`, nil)
	if res.StatusCode != 200 || body["deals"].(float64) != 4 || body["text"] == "" || len(body["logs"].([]any)) != 1 {
		t.Errorf("sim: %d %v", res.StatusCode, body)
	}
	res, _ = do(t, h, "POST", "/api/v1/sim", `{"n":11}`, nil)
	if res.StatusCode != 400 {
		t.Errorf("sim over limit: %d", res.StatusCode)
	}
	res, _ = do(t, h, "POST", "/api/v1/sim", `{"n":1,"verbose":21}`, nil)
	if res.StatusCode != 400 {
		t.Errorf("sim with too many logs: %d", res.StatusCode)
	}
	res, _ = do(t, h, "POST", "/api/v1/sim", `{"n":1,"use_model":true}`, nil)
	if res.StatusCode != 400 {
		t.Errorf("sim with missing model: %d", res.StatusCode)
	}

	res, _ = do(t, h, "GET", "/nope", "", nil)
	if res.StatusCode != 404 {
		t.Errorf("unknown path: %d", res.StatusCode)
	}

	// CORS: allowed origin gets headers, preflight answered, others get none.
	res, _ = do(t, h, "OPTIONS", "/api/v1/bot/decision", "", map[string]string{
		"Origin": "https://app.example", "Access-Control-Request-Method": "POST"})
	if res.StatusCode != 204 || res.Header.Get("Access-Control-Allow-Origin") != "https://app.example" {
		t.Errorf("preflight: %d %v", res.StatusCode, res.Header)
	}
	res, _ = do(t, h, "GET", "/api/v1/health", "", map[string]string{"Origin": "https://evil.example"})
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("foreign origin allowed")
	}
}

func TestBodyLimit(t *testing.T) {
	h := Handler(Config{MaxBodyBytes: 100})
	res, _ := do(t, h, "POST", "/api/v1/bot/decision", `{"decision":"`+strings.Repeat("x", 200)+`"}`, nil)
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("got %d", res.StatusCode)
	}
}

func TestTimeout(t *testing.T) {
	h := Handler(Config{RequestTimeout: time.Nanosecond})
	res, body := do(t, h, "POST", "/api/v1/sim", `{"n":2000}`, nil)
	if e, _ := body["error"].(map[string]any); res.StatusCode != http.StatusServiceUnavailable || e["code"] == nil {
		t.Errorf("got %d %v", res.StatusCode, body)
	}
}

func TestInternalErrorIsGeneric(t *testing.T) {
	s := &server{}
	rec := httptest.NewRecorder()
	s.writeServiceError(rec, httptest.NewRequest("POST", "/api/v1/sim", nil), errors.New("secret detail"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}
