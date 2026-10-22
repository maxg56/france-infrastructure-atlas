// Package testkit holds the shared helpers for the backend test seam:
// a real PostGIS started with testcontainers, with migrations applied.
package testkit

import (
	"context"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
)

// PostGISImage is the image used by tests; keep it aligned with the Compose files.
const PostGISImage = "postgis/postgis:17-3.5-alpine"

// PostGIS is a running, migrated PostGIS instance owned by a test.
type PostGIS struct {
	Pool      *pgxpool.Pool
	container *tcpostgres.PostgresContainer
}

// StartPostGIS starts a fresh PostGIS container, applies every migration and
// returns a connection pool. Everything is torn down when the test ends.
func StartPostGIS(t testing.TB) *PostGIS {
	t.Helper()
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, PostGISImage,
		tcpostgres.WithDatabase("atlas"),
		tcpostgres.WithUsername("atlas"),
		tcpostgres.WithPassword("atlas"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgis: %v", err)
	}

	url, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &PostGIS{Pool: pool, container: ctr}
}

// Stop shuts the database down, to exercise "database unavailable" paths.
func (p *PostGIS) Stop(t testing.TB) {
	t.Helper()
	timeout := 10 * time.Second
	if err := p.container.Stop(context.Background(), &timeout); err != nil {
		t.Fatalf("stop postgis: %v", err)
	}
}

// URL returns a connection URL to the database for another role.
func (p *PostGIS) URL(t testing.TB, user, password string) string {
	t.Helper()
	ctx := context.Background()
	host, err := p.container.Host(ctx)
	if err != nil {
		t.Fatalf("postgis host: %v", err)
	}
	port, err := p.container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatalf("postgis port: %v", err)
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, port.Port()),
		Path:     "atlas",
		RawQuery: "sslmode=disable",
	}
	return u.String()
}
