package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/paulmach/orb/encoding/mvt"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/sncf"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// tileAt returns the z/x/y tile containing a lon/lat position.
func tileAt(lon, lat float64, z int) (x, y int) {
	n := math.Exp2(float64(z))
	x = int((lon + 180) / 360 * n)
	r := lat * math.Pi / 180
	y = int((1 - math.Log(math.Tan(r)+1/math.Cos(r))/math.Pi) / 2 * n)
	return x, y
}

type tileResponse struct {
	status   int
	etag     string
	features []map[string]any
}

func getTile(t *testing.T, base, layer string, z, x, y int, query string, etag string) tileResponse {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/tiles/%s/%d/%d/%d?%s", base, layer, z, x, y, query), nil)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	out := tileResponse{status: res.StatusCode, etag: res.Header.Get("ETag")}
	if res.StatusCode == http.StatusOK {
		if ct := res.Header.Get("Content-Type"); ct != "application/vnd.mapbox-vector-tile" {
			t.Fatalf("Content-Type = %q", ct)
		}
		layers, err := mvt.Unmarshal(body)
		if err != nil {
			t.Fatalf("decode tile: %v", err)
		}
		for _, l := range layers {
			if l.Name != layer {
				t.Fatalf("tile layer = %q, want %q", l.Name, layer)
			}
			for _, f := range l.Features {
				out.features = append(out.features, f.Properties)
			}
		}
	}
	return out
}

