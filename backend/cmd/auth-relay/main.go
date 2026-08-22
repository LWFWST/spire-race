package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"spirerace/backend/internal/steamrelay"
)

type relayServer struct {
	secret []byte
	client *http.Client
	mu     sync.Mutex
	seen   map[string]time.Time
}

func main() {
	address := env("SPIRE_RACE_RELAY_ADDR", ":8081")
	secret := []byte(strings.TrimSpace(os.Getenv("SPIRE_RACE_RELAY_SECRET")))
	if len(secret) < 32 {
		slog.Error("SPIRE_RACE_RELAY_SECRET must contain at least 32 characters")
		os.Exit(1)
	}
	relay := &relayServer{secret: secret, client: &http.Client{Timeout: 15 * time.Second}, seen: make(map[string]time.Time)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /verify", relay.verify)
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		slog.Info("Steam verification relay listening", "address", address)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("relay failed", "error", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
}

func (relay *relayServer) verify(writer http.ResponseWriter, request *http.Request) {
	request.Body = http.MaxBytesReader(writer, request.Body, 96*1024)
	var payload steamrelay.VerifyRequest
	if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	now := time.Now().UTC()
	if err := steamrelay.ValidateRequest(payload, now, relay.secret); err != nil {
		writeJSON(writer, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if !relay.claimNonce(payload.Nonce, now) {
		writeJSON(writer, http.StatusConflict, steamrelay.NewResponse(payload.Nonce, false, "replayed request", now, relay.secret))
		return
	}
	upstreamRequest, err := http.NewRequestWithContext(request.Context(), http.MethodPost, "https://steamcommunity.com/openid/login", strings.NewReader(payload.Form))
	if err != nil {
		writeJSON(writer, http.StatusBadGateway, steamrelay.NewResponse(payload.Nonce, false, "Steam request creation failed", now, relay.secret))
		return
	}
	upstreamRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := relay.client.Do(upstreamRequest)
	if err != nil {
		writeJSON(writer, http.StatusBadGateway, steamrelay.NewResponse(payload.Nonce, false, "Steam verification unavailable", time.Now().UTC(), relay.secret))
		return
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 32*1024))
	if err != nil {
		writeJSON(writer, http.StatusBadGateway, steamrelay.NewResponse(payload.Nonce, false, "Steam response read failed", time.Now().UTC(), relay.secret))
		return
	}
	valid := response.StatusCode == http.StatusOK && openIDValid(string(body))
	writeJSON(writer, http.StatusOK, steamrelay.NewResponse(payload.Nonce, valid, "", time.Now().UTC(), relay.secret))
}

func (relay *relayServer) claimNonce(nonce string, now time.Time) bool {
	relay.mu.Lock()
	defer relay.mu.Unlock()
	for value, created := range relay.seen {
		if now.Sub(created) > 5*time.Minute {
			delete(relay.seen, value)
		}
	}
	if _, exists := relay.seen[nonce]; exists {
		return false
	}
	relay.seen[nonce] = now
	return true
}

func openIDValid(body string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "is_valid:true" {
			return true
		}
	}
	return false
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
