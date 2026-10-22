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

const typologyLayer = "typologie-departements"

// writeTypology records a run of the typologie analysis, as the module does:
// one row per département (code, group, label, wind density, port).
func writeTypology(t *testing.T, db *testkit.PostGIS, version string, rows [][5]any) {
	t.Helper()
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}
	writeRun(t, analytics, "typologie", version, func(tx pgx.Tx, runID int64) error {
		for i, r := range rows {
			if _, err := tx.Exec(t.Context(), `
				INSERT INTO analytics.analytics_typologie (run_id, departement, groupe, groupe_libelle,
					groupe_description, rang_typique, silhouette, composante_1, composante_2, superficie_km2,
					eolien_densite, port)
				VALUES ($1, $2, $3, $4, 'Description du groupe ' || $3, $5, 0.5, 0, 0, 1000, $6, $7)`,
				runID, r[0], r[1], r[2], i+1, r[3], r[4]); err != nil {
				return err
			}
		}
		return nil
	})
}

func typologyFromCatalog(t *testing.T, srvURL string) catalog.Layer {
	t.Helper()
	var body catalog.Catalog
	getJSON(t, srvURL+"/api/v1/layers", &body)
	for _, l := range body.Layers {
		if l.ID == typologyLayer {
			return l
		}
	}
	t.Fatalf("layer %s not served", typologyLayer)
	return catalog.Layer{}
}

