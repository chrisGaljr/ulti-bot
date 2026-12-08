package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ulti/api"
)

// serve runs the HTTP API (see package api) until interrupted.
func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "address to listen on")
	modelPath := fs.String("model", defaultModel, "learned model file, read-only (\"\" = none)")
	cors := fs.String("cors", "*", "allowed CORS origins, comma separated (\"*\" = any, \"\" = no CORS)")
	maxSim := fs.Int("max-sim", 2000, "most deals one simulation request may ask for")
	maxConc := fs.Int("max-concurrent", 0, "CPU-heavy requests computed at once (0 = number of CPUs)")
	timeout := fs.Duration("timeout", 60*time.Second, "time limit for a decision or simulation request, queueing included")
	fs.Parse(args)

	var origins []string
	for _, o := range strings.Split(*cors, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	logger := log.New(os.Stderr, "ulti-api ", log.LstdFlags)
	srv := &http.Server{
		Addr: *addr,
		Handler: api.Handler(api.Config{
			Model: loadModel(*modelPath), AllowedOrigins: origins, MaxSimDeals: *maxSim,
			MaxConcurrent: *maxConc, RequestTimeout: *timeout, Logger: logger,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Counted from the end of the headers: reading the body (ReadTimeout),
		// the request's own time limit, then 30s to write the response. A
		// client that stops reading is cut off after that.
		WriteTimeout: 30*time.Second + *timeout + 30*time.Second,
		IdleTimeout:  2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	logger.Printf("listening on %s (model: %q, CORS: %q)", *addr, *modelPath, *cors)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}
