// Command api serves the France Infrastructure Atlas REST API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/httpapi"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbURL := os.Getenv("ATLAS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("ATLAS_DATABASE_URL is required")
	}
	addr := envOr("ATLAS_HTTP_ADDR", ":8080")
	catalogPath := envOr("ATLAS_LAYER_CATALOG", "configs/layers.yaml")

	cat, err := catalog.Load(catalogPath)
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := migrateWithRetry(ctx, pool); err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(httpapi.Deps{DB: pool, Catalog: cat}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	drained := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		drained <- srv.Shutdown(shutdownCtx)
	}()

	slog.Info("api listening", "addr", addr, "layers", len(cat.Layers))
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// ListenAndServe returns as soon as Shutdown starts: wait for in-flight
	// requests to drain before the pool is closed.
	return <-drained
}

// migrateWithRetry tolerates a database that is still starting up.
func migrateWithRetry(ctx context.Context, pool *pgxpool.Pool) error {
	const attempts = 10
	delay := time.Second
	for i := 1; ; i++ {
		err := database.Migrate(ctx, pool)
		if err == nil {
			return nil
		}
		if i == attempts {
			return err
		}
		slog.Warn("migrations failed, retrying", "attempt", i, "in", delay, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, 10*time.Second)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
