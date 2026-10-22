package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/httpapi"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

func newServer(t *testing.T, db *testkit.PostGIS, catalogPath string) *httptest.Server {
	t.Helper()
	cat, err := catalog.Load(catalogPath)
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	// No version caching in tests: an import must show in the next tile ETag.
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{DB: db.Pool, Catalog: cat, VersionTTL: time.Nanosecond}))
	t.Cleanup(srv.Close)
	return srv
}

func getJSON(t *testing.T, url string, into any) *http.Response {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("GET %s: Content-Type = %q, want application/json", url, ct)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		t.Fatalf("GET %s: decode: %v", url, err)
	}
	return res
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestAPI(t *testing.T) {
	db := testkit.StartPostGIS(t)

	t.Run("health is ok when the database is reachable", func(t *testing.T) {
		srv := newServer(t, db, "testdata/empty-catalog.yaml")
		var body struct {
			Status   string `json:"status"`
			Database string `json:"database"`
		}
		res := getJSON(t, srv.URL+"/api/health", &body)
		if res.StatusCode != http.StatusOK || body.Status != "ok" || body.Database != "ok" {
			t.Fatalf("got %d %+v, want 200 ok/ok", res.StatusCode, body)
		}
	})

	t.Run("migrations enable PostGIS", func(t *testing.T) {
		var version string
		if err := db.Pool.QueryRow(t.Context(), "SELECT postgis_version()").Scan(&version); err != nil {
			t.Fatalf("postgis_version: %v", err)
		}
	})

	t.Run("an empty catalog is served as empty lists", func(t *testing.T) {
		srv := newServer(t, db, "testdata/empty-catalog.yaml")
		var body map[string]json.RawMessage
		res := getJSON(t, srv.URL+"/api/v1/layers", &body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", res.StatusCode)
		}
		if string(body["families"]) != "[]" || string(body["layers"]) != "[]" {
			t.Fatalf("got families=%s layers=%s, want [] and []", body["families"], body["layers"])
		}
	})

	t.Run("layers are served as declared in the catalog", func(t *testing.T) {
		srv := newServer(t, db, "testdata/catalog.yaml")
		var body catalog.Catalog
		getJSON(t, srv.URL+"/api/v1/layers", &body)

		if len(body.Families) != 1 || body.Families[0].ID != "production" || body.Families[0].Color != "#f5a524" {
			t.Fatalf("families = %+v", body.Families)
		}
		if len(body.Layers) != 1 {
			t.Fatalf("layers = %+v", body.Layers)
		}
		l := body.Layers[0]
		if l.ID != "production-installations" || l.Family != "production" || l.RenderMode != catalog.RenderFeatures ||
			l.GeometryType != catalog.GeometryPoint || l.MinZoom != 5 || !l.ExportAllowed ||
			len(l.Datasets) != 1 || l.Datasets[0] != "odre-registre-production" {
			t.Fatalf("layer = %+v", l)
		}
		if len(l.Filters) != 2 || l.Filters[0].Attribute != "filiere" || l.Filters[0].Kind != catalog.FilterEnum ||
			len(l.Filters[0].Values) != 2 || l.Filters[1].Kind != catalog.FilterRange || l.Filters[1].Unit != "MW" {
			t.Fatalf("filters = %+v", l.Filters)
		}
		if len(l.Attributes) != 2 || l.Attributes[0].Unit != "MW" || l.Attributes[0].Kind != catalog.DisplayNumber ||
			l.Attributes[1].Kind != catalog.DisplayText {
			t.Fatalf("attributes = %+v", l.Attributes)
		}
	})

	t.Run("icons and sizes by value are served as declared", func(t *testing.T) {
		srv := newServer(t, db, "testdata/catalog-icons.yaml")
		var body map[string]any
		getJSON(t, srv.URL+"/api/v1/layers", &body)
		styles := map[string]string{}
		for _, l := range body["layers"].([]any) {
			layer := l.(map[string]any)
			style, _ := json.Marshal(layer["style"])
			styles[layer["id"].(string)] = string(style)
		}
		want := map[string]string{
			"production-installations": `{"icon":"centrale","iconBy":{"attribute":"subcategory","icons":[` +
				`{"icon":"nucleaire","value":"nucleaire"},{"icon":"eolien","value":"eolien"}]}}`,
			"rail-gares": `{"icon":"gare","sizeBy":{"attribute":"subcategory","sizes":[` +
				`{"scale":1,"value":"gare-nationale"},{"scale":0.55,"value":"gare-locale"}]}}`,
		}
		for id, style := range want {
			if styles[id] != style {
				t.Errorf("%s: style = %s, want %s", id, styles[id], style)
			}
		}
	})

	t.Run("unknown routes return the uniform error format", func(t *testing.T) {
		srv := newServer(t, db, "testdata/empty-catalog.yaml")
		var body errorBody
		res := getJSON(t, srv.URL+"/api/v1/nope", &body)
		if res.StatusCode != http.StatusNotFound || body.Error.Code != "not_found" || body.Error.Message == "" {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
	})

	t.Run("a known route with the wrong method returns 405", func(t *testing.T) {
		srv := newServer(t, db, "testdata/empty-catalog.yaml")
		res, err := http.Post(srv.URL+"/api/v1/layers", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body errorBody
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusMethodNotAllowed || body.Error.Code != "method_not_allowed" ||
			res.Header.Get("Allow") != "GET, HEAD" {
			t.Fatalf("got %d Allow=%q %+v", res.StatusCode, res.Header.Get("Allow"), body)
		}
	})

	t.Run("maxZoom defaults to 24 only when absent", func(t *testing.T) {
		srv := newServer(t, db, "testdata/zoom-defaults.yaml")
		var body catalog.Catalog
		getJSON(t, srv.URL+"/api/v1/layers", &body)
		if body.Layers[0].MaxZoom != 0 || body.Layers[1].MaxZoom != 24 {
			t.Fatalf("maxZoom = %v, %v; want 0, 24", body.Layers[0].MaxZoom, body.Layers[1].MaxZoom)
		}
	})

	// Keep last: it stops the shared database.
	t.Run("health is unavailable when the database is down", func(t *testing.T) {
		srv := newServer(t, db, "testdata/empty-catalog.yaml")
		db.Stop(t)
		var body struct {
			Status   string `json:"status"`
			Database string `json:"database"`
		}
		res := getJSON(t, srv.URL+"/api/health", &body)
		if res.StatusCode != http.StatusServiceUnavailable || body.Status != "degraded" || body.Database != "unavailable" {
			t.Fatalf("got %d %+v, want 503 degraded/unavailable", res.StatusCode, body)
		}
	})
}

func TestCatalogRejectsInvalidDeclarations(t *testing.T) {
	cases := map[string]string{
		"unknown family":            "testdata/invalid-unknown-family.yaml",
		"duplicate layer id":        "testdata/invalid-duplicate-layer.yaml",
		"unknown render mode":       "testdata/invalid-render-mode.yaml",
		"duplicate filter":          "testdata/invalid-duplicate-filter.yaml",
		"empty family id":           "testdata/invalid-empty-family-id.yaml",
		"zoom above 24":             "testdata/invalid-zoom.yaml",
		"subcategory range":         "testdata/invalid-subcategory-range.yaml",
		"filter wire format":        "testdata/invalid-filter-wire.yaml",
		"sizeBy not displayed":      "testdata/invalid-sizeby.yaml",
		"colorBy undeclared value":  "testdata/invalid-colorby.yaml",
		"unknown YAML key":          "testdata/invalid-unknown-key.yaml",
		"reserved attribute":        "testdata/invalid-reserved.yaml",
		"enum value with separator": "testdata/invalid-enum-value.yaml",
		"unknown icon":              "testdata/invalid-icon-unknown.yaml",
		"icon on a line layer":      "testdata/invalid-icon-line.yaml",
		"iconBy not an enum filter": "testdata/invalid-iconby-attribute.yaml",
		"iconBy undeclared value":   "testdata/invalid-iconby-value.yaml",
		"iconBy without icon":       "testdata/invalid-iconby-without-icon.yaml",
		"sizes undeclared value":    "testdata/invalid-sizeby-value.yaml",
		"analytics territory":       "testdata/invalid-analytics-territory.yaml",
		"analytics export":          "testdata/invalid-analytics-export.yaml",
		"analytics group values":    "testdata/invalid-analytics-group-values.yaml",
		"analytics group filter":    "testdata/invalid-analytics-group-filter.yaml",
		"analytics geometry":        "testdata/invalid-analytics-geometry.yaml",
		"analytics id of a dataset": "testdata/invalid-analytics-id.yaml",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := catalog.Load(path); err == nil {
				t.Fatalf("catalog.Load(%s) succeeded, want an error", path)
			}
		})
	}
}

func TestProductionCatalogIsValid(t *testing.T) {
	if _, err := catalog.Load("../../configs/layers.yaml"); err != nil {
		t.Fatalf("configs/layers.yaml: %v", err)
	}
}
