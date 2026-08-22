package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"spirerace/backend/internal/anticheat"
	"spirerace/backend/internal/auth"
	"spirerace/backend/internal/config"
	"spirerace/backend/internal/evidence"
	"spirerace/backend/internal/httpapi"
	"spirerace/backend/internal/matchmaking"
	"spirerace/backend/internal/rating"
	"spirerace/backend/internal/realtime"
	"spirerace/backend/internal/store"
)

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var repository store.Repository = store.NewMemory()
	if cfg.DatabaseURL != "" {
		postgres, err := store.NewPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			slog.Error("postgres initialization failed", "error", err)
			os.Exit(1)
		}
		defer postgres.Close()
		repository = postgres
	}
	hub := realtime.NewHub()
	defer hub.Close()
	if cfg.RedisURL != "" {
		if err := hub.EnableRedis(ctx, cfg.RedisURL); err != nil {
			slog.Error("redis realtime initialization failed", "error", err)
			os.Exit(1)
		}
	}
	authService := auth.New(cfg.TokenSecret, cfg.PublicURL, repository)
	authService.ConfigureSteamRelay(cfg.SteamRelayURL, cfg.SteamRelaySecret)
	matchmaker := matchmaking.New(repository, hub)
	ratingService := rating.New(repository)
	validator := anticheat.New(cfg.AllowedGameVersion, cfg.AllowedGameHashes, cfg.AllowedPCKHashes, cfg.AllowedModHashes)
	api := httpapi.New(cfg, repository, authService, matchmaker, ratingService, hub, validator)
	if cfg.ObjectStoreURL != "" {
		archiver, err := evidence.New(ctx, cfg.ObjectStoreURL, cfg.ObjectStoreAccessKey, cfg.ObjectStoreSecretKey, cfg.ObjectStoreBucket)
		if err != nil {
			slog.Error("object evidence store initialization failed", "error", err)
			os.Exit(1)
		}
		defer archiver.Close()
		api.SetEvidenceArchiver(archiver)
	}
	go func() {
		ticker := time.NewTicker(cfg.MatchTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				matchmaker.Tick()
				api.Sweep(time.Now().UTC())
			}
		}
	}()

	server := &http.Server{Addr: cfg.Addr, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 75 * time.Second}
	go func() {
		slog.Info("spire-race server listening", "address", cfg.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
}
