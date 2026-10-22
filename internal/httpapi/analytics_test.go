package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type analysisBody struct {
	Analysis string `json:"analysis"`
	Run      struct {
		Version      string           `json:"version"`
		ComputedAt   string           `json:"computedAt"`
		DurationMs   int              `json:"durationMs"`
		Parameters   map[string]any   `json:"parameters"`
		DataVersions map[string]int64 `json:"dataVersions"`
		InputRows    int              `json:"inputRows"`
		OutputRows   int              `json:"outputRows"`
	} `json:"run"`
	Rows []map[string]json.RawMessage `json:"rows"`
}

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

// writeRun replaces the latest run of an analysis, as the module does.
func writeRun(t *testing.T, pool *pgxpool.Pool, analysis, version string, insertRows func(tx pgx.Tx, runID int64) error) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `DELETE FROM analytics.analytics_runs WHERE analysis = $1`, analysis); err != nil {
			return err
		}
		var runID int64
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO analytics.analytics_runs
				(analysis, version, duration_ms, parameters, data_versions, input_rows, output_rows)
			VALUES ($1, $2, 12, '{"seuil": 1}', '{"odre-registre-production": 1}', 3, 2)
			RETURNING id`, analysis, version).Scan(&runID); err != nil {
			return err
		}
		return insertRows(tx, runID)
	})
	if err != nil {
		t.Fatalf("write run %s: %v", analysis, err)
	}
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
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")

	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}

	t.Run("an analysis not computed yet is a 404", func(t *testing.T) {
		for _, name := range []string{"comptages", "inconnue", "Comptages", "runs;DROP"} {
			var body errorBody
			res := getJSON(t, srv.URL+"/api/v1/analytics/"+name, &body)
			if res.StatusCode != http.StatusNotFound || body.Error.Code != "not_found" || body.Error.Message == "" {
				t.Fatalf("%s: got %d %+v, want 404 not_found", name, res.StatusCode, body)
			}
		}
	})

	t.Run("the analytics role reads the published views, the communes and the views over the territories", func(t *testing.T) {
		for _, q := range []string{
			"SELECT count(*) FROM published_infrastructures",
			"SELECT count(*) FROM published_series_points",
			"SELECT count(*) FROM published_import_jobs",
			"SELECT count(*) FROM communes",
			"SELECT count(*) FROM departements_superficies WHERE superficie_km2 > 0",
			"SELECT count(*) FROM communes_accessibilite",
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

	t.Run("published_import_jobs only has the counters of the succeeded imports of approved datasets", func(t *testing.T) {
		// A failed import of an approved dataset, a succeeded one of a dataset
		// whose licence is not validated: neither is visible.
		if _, err := db.Pool.Exec(t.Context(), `
			INSERT INTO datasets (id, name, publisher, license, license_url, source_url, validation_status)
			VALUES ('source-en-attente', 'x', 'x', 'x', 'x', 'x', 'pending');
			INSERT INTO import_jobs (dataset_id, status, finished_at, imported, errors) VALUES
				('odre-registre-production', 'failed', now(), 0, '["baisse de volume de 75 %"]'),
				('source-en-attente', 'succeeded', now(), 10, '[]')`); err != nil {
			t.Fatal(err)
		}
		rows, _ := analytics.Query(t.Context(), `SELECT * FROM published_import_jobs ORDER BY id`)
		type job struct {
			ID         int64
			DatasetID  string
			StartedAt  time.Time
			FinishedAt *time.Time
			Imported   int
			Rejected   int
			Repaired   int
			Skipped    int
		}
		// RowToStructByPos fails on any column beyond these: no error messages.
		jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[job])
		if err != nil {
			t.Fatalf("read published_import_jobs: %v", err)
		}
		var want []int64
		rows, _ = db.Pool.Query(t.Context(), `
			SELECT id FROM import_jobs WHERE status = 'succeeded' AND dataset_id <> 'source-en-attente' ORDER BY id`)
		if want, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil || len(want) == 0 {
			t.Fatalf("succeeded jobs = %v (%v)", want, err)
		}
		if len(jobs) != len(want) {
			t.Fatalf("published_import_jobs = %+v, want jobs %v", jobs, want)
		}
		for i, j := range jobs {
			if j.ID != want[i] || j.DatasetID == "source-en-attente" || j.FinishedAt == nil || j.Imported == 0 {
				t.Fatalf("published_import_jobs[%d] = %+v, want job %d", i, j, want[i])
			}
		}
	})

	t.Run("the analytics role reads nothing else", func(t *testing.T) {
		for _, table := range []string{"infrastructures", "series_points", "datasets", "dataset_versions", "import_jobs", "regions", "departements"} {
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
			           'published_import_jobs', 'communes', 'departements_superficies', 'communes_accessibilite',
			           'departements_voisins', 'spatial_ref_sys', 'geometry_columns', 'geography_columns'))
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

	t.Run("a computed analysis is served with its run", func(t *testing.T) {
		rows := func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_comptages (run_id, layer, region, departement, count)
				VALUES ($1, 'production', '84', '69', 2), ($1, 'gares', NULL, NULL, 1)`, runID)
			return err
		}
		writeRun(t, analytics, "comptages", "1", rows)
		writeRun(t, analytics, "comptages", "2", rows)

		var body analysisBody
		res := getJSON(t, srv.URL+"/api/v1/analytics/comptages", &body)
		if res.StatusCode != http.StatusOK || body.Analysis != "comptages" {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
		r := body.Run
		if r.Version != "2" || r.ComputedAt == "" || r.DurationMs != 12 || r.InputRows != 3 || r.OutputRows != 2 ||
			r.Parameters["seuil"] != float64(1) || r.DataVersions["odre-registre-production"] != 1 {
			t.Fatalf("run = %+v, want the latest one", r)
		}
		// Rows in column order: "gares" before "production".
		if len(body.Rows) != 2 ||
			string(body.Rows[0]["layer"]) != `"gares"` || string(body.Rows[0]["region"]) != "null" ||
			string(body.Rows[1]["departement"]) != `"69"` || string(body.Rows[1]["count"]) != "2" {
			t.Fatalf("rows = %s", mustJSON(t, body.Rows))
		}
		if _, ok := body.Rows[0]["runId"]; ok {
			t.Fatalf("run_id served: %s", mustJSON(t, body.Rows[0]))
		}
		var stored int
		if err := db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM analytics.analytics_comptages").Scan(&stored); err != nil || stored != 2 {
			t.Fatalf("previous run's rows kept: %d rows (%v)", stored, err)
		}
	})

	t.Run("a later analysis table is writable and served in camelCase, values verbatim", func(t *testing.T) {
		// Created by the migrations' role, as a later migration would.
		if _, err := db.Pool.Exec(t.Context(), `
			CREATE TABLE analytics.analytics_essai (
				run_id     bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
				serie      text NOT NULL,
				borne_80_basse numeric NOT NULL
			)`); err != nil {
			t.Fatal(err)
		}
		writeRun(t, analytics, "essai", "1", func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `INSERT INTO analytics.analytics_essai VALUES ($1, 'parc', 12345678901234567.25)`, runID)
			return err
		})
		var body analysisBody
		res := getJSON(t, srv.URL+"/api/v1/analytics/essai", &body)
		if res.StatusCode != http.StatusOK || len(body.Rows) != 1 ||
			string(body.Rows[0]["borne80Basse"]) != "12345678901234567.25" || string(body.Rows[0]["serie"]) != `"parc"` {
			t.Fatalf("got %d %s", res.StatusCode, mustJSON(t, body.Rows))
		}
	})

	t.Run("the quality analyses are written by the module and served", func(t *testing.T) {
		writeRun(t, analytics, "qualite_imports", "1", func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_qualite_imports (run_id, dataset_id, indicateur, debut, job_id, valeur,
					moyenne_mobile, centre, sigma, sigma_bas, sigma_haut, limite_basse, limite_haute,
					points_reference, regles, regle_actuelle)
				VALUES ($1, 'sncf-gares', 'volume', '2026-10-01T08:00:00Z', 2, 1200, 2400, 3000, 50, 40, 70, 2850, 3150, 6, '{1,mm}', true),
				       ($1, 'sncf-gares', 'volume', '2026-09-01T08:00:00Z', 1, 3000, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 1, '{}', false)`,
				runID)
			return err
		})
		var imports analysisBody
		if res := getJSON(t, srv.URL+"/api/v1/analytics/qualite_imports", &imports); res.StatusCode != http.StatusOK || len(imports.Rows) != 2 {
			t.Fatalf("qualite_imports: got %d %s", res.StatusCode, mustJSON(t, imports.Rows))
		}
		// Sorted by date within a series; the rules are a JSON array.
		first, last := imports.Rows[0], imports.Rows[1]
		var rules [2][]string
		for i, row := range imports.Rows {
			if err := json.Unmarshal(row["regles"], &rules[i]); err != nil {
				t.Fatalf("regles = %s: %v", row["regles"], err)
			}
		}
		if string(first["jobId"]) != "1" || len(rules[0]) != 0 || rules[0] == nil || string(first["centre"]) != "null" ||
			strings.Join(rules[1], ",") != "1,mm" || string(last["regleActuelle"]) != "true" ||
			string(last["pointsReference"]) != "6" || string(last["sigmaHaut"]) != "70" {
			t.Fatalf("qualite_imports rows = %s", mustJSON(t, imports.Rows))
		}

		writeRun(t, analytics, "qualite_aberrations", "1", func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_qualite_aberrations (run_id, dataset_id, layer, subcategory, attribut,
					infrastructure_id, nom, valeur, echelle, borne_basse, borne_haute, aberrant_iqr, score_if, aberrant_if, effectif)
				VALUES ($1, 'odre-registre-production', 'production-installations', 'solaire', 'puissance_mw',
					'odre-registre-production:X', 'Centrale X', 5000, 'log', 0.01, 300, true, 0.82, true, 120)`, runID)
			return err
		})
		writeRun(t, analytics, "qualite_completude", "1", func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_qualite_completude
				VALUES ($1, 'sncf-gares', 'rail-gares', 'code_uic', 4, 3, 0.75, 0.875)`, runID)
			return err
		})
		var aberrations, completude analysisBody
		getJSON(t, srv.URL+"/api/v1/analytics/qualite_aberrations", &aberrations)
		getJSON(t, srv.URL+"/api/v1/analytics/qualite_completude", &completude)
		if len(aberrations.Rows) != 1 || string(aberrations.Rows[0]["aberrantIqr"]) != "true" ||
			string(aberrations.Rows[0]["infrastructureId"]) != `"odre-registre-production:X"` {
			t.Fatalf("qualite_aberrations rows = %s", mustJSON(t, aberrations.Rows))
		}
		if len(completude.Rows) != 1 || string(completude.Rows[0]["scoreSource"]) != "0.875" {
			t.Fatalf("qualite_completude rows = %s", mustJSON(t, completude.Rows))
		}
	})

	t.Run("a run without rows is served with an empty list", func(t *testing.T) {
		writeRun(t, analytics, "comptages", "3", func(pgx.Tx, int64) error { return nil })
		var body map[string]json.RawMessage
		res := getJSON(t, srv.URL+"/api/v1/analytics/comptages", &body)
		if res.StatusCode != http.StatusOK || string(body["rows"]) != "[]" {
			t.Fatalf("got %d rows=%s", res.StatusCode, body["rows"])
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

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
