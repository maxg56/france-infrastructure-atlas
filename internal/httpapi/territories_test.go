package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type territory struct {
	Code   string     `json:"code"`
	Nom    string     `json:"nom"`
	Region string     `json:"region"`
	BBox   [4]float64 `json:"bbox"`
}

type searchResult struct {
	Type    string     `json:"type"`
	Code    string     `json:"code"`
	Label   string     `json:"label"`
	Context string     `json:"context"`
	BBox    [4]float64 `json:"bbox"`
}

func TestTerritories(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatalf("import: %v", err)
	}

	t.Run("regions and départements of metropolitan France, with their extent", func(t *testing.T) {
		var body struct {
			Regions      []territory `json:"regions"`
			Departements []territory `json:"departements"`
		}
		res := getJSON(t, srv.URL+"/api/v1/regions", &body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", res.StatusCode)
		}
		var regions, deps []string
		for _, r := range body.Regions {
			regions = append(regions, r.Code)
		}
		for _, d := range body.Departements {
			deps = append(deps, d.Code+"/"+d.Region)
		}
		if !slices.Equal(regions, []string{"11", "44", "53", "84"}) {
			t.Fatalf("regions = %v (overseas must be excluded)", regions)
		}
		if !slices.Equal(deps, []string{"07/84", "35/53", "57/44", "69/84", "75/11"}) {
			t.Fatalf("departements = %v", deps)
		}
		b := body.Departements[0].BBox
		if b[0] != 3.8 || b[1] != 44.15 || b[2] != 5 || b[3] != 45.35 {
			t.Fatalf("Ardèche bbox = %v", b)
		}
	})

	search := func(t *testing.T, q string) ([]searchResult, *http.Response) {
		t.Helper()
		var body struct {
			Results []searchResult `json:"results"`
		}
		res := getJSON(t, srv.URL+"/api/v1/search?"+url.Values{"q": {q}}.Encode(), &body)
		return body.Results, res
	}

	t.Run("search finds communes, best match first, with their context", func(t *testing.T) {
		results, res := search(t, "lyon")
		if res.StatusCode != http.StatusOK || len(results) != 2 {
			t.Fatalf("got %d %+v", res.StatusCode, results)
		}
		first := results[0]
		if first.Type != "commune" || first.Code != "69123" || first.Label != "Lyon" ||
			first.Context != "Rhône · Auvergne-Rhône-Alpes" || first.BBox[0] >= first.BBox[2] {
			t.Fatalf("first = %+v", first)
		}
		if results[1].Code != "69381" {
			t.Fatalf("second = %+v, want the arrondissement", results[1])
		}
	})

	t.Run("search ignores case and accents and covers régions and départements", func(t *testing.T) {
		results, _ := search(t, "ILE-DE")
		if len(results) != 1 || results[0].Type != "region" || results[0].Label != "Île-de-France" {
			t.Fatalf("results = %+v", results)
		}
		results, _ = search(t, "ardeche")
		if len(results) != 1 || results[0].Type != "departement" || results[0].Code != "07" || results[0].Context != "Auvergne-Rhône-Alpes" {
			t.Fatalf("results = %+v", results)
		}
	})

	t.Run("search excludes overseas territories", func(t *testing.T) {
		if results, _ := search(t, "basse-terre"); len(results) != 0 {
			t.Fatalf("results = %+v", results)
		}
	})

	t.Run("search needs at least two characters", func(t *testing.T) {
		var body errorBody
		res := getJSON(t, srv.URL+"/api/v1/search?q=a", &body)
		if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
	})

	t.Run("infrastructures can be filtered by région and département", func(t *testing.T) {
		for q, want := range map[string][]string{
			"region=53":      {"odre-registre-production:h"},
			"departement=07": {"odre-registre-production:17W100P100P0291B"},
			"region=84":      {"odre-registre-production:17W100P100P0291B"},
			"region=93":      {},
			"departement=2A": {},
		} {
			params, _ := url.ParseQuery(q)
			params.Set("layer", "production-installations")
			fc, res := listInfrastructures(t, srv, params)
			if res.StatusCode != http.StatusOK || len(fc.Features) != len(want) {
				t.Fatalf("%s: got %d %v", q, res.StatusCode, ids(fc))
			}
			for i, f := range fc.Features {
				if len(f.ID) < len(want[i]) || f.ID[:len(want[i])] != want[i] {
					t.Fatalf("%s: ids = %v, want prefixes %v", q, ids(fc), want)
				}
			}
		}
	})

	t.Run("malformed territory codes are rejected", func(t *testing.T) {
		for _, q := range []string{"region=abc", "departement=1234", "region=5%27%3B"} {
			var body errorBody
			res := getJSON(t, srv.URL+"/api/v1/infrastructures?layer=production-installations&"+q, &body)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s: status = %d", q, res.StatusCode)
			}
		}
	})
}