func TestAnalyticsLayers(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatalf("import registre: %v", err)
	}
	srv := newServer(t, db, "testdata/catalog-analytics.yaml")
	cat, err := catalog.Load("testdata/catalog-analytics.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Lyon, inside the Rhône fixture (a square around it).
	lx, ly := tileAt(4.85, 45.75, 6)

	t.Run("the results table of every analytics layer is checked at start-up", func(t *testing.T) {
		if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, cat); err != nil {
			t.Fatalf("valid catalog: %v", err)
		}
		production, err := catalog.Load("../../configs/layers.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if err := httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, production); err != nil {
			t.Fatalf("configs/layers.yaml against the migrations: %v", err)
		}
		missingTable := cat.Layers[1]
		missingTable.Analytics = &catalog.AnalyticsSource{Analysis: "absente", Territory: catalog.TerritoryDepartement}
		missingColumn := cat.Layers[1]
		missingColumn.Attributes = append(slices.Clone(missingColumn.Attributes),
			catalog.DisplayAttribute{Attribute: "inexistante", Label: "X", Kind: catalog.DisplayText})
		broken := *cat
		broken.Layers = []catalog.Layer{missingTable, missingColumn}
		err = httpapi.CheckAnalyticsLayers(t.Context(), db.Pool, &broken)
		if err == nil || !strings.Contains(err.Error(), "analytics.analytics_absente does not exist") ||
			!strings.Contains(err.Error(), "has no column inexistante") {
			t.Fatalf("err = %v, want the missing table and column", err)
		}
	})

	t.Run("before any run the layer is served as not computed, and empty", func(t *testing.T) {
		l := typologyFromCatalog(t, srv.URL)
		if l.Analytics == nil || l.Analytics.Run != nil || l.Analytics.Analysis != "typologie" ||
			l.Analytics.Territory != catalog.TerritoryDepartement || l.ExportAllowed {
			t.Fatalf("layer = %+v", l)
		}
		if g, _ := l.Filter("groupe"); len(g.Values) != 0 {
			t.Fatalf("group values before any run: %+v", g.Values)
		}
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {typologyLayer}})
		if res.StatusCode != http.StatusOK || len(fc.Features) != 0 || *fc.Total != 0 {
			t.Fatalf("got %d, %d features", res.StatusCode, len(fc.Features))
		}
		if tile := getTile(t, srv.URL, typologyLayer, 6, lx, ly, "", ""); tile.status != http.StatusNoContent {
			t.Fatalf("tile status = %d, want 204", tile.status)
		}
	})

	writeTypology(t, db, "1", [][5]any{
		{"07", "1", "Profil éolien", 12.5, false},
		{"69", "2", "Profil ferroviaire", 2.0, false},
		{"75", "3", "Profil urbain", nil, true},
		// Not a territory of the reference: never drawn.
		{"2A", "1", "Profil éolien", 1.0, true},
	})
	before := getTile(t, srv.URL, typologyLayer, 6, lx, ly, "", "")
	writeTypology(t, db, "2", [][5]any{
		{"07", "1", "Profil éolien", 12.5, false},
		{"35", "1", "Profil éolien", 8.0, true},
		{"69", "2", "Profil ferroviaire", 2.0, false},
		{"75", "3", "Profil urbain", nil, true},
		{"2A", "1", "Profil éolien", 1.0, true},
	})

	t.Run("the catalog serves the latest run, its groups and their colours", func(t *testing.T) {
		l := typologyFromCatalog(t, srv.URL)
		a := l.Analytics
		if a.Run == nil || a.Run.Version != "2" || a.Run.ComputedAt.IsZero() {
			t.Fatalf("run = %+v", a.Run)
		}
		if g := a.Groups; g == nil || g.Attribute != "groupe" || g.Label != "groupe_libelle" ||
			g.Description != "groupe_description" || g.Rank != "rang_typique" {
			t.Fatalf("groups = %+v", a.Groups)
		}
		f, _ := l.Filter("groupe")
		want := []catalog.FilterValue{{Value: "1", Label: "Profil éolien"}, {Value: "2", Label: "Profil ferroviaire"}, {Value: "3", Label: "Profil urbain"}}
		if !slices.Equal(f.Values, want) {
			t.Fatalf("group filter values = %+v", f.Values)
		}
		colors := l.Style.ColorBy
		if colors == nil || colors.Attribute != "groupe" ||
			!slices.Equal(colors.Colors, []catalog.ValueColor{{Value: "1", Color: "#111111"}, {Value: "2", Color: "#222222"}}) {
			t.Fatalf("colorBy = %+v", colors)
		}
		// The loaded catalog is not changed by serving it.
		if f, _ := cat.Layers[1].Filter("groupe"); len(f.Values) != 0 || cat.Layers[1].Style.ColorBy != nil {
			t.Fatalf("catalog changed: %+v", cat.Layers[1])
		}
	})

	t.Run("the rows are served as territories, with their columns as attributes", func(t *testing.T) {
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {typologyLayer}})
		if res.StatusCode != http.StatusOK || *fc.Total != 4 {
			t.Fatalf("got %d, total %v", res.StatusCode, fc.Total)
		}
		if got := ids(fc); !slices.Equal(got, []string{
			"typologie-departements:07", "typologie-departements:35", "typologie-departements:69", "typologie-departements:75",
		}) {
			t.Fatalf("ids = %v", got)
		}
		var rhone feature
		for _, f := range fc.Features {
			if f.ID == "typologie-departements:69" {
				rhone = f
			}
		}
		p := rhone.Properties
		if rhone.Geometry.Type != "MultiPolygon" || p["name"] != "Rhône" || p["departement"] != "69" || p["region"] != "84" ||
			p["groupe"] != "2" || p["groupe_libelle"] != "Profil ferroviaire" || p["eolien_densite"] != 2.0 ||
			p["rang_typique"] != 3.0 || p["port"] != false {
			t.Fatalf("Rhône = %s", mustJSON(t, rhone))
		}
		for _, key := range []string{"run_id", "dataset", "subcategory"} {
			if _, ok := p[key]; ok {
				t.Fatalf("property %s served: %s", key, mustJSON(t, p))
			}
		}
	})

	t.Run("filters by group, attribute, territory, name and extent", func(t *testing.T) {
		cases := []struct {
			params url.Values
			want   []string
		}{
			{url.Values{"attr.groupe": {"1"}}, []string{"07", "35"}},
			{url.Values{"attr.groupe": {"2,3"}}, []string{"69", "75"}},
			// A well-formed group of another run: nothing, not an error.
			{url.Values{"attr.groupe": {"9"}}, nil},
			{url.Values{"attr.eolien_densite.min": {"5"}}, []string{"07", "35"}},
			{url.Values{"attr.port": {"true"}}, []string{"35", "75"}},
			{url.Values{"region": {"84"}}, []string{"07", "69"}},
			{url.Values{"departement": {"75"}}, []string{"75"}},
			{url.Values{"q": {"rhone"}}, []string{"69"}},
			{url.Values{"bbox": {"-3,47,0,49"}}, []string{"35"}},
		}
		for _, c := range cases {
			c.params.Set("layer", typologyLayer)
			fc, res := listInfrastructures(t, srv, c.params)
			var got []string
			for _, id := range ids(fc) {
				got = append(got, strings.TrimPrefix(id, typologyLayer+":"))
			}
			if res.StatusCode != http.StatusOK || !slices.Equal(got, c.want) {
				t.Fatalf("%s: got %d %v, want %v", c.params.Encode(), res.StatusCode, got, c.want)
			}
		}
		for _, bad := range []url.Values{
			{"attr.groupe": {"Groupe 1"}},
			{"attr.silhouette.min": {"0"}},
			{"attr.subcategory": {"eolien"}},
		} {
			bad.Set("layer", typologyLayer)
			var body errorBody
			res := getJSON(t, srv.URL+"/api/v1/infrastructures?"+bad.Encode(), &body)
			if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" {
				t.Fatalf("%s: got %d %+v, want 400", bad.Encode(), res.StatusCode, body)
			}
		}
	})

	t.Run("tiles carry the group and its label, and change with a new run", func(t *testing.T) {
		tile := getTile(t, srv.URL, typologyLayer, 6, lx, ly, "", "")
		if tile.status != http.StatusOK {
			t.Fatalf("tile status = %d", tile.status)
		}
		var rhone map[string]any
		for _, f := range tile.features {
			if f["id"] == "typologie-departements:69" {
				rhone = f
			}
		}
		if rhone == nil || rhone["name"] != "Rhône" || rhone["groupe"] != "2" || rhone["groupe_libelle"] != "Profil ferroviaire" ||
			rhone["eolien_densite"] != 2.0 {
			t.Fatalf("tile features = %v", tile.features)
		}
		if before.status != http.StatusOK || before.etag == "" || before.etag == tile.etag {
			t.Fatalf("ETag %q before the new run, %q after", before.etag, tile.etag)
		}
		if again := getTile(t, srv.URL, typologyLayer, 6, lx, ly, "", tile.etag); again.status != http.StatusNotModified {
			t.Fatalf("revalidation status = %d, want 304", again.status)
		}
		filtered := getTile(t, srv.URL, typologyLayer, 6, lx, ly, "attr.groupe=1", "")
		for _, f := range filtered.features {
			if f["groupe"] != "1" {
				t.Fatalf("filtered tile = %v", filtered.features)
			}
		}
	})

	t.Run("an analytics feature has no Infrastructure sheet, no export, no indicator and no search hit", func(t *testing.T) {
		var body errorBody
		if res := getJSON(t, srv.URL+"/api/v1/infrastructures/typologie-departements:69", &body); res.StatusCode != http.StatusNotFound {
			t.Fatalf("sheet: %d", res.StatusCode)
		}
		res := getJSON(t, srv.URL+"/api/v1/export?format=csv&layer="+typologyLayer, &body)
		if res.StatusCode != http.StatusForbidden || body.Error.Code != "export_forbidden" ||
			!strings.Contains(body.Error.Message, "résultats d'une analyse") {
			t.Fatalf("export: %d %+v", res.StatusCode, body)
		}
		var stats struct {
			Indicators []struct {
				Layer string `json:"layer"`
			} `json:"indicators"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/overview", &stats)
		if len(stats.Indicators) == 0 {
			t.Fatal("no indicator at all")
		}
		for _, i := range stats.Indicators {
			if i.Layer == typologyLayer {
				t.Fatalf("indicator for the analytics layer: %+v", stats.Indicators)
			}
		}
		var search struct {
			Infrastructures []json.RawMessage `json:"infrastructures"`
		}
		getJSON(t, srv.URL+"/api/v1/search?q=rhone", &search)
		if len(search.Infrastructures) != 0 {
			t.Fatalf("search = %s", search.Infrastructures)
		}
	})
}