// servePortal mimics an Opendatasoft portal: each dataset's JSON export is
// read from dir/<dataset id>.json.
func servePortal(t *testing.T, dir string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(r.URL.Path, "/api/explore/v2.1/catalog/datasets/")
		id, ok2 := strings.CutSuffix(id, "/exports/json")
		if !ok || !ok2 {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, id+".json"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func importSNCF(t *testing.T, db *testkit.PostGIS) {
	t.Helper()
	portal := servePortal(t, "testdata/sncf")
	if _, err := ingestion.Run(t.Context(), db.Pool, sncf.NewLinesAdapter(portal)); err != nil {
		t.Fatalf("import lines: %v", err)
	}
	if _, err := ingestion.Run(t.Context(), db.Pool, sncf.NewStationsAdapter(portal)); err != nil {
		t.Fatalf("import stations: %v", err)
	}
}

func TestRail(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	importSNCF(t, db)

	lines := func(t *testing.T, q string) map[string]map[string]any {
		t.Helper()
		params, _ := url.ParseQuery(q)
		params.Set("layer", "rail-lignes")
		fc, res := listInfrastructures(t, srv, params)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d", res.StatusCode)
		}
		out := map[string]map[string]any{}
		for _, f := range fc.Features {
			out[f.ID] = f.Properties
		}
		return out
	}

	t.Run("line sections combine type, electrification, status, name and speed by kilometre points", func(t *testing.T) {
		all := lines(t, "")
		if len(all) != 4 {
			t.Fatalf("sections = %d, want 4 (the one without geometry is rejected)", len(all))
		}
		lgv := all["sncf-lignes:752000:000+000:010+000"]
		if lgv["name"] != "LGV Rhône-Alpes" || lgv["subcategory"] != "lgv" || lgv["electrification"] != "25kv-ac" ||
			lgv["statut"] != "exploitee" || lgv["vitesse_max_kmh"] != 300.0 || lgv["voies"] != "Double voie" ||
			lgv["code_ligne"] != "752000" || lgv["longueur_km"] != 10.0 || lgv["region"] != "84" {
			t.Fatalf("LGV = %v", lgv)
		}
		// 15 of 20 km at 1.5 kV, 3 km at 25 kV: the majority wins.
		classic := all["sncf-lignes:830000:000+000:020+000"]
		if classic["subcategory"] != "classique" || classic["electrification"] != "1-5kv-dc" || classic["vitesse_max_kmh"] != 160.0 {
			t.Fatalf("classic = %v", classic)
		}
		neutral := all["sncf-lignes:830000:020+000:030+000"]
		if neutral["statut"] != "neutralisee" || neutral["electrification"] != "aucune" || neutral["vitesse_max_kmh"] != nil {
			t.Fatalf("neutralised = %v", neutral)
		}
		// Negative kilometre points ("000-500") are before the origin.
		closed := all["sncf-lignes:999000:000-500:004+500"]
		// Only 0.5 of its 5 km is electrified: the section counts as not electrified.
		if closed["name"] != "Ligne 999000" || closed["subcategory"] != "voie-etroite" || closed["longueur_km"] != 5.0 ||
			closed["statut"] != "fermee" || closed["electrification"] != "aucune" {
			t.Fatalf("closed = %v", closed)
		}
	})

	t.Run("a section published in several pieces is one feature", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"rail-lignes"}, "bbox": {"-3,47,-1,49"}})
		if len(fc.Features) != 1 || fc.Features[0].Geometry.Type != "MultiLineString" {
			t.Fatalf("features = %+v", fc.Features)
		}
		var parts [][][2]float64
		if err := json.Unmarshal(fc.Features[0].Geometry.Coordinates, &parts); err != nil || len(parts) != 2 {
			t.Fatalf("parts = %v (%v), want the 2 distinct pieces", parts, err)
		}
	})

	t.Run("stations keep their best segment and position", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"rail-gares"}})
		var names []string
		for _, f := range fc.Features {
			names = append(names, f.Properties["name"].(string)+"/"+f.Properties["subcategory"].(string))
		}
		slices.Sort(names)
		want := []string{"Lyon Part-Dieu/gare-nationale", "Lyon Perrache/gare-nationale", "Lyon Vaise/gare-regionale"}
		if !slices.Equal(names, want) {
			t.Fatalf("stations = %v, want %v", names, want)
		}
	})

	t.Run("stations sized by category are neither ranked nor summed", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"rail-gares"}})
		if len(fc.Features) == 0 {
			t.Fatal("no station")
		}
		var d detail
		if res := getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape(fc.Features[0].ID), &d); res.StatusCode != http.StatusOK || d.Context != nil {
			t.Fatalf("got %d, context = %+v; want 200 without rank", res.StatusCode, d.Context)
		}
		var body struct {
			Indicators []indicator `json:"indicators"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/overview", &body)
		ind := byID(body.Indicators)
		if _, ok := ind["rail-gares:count"]; !ok {
			t.Fatalf("indicators = %+v, want the station count", body.Indicators)
		}
		if sum, ok := ind["rail-gares:subcategory"]; ok {
			t.Fatalf("sum by category = %+v, want none", sum)
		}
	})

	x, y := tileAt(4.85, 45.75, 8)

	t.Run("a tile over the network holds its sections with their filterable attributes", func(t *testing.T) {
		tile := getTile(t, srv.URL, "rail-lignes", 8, x, y, "", "")
		if tile.status != http.StatusOK || len(tile.features) != 3 {
			t.Fatalf("got %d with %d features", tile.status, len(tile.features))
		}
		for _, p := range tile.features {
			if p["id"] == nil || p["name"] == nil || p["subcategory"] == nil || p["electrification"] == nil || p["statut"] == nil {
				t.Fatalf("properties = %v", p)
			}
		}
	})

	t.Run("a tile elsewhere is empty", func(t *testing.T) {
		ex, ey := tileAt(7.5, 43.7, 8)
		tile := getTile(t, srv.URL, "rail-lignes", 8, ex, ey, "", "")
		if tile.status != http.StatusNoContent || len(tile.features) != 0 {
			t.Fatalf("got %d with %d features", tile.status, len(tile.features))
		}
	})

	t.Run("filters apply to tiles", func(t *testing.T) {
		tile := getTile(t, srv.URL, "rail-lignes", 8, x, y, "attr.electrification=25kv-ac", "")
		if len(tile.features) != 1 || tile.features[0]["subcategory"] != "lgv" {
			t.Fatalf("features = %v", tile.features)
		}
		var body errorBody
		res := getJSON(t, srv.URL+fmt.Sprintf("/api/v1/tiles/rail-lignes/8/%d/%d?attr.voltage=1", x, y), &body)
		if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" {
			t.Fatalf("undeclared filter: %d %+v", res.StatusCode, body)
		}
	})

	t.Run("invalid tile coordinates and unknown layers are rejected", func(t *testing.T) {
		for _, path := range []string{"rail-lignes/8/256/0", "rail-lignes/25/0/0", "rail-lignes/8/-1/0", "rail-lignes/a/b/c", "nope/8/1/1"} {
			res, err := http.Get(srv.URL + "/api/v1/tiles/" + path)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusBadRequest && res.StatusCode != http.StatusNotFound {
				t.Fatalf("%s: status %d", path, res.StatusCode)
			}
		}
	})

	t.Run("tiles are cached by published version: a new import changes the ETag", func(t *testing.T) {
		first := getTile(t, srv.URL, "rail-lignes", 8, x, y, "", "")
		if first.etag == "" {
			t.Fatal("no ETag")
		}
		if again := getTile(t, srv.URL, "rail-lignes", 8, x, y, "", first.etag); again.status != http.StatusNotModified {
			t.Fatalf("revalidation status = %d, want 304", again.status)
		}
		if filtered := getTile(t, srv.URL, "rail-lignes", 8, x, y, "attr.statut=exploitee", ""); filtered.etag == first.etag {
			t.Fatal("filters must be part of the ETag")
		}
		importSNCF(t, db)
		after := getTile(t, srv.URL, "rail-lignes", 8, x, y, "", first.etag)
		if after.status != http.StatusOK || after.etag == first.etag {
			t.Fatalf("after re-import: status %d, etag %q (was %q)", after.status, after.etag, first.etag)
		}
	})
}
