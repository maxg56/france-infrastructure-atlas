// Command api serves the France Infrastructure Atlas REST API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/httpapi"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	// Container healthcheck: the image has no shell or curl.
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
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
	// A layer fed by an analysis must find its results table.
	if err := httpapi.CheckAnalyticsLayers(ctx, pool, cat); err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	// The analytics module logs in with this password (empty: login disabled).
	if err := database.SetAnalyticsPassword(ctx, pool, os.Getenv("ATLAS_ANALYTICS_PASSWORD")); err != nil {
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

// healthcheck asks the running API for its health; 0 when it answers 200.
func healthcheck() int {
	addr := envOr("ATLAS_HTTP_ADDR", ":8080")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + addr + "/api/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health:", res.Status)
		return 1
	}
	return 0
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
