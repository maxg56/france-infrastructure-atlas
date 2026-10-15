// Command worker runs the data imports.
//
//	worker schedule                  import each source when due, until stopped
//	worker territoires               load régions, départements and communes
//	worker import [--force] <dataset> run the import pipeline for one source
//	worker sources                   list the registered sources
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
)

const usage = `usage:
  worker schedule                    importe chaque source à échéance, en continu
  worker territoires                 charge régions, départements et communes
  worker import [--force] <dataset>  importe une source (--force : publie malgré une baisse de volume)
  worker sources                     liste les sources disponibles
  worker healthcheck                 vérifie l'accès à la base (sonde du conteneur)`

// tick is how often the scheduler looks for due sources.
const tick = 10 * time.Minute

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(os.Args[1:]); err != nil {
		slog.Error("worker failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if args[0] == "healthcheck" {
		return healthcheck()
	}
	if args[0] == "sources" {
		fmt.Println(strings.Join(sources.IDs(), "\n"))
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbURL := os.Getenv("ATLAS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("ATLAS_DATABASE_URL is required")
	}
	pool, err := database.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}

	// The catalog's dedup rules are applied after each import.
	cat, err := catalog.Load(envOr("ATLAS_LAYER_CATALOG", "configs/layers.yaml"))
	if err != nil {
		return err
	}
	withCatalog := func(s ingestion.Scheduled) ingestion.Scheduled {
		s.Options = append(slices.Clone(s.Options), ingestion.WithCatalog(cat))
		return s
	}

	switch {
	case args[0] == "territoires" && len(args) == 1:
		return loadTerritories(ctx, pool)
	case args[0] == "schedule" && len(args) == 1:
		var all []ingestion.Scheduled
		for _, s := range sources.All() {
			all = append(all, withCatalog(s))
		}
		return schedule(ctx, pool, all)
	case args[0] == "import" && (len(args) == 2 || len(args) == 3 && args[1] == "--force"):
		id := args[len(args)-1]
		source, ok := sources.ByID(id)
		if !ok {
			return fmt.Errorf("source inconnue %q (disponibles : %s)", id, strings.Join(sources.IDs(), ", "))
		}
		opts := withCatalog(source).Options
		if len(args) == 3 {
			opts = append(opts, ingestion.Force())
		}
		_, err := ingestion.Run(ctx, pool, source.Adapter, opts...)
		return err
	default:
		return errors.New(usage)
	}
}

// heartbeatFile is touched by the scheduler at every tick.
var heartbeatFile = filepath.Join(os.TempDir(), "atlas-worker-heartbeat")

// heartbeatMaxAge allows a tick plus slow imports (each download times out
// after 10 minutes) before the scheduler is considered stuck.
const heartbeatMaxAge = time.Hour

// healthcheck: the database answers and, when the scheduler runs in this
// container, it has been alive recently.
func healthcheck() error {
	dbURL := os.Getenv("ATLAS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("ATLAS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return err
	}
	st, err := os.Stat(heartbeatFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil // not a scheduler container (one-off command)
	}
	if err != nil {
		return err
	}
	if age := time.Since(st.ModTime()); age > heartbeatMaxAge {
		return fmt.Errorf("scheduler stuck: no heartbeat for %s", age.Round(time.Second))
	}
	return nil
}

func beat() {
	now := time.Now()
	if err := os.Chtimes(heartbeatFile, now, now); errors.Is(err, os.ErrNotExist) {
		if f, err := os.Create(heartbeatFile); err == nil {
			f.Close()
		}
	}
}

// schedule loads the territories if needed (sources are located with them),
// then imports due sources every tick until the context ends.
func schedule(ctx context.Context, pool *pgxpool.Pool, all []ingestion.Scheduled) error {
	slog.Info("scheduler started", "tick", tick, "sources", sources.IDs())
	// A failed territory load is retried with a growing delay, not every tick.
	var nextTerritories time.Time
	territoryDelay := tick
	for {
		beat()
		var communes int
		ready := false
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM communes`).Scan(&communes); err != nil {
			slog.Error("scheduler: cannot read territories", "error", err)
		} else if communes > 0 {
			ready = true
		} else if time.Now().Before(nextTerritories) {
			slog.Info("scheduler: territories missing, next attempt later", "at", nextTerritories)
		} else if err := loadTerritories(ctx, pool); err != nil {
			nextTerritories = time.Now().Add(territoryDelay)
			territoryDelay = min(territoryDelay*2, 24*time.Hour)
			slog.Error("scheduler: territories not loaded, imports postponed", "error", err, "retry_at", nextTerritories)
		} else {
			ready = true
		}
		if ready {
			ingestion.RunDue(ctx, pool, all, time.Now())
		}
		select {
		case <-ctx.Done():
			slog.Info("scheduler stopped")
			return nil
		case <-time.After(tick):
		}
	}
}

func loadTerritories(ctx context.Context, pool *pgxpool.Pool) error {
	files := map[string]*os.File{}
	for _, name := range []string{"regions", "departements", "communes"} {
		f, err := os.CreateTemp("", "atlas-"+name+"-*.geojson.gz")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if err := territories.Fetch(ctx, territories.FileURL(name), f); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		files[name] = f
	}
	if err := territories.Load(ctx, pool, territories.Files{
		Regions: files["regions"], Departements: files["departements"], Communes: files["communes"],
	}); err != nil {
		return err
	}
	slog.Info("territories loaded", "edition", territories.Edition)
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
