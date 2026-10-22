package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// TestRegression serves a run of the regression analysis, written as the
// module does, through the generic endpoint and the catalog's residuals layer.
func TestRegression(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "../../configs/layers.yaml")
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}

	modeles := `[{"modele": "moyenne", "r2_cv": -0.02, "rmse_cv": 1.9},
		{"modele": "mco", "r2_cv": 0.41, "rmse_cv": 1.4, "coefficients": {"log_superficie": 0.8}, "vif": {"log_superficie": 1.3}}]`
	writeRun(t, analytics, "regression", "1", func(tx pgx.Tx, runID int64) error {
		for _, r := range []struct {
			code             string
			residu, student  float64
			influent         bool
			capacite, predit float64
		}{
			{"07", 0.9, 1.6, false, 820, 330},
			{"69", -1.2, -2.4, true, 95, 310},
			{"35", 0.1, 0.2, false, 260, 233},
		} {
			if _, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_regression (run_id, departement, capacite_mw, installations,
					installations_sans_puissance, population, annee_population, superficie_km2, densite_population,
					industrie_densite, capacite_predite_mw, residu, residu_studentise, levier, distance_cook, influent,
					r2_ajuste, r2_validation, modeles)
				VALUES ($1, $2, $3, 40, 2, 1000000, '2021', 5000, 200, 1.5, $4, $5, $6, 0.08, $7, $8, 0.45, 0.41, $9)`,
				runID, r.code, r.capacite, r.predit, r.residu, r.student, map[bool]float64{true: 0.3, false: 0.01}[r.influent],
				r.influent, modeles); err != nil {
				return err
			}
		}
		return nil
	})

	t.Run("the generic endpoint serves the residuals and the model summary", func(t *testing.T) {
		var body analysisBody
		res := getJSON(t, srv.URL+"/api/v1/analytics/regression", &body)
		if res.StatusCode != http.StatusOK || body.Analysis != "regression" || len(body.Rows) != 3 {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
		rhone := body.Rows[2]
		if string(rhone["departement"]) != `"69"` || string(rhone["residuStudentise"]) != "-2.4" ||
			string(rhone["influent"]) != "true" || string(rhone["capacitePrediteMw"]) != "310" {
			t.Fatalf("Rhône = %s", mustJSON(t, rhone))
		}
		var summary []struct {
			Modele string  `json:"modele"`
			R2CV   float64 `json:"r2_cv"`
		}
		if err := json.Unmarshal(rhone["modeles"], &summary); err != nil || len(summary) != 2 || summary[1].Modele != "mco" {
			t.Fatalf("modeles = %s (%v)", rhone["modeles"], err)
		}
	})

	t.Run("the residuals layer of the catalog draws the départements with their residual", func(t *testing.T) {
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {"regression-residus"}})
		if res.StatusCode != http.StatusOK || !slices.Equal(ids(fc), []string{
			"regression-residus:07", "regression-residus:35", "regression-residus:69",
		}) {
			t.Fatalf("got %d %v", res.StatusCode, ids(fc))
		}
		for _, f := range fc.Features {
			if f.ID == "regression-residus:69" && (f.Properties["residu"] != -1.2 || f.Properties["name"] != "Rhône") {
				t.Fatalf("Rhône = %s", mustJSON(t, f))
			}
		}
		for params, want := range map[string][]string{
			"attr.influent=true":              {"regression-residus:69"},
			"attr.residu_studentise.min=1":    {"regression-residus:07"},
			"attr.residu_studentise.max=-2.0": {"regression-residus:69"},
		} {
			q, _ := url.ParseQuery(params)
			q.Set("layer", "regression-residus")
			fc, res := listInfrastructures(t, srv, q)
			if res.StatusCode != http.StatusOK || !slices.Equal(ids(fc), want) {
				t.Fatalf("%s: got %d %v, want %v", params, res.StatusCode, ids(fc), want)
			}
		}
		var body errorBody
		if res := getJSON(t, srv.URL+"/api/v1/export?format=csv&layer=regression-residus", &body); res.StatusCode != http.StatusForbidden {
			t.Fatalf("export: %d", res.StatusCode)
		}
	})

	t.Run("the catalog serves the diverging ramp and the limitations, tiles carry the residual", func(t *testing.T) {
		var body catalog.Catalog
		getJSON(t, srv.URL+"/api/v1/layers", &body)
		i := slices.IndexFunc(body.Layers, func(l catalog.Layer) bool { return l.ID == "regression-residus" })
		if i < 0 {
			t.Fatal("layer not served")
		}
		l := body.Layers[i]
		r := l.Style.ColorRamp
		if r == nil || r.Attribute != "residu_studentise" || r.Kind != catalog.RampDiverging || r.Center == nil || *r.Center != 0 ||
			len(r.Stops) != 5 || r.Stops[0].Value != -2 || r.Stops[4].Value != 2 || r.NoDataColor == "" {
			t.Fatalf("colorRamp = %s", mustJSON(t, r))
		}
		if l.Analytics.Run == nil || !strings.Contains(l.Analytics.Limitations, "pas causalité") {
			t.Fatalf("analytics = %s", mustJSON(t, l.Analytics))
		}
		// Lyon, inside the Rhône fixture.
		x, y := tileAt(4.85, 45.75, 6)
		tile := getTile(t, srv.URL, "regression-residus", 6, x, y, "", "")
		var rhone map[string]any
		for _, f := range tile.features {
			if f["id"] == "regression-residus:69" {
				rhone = f
			}
		}
		if tile.status != http.StatusOK || rhone == nil || rhone["residu_studentise"] != -2.4 {
			t.Fatalf("tile %d: %v", tile.status, tile.features)
		}
	})
}
