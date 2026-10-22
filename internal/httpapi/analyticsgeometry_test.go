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
	"github.com/maxg56/france-infrastructure-atlas/internal/httpapi"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

const pointsLayer = "points-test"

// createPointsTable creates the results table of the "points_test" analysis,
// as a migration would, with this geometry column type and, optionally, its
// spatial index.
func createPointsTable(t *testing.T, db *testkit.PostGIS, geometryType string, index bool) {
	t.Helper()
	stmt := `
		DROP TABLE IF EXISTS analytics.analytics_points_test;
		CREATE TABLE analytics.analytics_points_test (
			run_id        bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
			identifiant   text NOT NULL,
			libelle       text NOT NULL,
			region        text,
			departement   text,
			puissance_mw  double precision,
			installations integer NOT NULL,
			geom          ` + geometryType + ` NOT NULL
		);`
	if index {
		stmt += `CREATE INDEX ON analytics.analytics_points_test USING gist (geom);`
	}
	if _, err := db.Pool.Exec(t.Context(), stmt); err != nil {
		t.Fatalf("create table: %v", err)
	}
}

func TestAnalyticsGeometryLayers(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	cat, err := catalog.Load("testdata/catalog-analytics-points.yaml")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the geometry column is checked at start-up: type, EPSG:4326 and spatial index", func(t *testing.T) {
		err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat)
		if err == nil || !strings.Contains(err.Error(), "analytics.analytics_points_test does not exist") {
			t.Fatalf("without table: err = %v", err)
		}
		for column, want := range map[string]string{
			"geometry(Polygon, 4326)": "must be a geometry(Point | MultiPoint, 4326)",
			"geometry(Point, 2154)":   "must be a geometry(Point | MultiPoint, 4326)",
			"geometry":                "must be a geometry(Point | MultiPoint, 4326)",
			"text":                    "must be a geometry(Point | MultiPoint, 4326)",
		} {
			createPointsTable(t, db, column, column != "text")
			if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: err = %v, want %q", column, err, want)
			}
		}
		createPointsTable(t, db, "geometry(Point, 4326)", false)
		if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat); err == nil || !strings.Contains(err.Error(), "has no GiST index") {
			t.Fatalf("without index: err = %v", err)
		}
		createPointsTable(t, db, "geometry(MultiPoint, 4326)", true)
		if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat); err != nil {
			t.Fatalf("multipoints: %v", err)
		}
		createPointsTable(t, db, "geometry(Point, 4326)", true)
		if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat); err != nil {
			t.Fatalf("valid table: %v", err)
		}
	})

	srv := newServer(t, db, "testdata/catalog-analytics-points.yaml")
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatal(err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatal(err)
	}
	writeRun(t, analytics, "points_test", "1", func(tx pgx.Tx, runID int64) error {
		_, err := tx.Exec(t.Context(), `
			INSERT INTO analytics.analytics_points_test VALUES
				($1, 'eolien-1', 'Regroupement éolien 1 · Ille-et-Vilaine', '53', '35', 120, 4, 'SRID=4326;POINT(-1.99 48.64)'),
				($1, 'eolien-2', 'Regroupement éolien 2 · Rhône', '84', '69', NULL, 3, 'SRID=4326;POINT(4.84 45.76)'),
				($1, 'solaire-1', 'Regroupement solaire 1 · Rhône', '84', '69', 450, 7, 'SRID=4326;POINT(4.83 45.75)')`, runID)
		return err
	})

	t.Run("each row is a feature with its own geometry, key and name", func(t *testing.T) {
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {pointsLayer}})
		if res.StatusCode != http.StatusOK || *fc.Total != 3 {
			t.Fatalf("got %d, total %v", res.StatusCode, fc.Total)
		}
		if got := ids(fc); !slices.Equal(got, []string{"points-test:eolien-1", "points-test:eolien-2", "points-test:solaire-1"}) {
			t.Fatalf("ids = %v", got)
		}
		f := fc.Features[0]
		p := f.Properties
		if f.Geometry.Type != "Point" || string(f.Geometry.Coordinates) != "[-1.99,48.64]" ||
			p["name"] != "Regroupement éolien 1 · Ille-et-Vilaine" || p["region"] != "53" || p["departement"] != "35" ||
			p["puissance_mw"] != 120.0 || p["installations"] != 4.0 {
			t.Fatalf("feature = %s", mustJSON(t, f))
		}
		for _, key := range []string{"run_id", "geom", "identifiant", "libelle", "dataset", "subcategory"} {
			if _, ok := p[key]; ok {
				t.Fatalf("property %s served: %s", key, mustJSON(t, p))
			}
		}
	})

	t.Run("filters by territory, name, extent and attribute", func(t *testing.T) {
		cases := []struct {
			params url.Values
			want   []string
		}{
			{url.Values{"departement": {"69"}}, []string{"eolien-2", "solaire-1"}},
			{url.Values{"region": {"53"}}, []string{"eolien-1"}},
			{url.Values{"q": {"solaire 1"}}, []string{"solaire-1"}},
			{url.Values{"bbox": {"-3,47,0,49"}}, []string{"eolien-1"}},
			{url.Values{"attr.puissance_mw.min": {"100"}}, []string{"eolien-1", "solaire-1"}},
		}
		for _, c := range cases {
			c.params.Set("layer", pointsLayer)
			fc, res := listInfrastructures(t, srv, c.params)
			var got []string
			for _, id := range ids(fc) {
				got = append(got, strings.TrimPrefix(id, pointsLayer+":"))
			}
			if res.StatusCode != http.StatusOK || !slices.Equal(got, c.want) {
				t.Fatalf("%s: got %d %v, want %v", c.params.Encode(), res.StatusCode, got, c.want)
			}
		}
	})

	t.Run("tiles carry the points with their size and ramp attribute", func(t *testing.T) {
		x, y := tileAt(4.84, 45.76, 8)
		tile := getTile(t, srv.URL, pointsLayer, 8, x, y, "", "")
		if tile.status != http.StatusOK || len(tile.features) != 2 {
			t.Fatalf("tile = %d %v", tile.status, tile.features)
		}
		byID := map[any]map[string]any{}
		for _, f := range tile.features {
			byID[f["id"]] = f
		}
		solar := byID["points-test:solaire-1"]
		if solar["name"] != "Regroupement solaire 1 · Rhône" || solar["puissance_mw"] != 450.0 {
			t.Fatalf("tile features = %v", tile.features)
		}
		if _, ok := byID["points-test:eolien-2"]["puissance_mw"]; ok {
			t.Fatalf("a missing value is served: %v", byID["points-test:eolien-2"])
		}
	})

	t.Run("the catalog serves the source, and the generic endpoint the geometry as GeoJSON", func(t *testing.T) {
		var served catalog.Catalog
		getJSON(t, srv.URL+"/api/v1/layers", &served)
		a := served.Layers[0].Analytics
		if a.Geometry != "geom" || a.Key != "identifiant" || a.Name != "libelle" || a.Territory != "" ||
			a.Limitations != "Points de test." || a.Run == nil || served.Layers[0].Style.ColorRamp == nil {
			t.Fatalf("served layer = %s", mustJSON(t, served.Layers[0]))
		}
		var body analysisBody
		getJSON(t, srv.URL+"/api/v1/analytics/points_test", &body)
		var geom struct {
			Type        string    `json:"type"`
			Coordinates []float64 `json:"coordinates"`
		}
		if len(body.Rows) != 3 || json.Unmarshal(body.Rows[0]["geom"], &geom) != nil ||
			geom.Type != "Point" || !slices.Equal(geom.Coordinates, []float64{-1.99, 48.64}) {
			t.Fatalf("rows = %v", body.Rows)
		}
	})

	t.Run("a feature of the layer has no Infrastructure sheet and no export", func(t *testing.T) {
		var body errorBody
		if res := getJSON(t, srv.URL+"/api/v1/infrastructures/points-test:eolien-1", &body); res.StatusCode != http.StatusNotFound {
			t.Fatalf("sheet: %d", res.StatusCode)
		}
		if res := getJSON(t, srv.URL+"/api/v1/export?format=csv&layer="+pointsLayer, &body); res.StatusCode != http.StatusForbidden {
			t.Fatalf("export: %d", res.StatusCode)
		}
	})
}
