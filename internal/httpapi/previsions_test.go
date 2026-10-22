package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// The forecasts of the analytics module are served by the generic analytics
// route: this checks their table (migration 00015) and its JSON columns.
func TestForecasts(t *testing.T) {
	db := testkit.StartPostGIS(t)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}

	t.Run("the analytics role writes the forecasts, served with their backtest", func(t *testing.T) {
		writeRun(t, analytics, "previsions", "1", func(tx pgx.Tx, runID int64) error {
			_, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_previsions (run_id, serie, territoire, cle, points,
					premiere_annee, derniere_annee, statut, modele, plis, mae, rmse, mape, mae_baseline, modeles, projection)
				VALUES
					($1, 'production-electrique', '84', 'solaire', 17, 2008, 2024, 'prevision', 'lineaire', 7, 12.5, 15, 0.02, 48,
					 '[{"modele": "naif", "mae": 48}, {"modele": "lineaire", "mae": 12.5}]',
					 '[{"annee": 2025, "valeur": 950, "bas80": 930, "haut80": 970, "bas95": 920, "haut95": 980}]'),
					($1, 'production-electrique', '84', '', 17, 2008, 2024, 'repli_baseline', 'naif', 7, 900, 1100, 0.01, 900,
					 '[{"modele": "naif", "mae": 900}]', '[]'),
					($1, 'consommation-electrique', '', '', 4, 2021, 2024, 'donnees_insuffisantes', NULL, 0, NULL, NULL, NULL, NULL,
					 '[]', '[]')`, runID)
			return err
		})

		var body analysisBody
		res := getJSON(t, srv.URL+"/api/v1/analytics/previsions", &body)
		if res.StatusCode != http.StatusOK || len(body.Rows) != 3 {
			t.Fatalf("got %d %s", res.StatusCode, mustJSON(t, body.Rows))
		}
		// Sorted by series, territory, then key: the total ('') before the filières.
		var order []string
		for _, r := range body.Rows {
			var serie, key string
			if json.Unmarshal(r["serie"], &serie) != nil || json.Unmarshal(r["cle"], &key) != nil {
				t.Fatalf("row = %s", mustJSON(t, r))
			}
			order = append(order, serie+"/"+key)
		}
		if want := []string{"consommation-electrique/", "production-electrique/", "production-electrique/solaire"}; !slices.Equal(order, want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
		solar := body.Rows[2]
		if string(solar["premiereAnnee"]) != "2008" || string(solar["maeBaseline"]) != "48" || string(solar["modele"]) != `"lineaire"` {
			t.Fatalf("row = %s", mustJSON(t, solar))
		}
		// The JSON columns are served as JSON, not as strings.
		var projection []map[string]float64
		if err := json.Unmarshal(solar["projection"], &projection); err != nil || len(projection) != 1 ||
			projection[0]["annee"] != 2025 || projection[0]["bas95"] != 920 {
			t.Fatalf("projection = %s (%v)", solar["projection"], err)
		}
		if string(body.Rows[0]["modele"]) != "null" || string(body.Rows[0]["mae"]) != "null" {
			t.Fatalf("insufficient row = %s", mustJSON(t, body.Rows[0]))
		}
	})

	t.Run("a model is named exactly when there is a forecast or a fallback", func(t *testing.T) {
		for _, values := range []string{
			`'prevision', NULL`,
			`'donnees_insuffisantes', 'naif'`,
			`'inconnu', 'naif'`,
		} {
			err := pgx.BeginFunc(t.Context(), analytics, func(tx pgx.Tx) error {
				var runID int64
				if err := tx.QueryRow(t.Context(), `SELECT id FROM analytics.analytics_runs WHERE analysis = 'previsions'`).Scan(&runID); err != nil {
					return err
				}
				_, err := tx.Exec(t.Context(), `
					INSERT INTO analytics.analytics_previsions (run_id, serie, territoire, cle, points,
						premiere_annee, derniere_annee, statut, modele, plis, modeles, projection)
					VALUES ($1, 'parc-installe', '', 'x', 10, 2015, 2024, `+values+`, 3, '[]', '[]')`, runID)
				return err
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
				t.Fatalf("%s: err = %v, want a check violation", values, err)
			}
		}
	})
}
