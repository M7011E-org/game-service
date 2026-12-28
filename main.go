package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/M7011E-org/game-service/server"
)

//go:embed form.html
var formHTML []byte

type Config struct {
	Addr     string
	TokenTTL time.Duration
}

type ServerStatus struct {
	mu      sync.RWMutex
	running string // starting, running, closed
}

func (s *ServerStatus) set(status string) {
	s.mu.Lock()
	s.running = status
	s.mu.Unlock()
	log.Printf("server status: %s", status)
}

func (s *ServerStatus) get() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

type statusResponse struct {
	Status string `json:"status"`
}

func main() {
	cfg := parseConfig()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}

func parseConfig() Config {
	var cfg Config
	flag.StringVar(&cfg.Addr, "addr", ":8080", "address to listen on")
	flag.DurationVar(&cfg.TokenTTL, "token-ttl", 60*time.Second, "unused join token lifetime")
	flag.Parse()
	return cfg
}

func run(ctx context.Context, cfg Config) error {
	status := &ServerStatus{}
	status.set("starting")

	api := server.NewHandler(cfg.TokenTTL)
	mux := http.NewServeMux()
	mux.Handle("/games", api)
	mux.Handle("/ws", api)
	mux.Handle("/healthz", api)
	mux.HandleFunc("GET /status", statusHandler(status))
	mux.HandleFunc("/", metaHandler)

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(listener)
	}()
	status.set("running")
	log.Printf("listening on %s", listener.Addr())

	select {
	case err := <-errCh:
		status.set("closed")
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		status.set("closed")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return err
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func metaHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(formHTML)
}

func statusHandler(status *ServerStatus) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(statusResponse{Status: status.get()})
	}
}
