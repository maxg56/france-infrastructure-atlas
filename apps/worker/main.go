// Command worker runs the data imports.
//
//	worker communes          load the communes reference (needed to locate installations)
//	worker import <dataset>  run the import pipeline for one source
//	worker sources           list the registered sources
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
)

const usage = `usage:
  worker communes          charge le référentiel des communes
  worker import <dataset>  importe une source
  worker sources           liste les sources disponibles`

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

	switch {
	case args[0] == "communes" && len(args) == 1:
		return loadCommunes(ctx, pool)
	case args[0] == "import" && len(args) == 2:
		adapter, ok := sources.All()[args[1]]
		if !ok {
			return fmt.Errorf("source inconnue %q (disponibles : %s)", args[1], strings.Join(sources.IDs(), ", "))
		}
		_, err := ingestion.Run(ctx, pool, adapter)
		return err
	default:
		return errors.New(usage)
	}
}

func loadCommunes(ctx context.Context, pool *pgxpool.Pool) error {
	f, err := os.CreateTemp("", "atlas-communes-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()

	if err := territories.FetchCommunes(ctx, territories.CommunesURL, f); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := territories.LoadCommunes(ctx, pool, f); err != nil {
		return err
	}
	slog.Info("communes loaded")
	return nil
}
