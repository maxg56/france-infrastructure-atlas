package httpapi_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	shp "github.com/jonas-p/go-shp"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/rrn"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type rrnPiece struct {
	route, lib, portee, gestionnaire string
	from, to                         float64
	line                             [][2]float64 // Lambert-93
}

// rrnZip builds the ministry's RRN archive: a VSMAP_TOUT shapefile (Lambert-93).
func rrnZip(t *testing.T, pieces []rrnPiece) []byte {
	t.Helper()
	dir := t.TempDir()
	base := filepath.Join(dir, "VSMAP_TOUT")
	w, err := shp.Create(base+".shp", shp.POLYLINE)
	if err != nil {
		t.Fatal(err)
	}
	fields := []shp.Field{
		shp.StringField("route", 30), shp.StringField("lib_rte", 30), shp.NumberField("dist_deb", 10),
		shp.NumberField("dist_fin", 10), shp.StringField("portee", 1), shp.StringField("gestionnai", 15),
	}
	if err := w.SetFields(fields); err != nil {
		t.Fatal(err)
	}
	for _, p := range pieces {
		pts := make([]shp.Point, len(p.line))
		for i, c := range p.line {
			pts[i] = shp.Point{X: c[0], Y: c[1]}
		}
		n := w.Write(shp.NewPolyLine([][]shp.Point{pts}))
		for k, v := range []any{p.route, p.lib, p.from, p.to, p.portee, p.gestionnaire} {
			if err := w.WriteAttribute(int(n), k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.Close()

	zipPath := filepath.Join(dir, "rrn.zip")
	out, _ := os.Create(zipPath)
	zw := zip.NewWriter(out)
	for _, ext := range []string{".shp", ".shx", ".dbf"} {
		f, _ := zw.Create("RRN_2025/VSMAP_TOUT" + ext)
		name := base + ext
		if ext == ".dbf" {
			// go-shp's writer names the dbf file "VSMAP_TOUTdbf" (no dot).
			name = base + "dbf"
		}
		src, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(f, src)
		src.Close()
	}
	zw.Close()
	out.Close()
	b, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// serveDataGouv mimics data.gouv.fr: the dataset API lists resources, the
// newest metropolitan shapefile being the archive.
func serveDataGouv(t *testing.T, archive []byte) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/1/datasets/" + rrn.DatasetID + "/":
			_ = json.NewEncoder(w).Encode(map[string]any{"resources": []map[string]any{
				// An older reference year re-uploaded later must not win.
				{"title": "RRN_2024_Métropole_SHP", "format": "zip", "url": srv.URL + "/old.zip", "last_modified": "2025-09-01T00:00:00"},
				{"title": "RRN_2025_Guadeloupe_SHP", "format": "zip", "url": srv.URL + "/dom.zip", "last_modified": "2025-07-25T00:00:00"},
				{"title": "RRN_2025_Métropole_Tab", "format": "zip", "url": srv.URL + "/tab.zip", "last_modified": "2025-07-25T00:00:00"},
				{"title": "RRN 2025 Metropole SHP", "format": "zip", "url": srv.URL + "/rrn.zip", "last_modified": "2025-07-22T00:00:00"},
			}})
		case "/rrn.zip":
			_, _ = w.Write(archive)
		default:
			http.Error(w, "wrong resource "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRoads(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")

	// Around Lyon, in Lambert-93.
	archive := rrnZip(t, []rrnPiece{
		{"69 A0007", "A7", "D", "ASF", 0, 1000, [][2]float64{{842000, 6519000}, {842500, 6518200}}},
		{"69 A0007", "A7", "D", "ASF", 1000, 2000, [][2]float64{{842500, 6518200}, {843000, 6517400}}},
		{"69 A0007", "A7", "G", "ASF", 0, 1000, [][2]float64{{842010, 6519000}, {842510, 6518200}}},
		{"69 N0346", "N346", "U", "DIRCE", 0, 800, [][2]float64{{846000, 6522000}, {846800, 6521500}}},
		{"69 N0007", "N7", "U", "AURA DIRCE", 0, 1500, [][2]float64{{838000, 6522000}, {839000, 6521000}}},
		{"69 A800103CD", "69A800103CD", "U", "APRR", 0, 300, [][2]float64{{841000, 6519000}, {841200, 6519100}}},
		{"67 D1004", "D1004", "U", "CEA", 0, 500, [][2]float64{{1040000, 6840000}, {1040500, 6840500}}},
		// Recorded on its opposite carriageway only, by an unknown manager.
		{"69 N0383", "N383", "G", "NOUVEAU GEST", 0, 700, [][2]float64{{845000, 6515000}, {845600, 6514600}}},
	})
	result, err := ingestion.Run(t.Context(), db.Pool, rrn.NewAdapter(serveDataGouv(t, archive)))
	if err != nil {
		t.Fatalf("import: %v (%+v)", err, result)
	}

	t.Run("motorways and national roads are grouped by road, département and manager", func(t *testing.T) {
		// Slip road and departmental road are left out; the opposite carriageway
		// of the A7 is dropped, but N383, recorded on that side only, is kept.
		if result.Imported != 4 || result.Skipped != 2 {
			t.Fatalf("result = %+v", result)
		}
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"routes-nationales"}})
		byName := map[string]feature{}
		for _, f := range fc.Features {
			byName[f.Properties["name"].(string)] = f
		}
		a7 := byName["A7"]
		if a7.Geometry.Type != "MultiLineString" || a7.Properties["subcategory"] != "autoroute" ||
			a7.Properties["gestionnaire"] != "ASF" || a7.Properties["gestionnaire_type"] != "concession" ||
			a7.Properties["longueur_km"] != 2.0 || a7.Properties["departement"] != "69" {
			t.Fatalf("A7 = %+v", a7)
		}
		var coords [][][2]float64
		_ = json.Unmarshal(a7.Geometry.Coordinates, &coords)
		if lon := coords[0][0][0]; lon < 4.7 || lon > 5.0 {
			t.Fatalf("A7 not reprojected from Lambert-93: %v", coords)
		}
		if n := byName["N346"].Properties; n["subcategory"] != "nationale" || n["gestionnaire_type"] != "etat" {
			t.Fatalf("N346 = %v", n)
		}
		if n := byName["N7"].Properties; n["gestionnaire_type"] != "collectivite" {
			t.Fatalf("N7 = %v", n)
		}
		if n := byName["N383"].Properties; n["gestionnaire_type"] != "autre" || n["longueur_km"] != 0.7 {
			t.Fatalf("N383 = %v", n)
		}
	})

	x, y := tileAt(4.83, 45.75, 9)
	t.Run("category and manager filters reduce the tiles", func(t *testing.T) {
		for q, want := range map[string]int{
			"":                                       4,
			"attr.subcategory=autoroute":             1,
			"attr.gestionnaire_type=etat":            1,
			"attr.gestionnaire_type=concession,etat": 2,
		} {
			if got := len(getTile(t, srv.URL, "routes-nationales", 9, x, y, q, "").features); got != want {
				t.Errorf("%q: %d features, want %d", q, got, want)
			}
		}
	})

	t.Run("the layer declares its attribution", func(t *testing.T) {
		var body struct {
			Layers []struct {
				ID          string `json:"id"`
				Attribution string `json:"attribution"`
			} `json:"layers"`
		}
		getJSON(t, srv.URL+"/api/v1/layers", &body)
		found := false
		for _, l := range body.Layers {
			if l.ID == "routes-nationales" {
				found = true
				if l.Attribution == "" {
					t.Fatal("no attribution")
				}
			}
		}
		if !found {
			t.Fatal("routes-nationales not in the catalog")
		}
	})

	t.Run("a missing archive fails the import", func(t *testing.T) {
		if _, err := ingestion.Run(t.Context(), db.Pool, rrn.NewAdapter(serveDataGouv(t, []byte("not a zip")))); err == nil {
			t.Fatal("import of a broken archive succeeded")
		}
	})
}
