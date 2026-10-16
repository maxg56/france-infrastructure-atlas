package httpapi_test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

func TestExport(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatal(err)
	}
	get := func(t *testing.T, q url.Values) *http.Response {
		t.Helper()
		res, err := http.Get(srv.URL + "/api/v1/export?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}

	t.Run("GeoJSON holds the filtered objects and the attributions", func(t *testing.T) {
		res := get(t, url.Values{"layer": {"production-installations"}, "format": {"geojson"}, "attr.subcategory": {"nucleaire"}})
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/geo+json" ||
			!strings.Contains(res.Header.Get("Content-Disposition"), `attachment; filename="production-installations.geojson"`) {
			t.Fatalf("got %d %v", res.StatusCode, res.Header)
		}
		var body struct {
			Type        string    `json:"type"`
			Features    []feature `json:"features"`
			Attribution string    `json:"attribution"`
			Sources     []struct {
				Name, Publisher, License, LicenseURL, SourceURL string
			} `json:"sources"`
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range body.Features {
			names = append(names, f.Properties["name"].(string))
			if _, ok := f.Properties["postesource"]; ok {
				t.Fatalf("non-whitelisted attribute exported: %v", f.Properties)
			}
		}
		slices.Sort(names)
		if body.Type != "FeatureCollection" || len(names) != 2 || !strings.Contains(names[0], "CATTENOM") || !strings.Contains(names[1], "CRUAS") {
			t.Fatalf("features = %v", names)
		}
		if body.Attribution != "Installations : © ODRE — Licence Ouverte" || len(body.Sources) != 1 ||
			body.Sources[0].License != "Licence Ouverte v2.0 (Etalab)" || body.Sources[0].SourceURL == "" {
			t.Fatalf("attribution = %q, sources = %+v", body.Attribution, body.Sources)
		}
	})

	t.Run("CSV holds one row per object of the bbox, each with its source and licence", func(t *testing.T) {
		res := get(t, url.Values{"layer": {"production-installations"}, "format": {"csv"}, "bbox": {"4.5,44.5,5,44.8"}})
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") {
			t.Fatalf("got %d %v", res.StatusCode, res.Header)
		}
		rows, err := csv.NewReader(res.Body).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("rows = %v", rows)
		}
		row := map[string]string{}
		for i, h := range rows[0] {
			row[h] = rows[1][i]
		}
		if !strings.Contains(row["nom"], "CRUAS") || row["longitude"] != "4.7597" || row["latitude"] != "44.6578" ||
			row["puissance_mw"] != "915" || row["region"] != "84" || row["licence"] != "Licence Ouverte v2.0 (Etalab)" ||
			row["source"] == "" || row["attribution"] != "Installations : © ODRE — Licence Ouverte" {
			t.Fatalf("row = %v", row)
		}
	})

	t.Run("a layer whose licence forbids export is refused with an explanation", func(t *testing.T) {
		res := get(t, url.Values{"layer": {"rail-gares"}, "format": {"csv"}})
		var body errorBody
		_ = json.NewDecoder(res.Body).Decode(&body)
		if res.StatusCode != http.StatusForbidden || body.Error.Code != "export_forbidden" || !strings.Contains(body.Error.Message, "licence") {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
	})

	t.Run("an unknown format or filter is a 400", func(t *testing.T) {
		for _, q := range []url.Values{
			{"layer": {"production-installations"}, "format": {"xlsx"}},
			{"layer": {"production-installations"}, "format": {"csv"}, "attr.nope": {"x"}},
		} {
			if res := get(t, q); res.StatusCode != http.StatusBadRequest {
				t.Fatalf("%v: %d", q, res.StatusCode)
			}
		}
	})
}
