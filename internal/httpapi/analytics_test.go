package httpapi_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// connectAnalytics logs in as the analytics module does.
func connectAnalytics(t *testing.T, db *testkit.PostGIS, password string) (*pgxpool.Pool, error) {
	t.Helper()
	pool, err := database.Open(t.Context(), db.URL(t, database.AnalyticsRole, password))
	if err != nil {
		t.Fatalf("open analytics pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, pool.Ping(t.Context())
}

func isPermissionDenied(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

func TestAnalytics(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatalf("import registre: %v", err)
	}
	if _, err := ingestion.Run(t.Context(), db.Pool,
		odre.NewSeriesAdapter(serveFile(t, "testdata/odre/prod-region-annuelle-filiere.json"), odre.RegionalProduction)); err != nil {
		t.Fatalf("import series: %v", err)
	}

	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}

	t.Run("the analytics role reads the published views and the communes", func(t *testing.T) {
		for _, q := range []string{
			"SELECT count(*) FROM published_infrastructures",
			"SELECT count(*) FROM published_series_points",
			"SELECT count(*) FROM communes",
		} {
			var n, want int
			if err := analytics.QueryRow(t.Context(), q).Scan(&n); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			if err := db.Pool.QueryRow(t.Context(), q).Scan(&want); err != nil {
				t.Fatal(err)
			}
			if n == 0 || n != want {
				t.Fatalf("%s = %d, want %d (> 0)", q, n, want)
			}
		}
	})

	t.Run("the analytics role reads nothing else", func(t *testing.T) {
		for _, table := range []string{"infrastructures", "series_points", "datasets", "dataset_versions", "import_jobs", "regions"} {
			_, err := analytics.Exec(t.Context(), "SELECT 1 FROM "+table+" LIMIT 1")
			if !isPermissionDenied(err) {
				t.Fatalf("SELECT %s: err = %v, want permission denied", table, err)
			}
		}
	})

	// Changing the published data, or creating a table, is refused to the
	// login role and to each group role on its own.
	writes := []string{
		"INSERT INTO datasets (id, name, publisher, license, license_url, source_url) VALUES ('x', 'x', 'x', 'x', 'x', 'x')",
		"UPDATE datasets SET validation_status = 'approved'",
		"UPDATE infrastructures SET name = 'modifié'",
		"DELETE FROM infrastructures",
		"INSERT INTO series_points (version_id, dataset_id, series, territory, period, key, value) VALUES (1, 'x', 'x', '', '2020', '', 1)",
		"UPDATE series_points SET value = 0",
		"UPDATE communes SET nom = 'modifié'",
		"DELETE FROM communes",
		"TRUNCATE dataset_versions CASCADE",
		"CREATE TABLE public.analyse_pirate (id integer)",
		"CREATE TABLE analytics.analyse_pirate (id integer)",
	}
	t.Run("the analytics login role cannot write the published data", func(t *testing.T) {
		for _, stmt := range writes {
			if _, err := analytics.Exec(t.Context(), stmt); !isPermissionDenied(err) {
				t.Fatalf("%s: err = %v, want permission denied", stmt, err)
			}
		}
	})
	for _, role := range []string{"atlas_analytics_ro", "atlas_analytics_rw"} {
		t.Run(role+" cannot write the published data", func(t *testing.T) {
			for _, stmt := range writes {
				err := pgx.BeginFunc(t.Context(), db.Pool, func(tx pgx.Tx) error {
					if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE "+role); err != nil {
						t.Fatalf("set role: %v", err)
					}
					_, err := tx.Exec(t.Context(), stmt)
					return err
				})
				if !isPermissionDenied(err) {
					t.Fatalf("%s: err = %v, want permission denied", stmt, err)
				}
			}
		})
	}
	t.Run("no analytics role holds a privilege on the public schema beyond reading the published data", func(t *testing.T) {
		// Covers the views and any later table: PostGIS's own catalogs are
		// readable by everyone.
		rows, _ := db.Pool.Query(t.Context(), `
			SELECT r.role || ' ' || p.priv || ' ' || c.relname
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			CROSS JOIN unnest(ARRAY['atlas_analytics', 'atlas_analytics_ro', 'atlas_analytics_rw']) r (role)
			CROSS JOIN unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER']) p (priv)
			WHERE n.nspname = 'public' AND c.relkind IN ('r', 'v', 'm', 'p', 'f')
			  AND has_table_privilege(r.role, c.oid, p.priv)
			  AND NOT (p.priv = 'SELECT' AND c.relname IN ('published_infrastructures', 'published_series_points',
			           'communes', 'spatial_ref_sys', 'geometry_columns', 'geography_columns'))
			ORDER BY 1`)
		granted, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(granted) != 0 {
			t.Fatalf("privileges = %v (%v), want none", granted, err)
		}
	})
	t.Run("atlas_analytics_ro cannot write the results", func(t *testing.T) {
		err := pgx.BeginFunc(t.Context(), db.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE atlas_analytics_ro"); err != nil {
				t.Fatalf("set role: %v", err)
			}
			_, err := tx.Exec(t.Context(), "DELETE FROM analytics.analytics_runs")
			return err
		})
		if !isPermissionDenied(err) {
			t.Fatalf("err = %v, want permission denied", err)
		}
	})

	t.Run("without a password the analytics role cannot log in", func(t *testing.T) {
		if err := database.SetAnalyticsPassword(t.Context(), db.Pool, ""); err != nil {
			t.Fatalf("clear analytics password: %v", err)
		}
		for _, password := range []string{"", "mot-de-passe-de-test"} {
			if _, err := connectAnalytics(t, db, password); err == nil {
				t.Fatalf("login with %q accepted", password)
			}
		}
	})
}
