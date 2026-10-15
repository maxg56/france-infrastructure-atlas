package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

func TestAttributeFilters(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatalf("import: %v", err)
	}

	names := func(t *testing.T, q string) []string {
		t.Helper()
		params, err := url.ParseQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		params.Set("layer", "production-installations")
		fc, res := listInfrastructures(t, srv, params)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", q, res.StatusCode)
		}
		var out []string
		for _, f := range fc.Features {
			out = append(out, f.Properties["name"].(string)[:8])
		}
		slices.Sort(out)
		return out
	}

	for q, want := range map[string][]string{
		"attr.subcategory=nucleaire":                           {"CATTEN03", "CRUA5N01"},
		"attr.subcategory=nucleaire,eolien":                    {"CATTEN03", "CRUA5N01", "PARC EOL"},
		"attr.puissance_mw.min=100":                            {"CATTEN03", "CRUA5N01"},
		"attr.puissance_mw.max=100":                            {"CHAUFFER", "PARC EOL"},
		"attr.puissance_mw.min=50&attr.puissance_mw.max=1000":  {"CHAUFFER", "CRUA5N01"},
		"attr.subcategory=thermique&attr.puissance_mw.min=100": nil,
		"attr.subcategory=nucleaire&region=44":                 {"CATTEN03"},
	} {
		t.Run(q, func(t *testing.T) {
			if got := names(t, q); !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}

	for name, q := range map[string]string{
		"undeclared attribute":   "attr.postesource=CRUAS",
		"undeclared enum value":  "attr.subcategory=banane",
		"range bound on an enum": "attr.subcategory.min=1",
		"enum value on a range":  "attr.puissance_mw=12",
		"non-numeric bound":      "attr.puissance_mw.min=beaucoup",
		"non-finite bound":       "attr.puissance_mw.min=NaN",
		"min above max":          "attr.puissance_mw.min=100&attr.puissance_mw.max=10",
		"empty enum":             "attr.subcategory=",
		"repeated parameter":     "attr.subcategory=nucleaire&attr.subcategory=eolien",
	} {
		t.Run(name, func(t *testing.T) {
			var body errorBody
			res := getJSON(t, srv.URL+"/api/v1/infrastructures?layer=production-installations&"+q, &body)
			if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" || body.Error.Message == "" {
				t.Fatalf("got %d %+v", res.StatusCode, body)
			}
		})
	}

	t.Run("the catalog declares the filters and the size style", func(t *testing.T) {
		var body struct {
			Layers []struct {
				ID    string `json:"id"`
				Style struct {
					SizeBy struct {
						Attribute string  `json:"attribute"`
						Max       float64 `json:"max"`
					} `json:"sizeBy"`
				} `json:"style"`
			} `json:"layers"`
		}
		getJSON(t, srv.URL+"/api/v1/layers", &body)
		if s := body.Layers[0].Style.SizeBy; s.Attribute != "puissance_mw" || s.Max != 1500 {
			t.Fatalf("style = %+v", body.Layers[0].Style)
		}
	})
}
