package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type infrastructureResult struct {
	ID      string     `json:"id"`
	Layer   string     `json:"layer"`
	Label   string     `json:"label"`
	Context string     `json:"context"`
	BBox    [4]float64 `json:"bbox"`
}

func named(id, name string, lon, lat float64) ingestion.Record {
	r := plant(id, "nucleaire", lon, lat, 1300)
	r.Name = name
	return r
}

func TestInfrastructureSearch(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	if _, err := ingestion.Run(t.Context(), db.Pool, plants("test-plants-precise",
		named("fla", "Centrale nucléaire de Flamanville", -1.88, 49.54),
		named("gen", "Barrage de Génissiat", 5.81, 46.05),
		named("cru", "CENTRALE NUCLEAIRE DE CRUAS", 4.76, 44.63),
		named("cru2", "Cruas-Meysse 2", 4.75, 44.62),
	)); err != nil {
		t.Fatal(err)
	}

	names := func(t *testing.T, params url.Values) []string {
		t.Helper()
		fc, res := listInfrastructures(t, srv, params)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", res.StatusCode)
		}
		var out []string
		for _, f := range fc.Features {
			out = append(out, f.Properties["name"].(string))
		}
		slices.Sort(out)
		return out
	}

	t.Run("q finds a name anywhere in it, ignoring case and accents", func(t *testing.T) {
		for q, want := range map[string][]string{
			"flamanville":  {"Centrale nucléaire de Flamanville"},
			"GENISSIAT":    {"Barrage de Génissiat"},
			"nucléaire":    {"CENTRALE NUCLEAIRE DE CRUAS", "Centrale nucléaire de Flamanville"},
			"cruas meysse": {"Cruas-Meysse 2"},
			"100%":         nil,
		} {
			got := names(t, url.Values{"layer": {"test-plants"}, "q": {q}})
			if !slices.Equal(got, want) {
				t.Errorf("q=%q: %v, want %v", q, got, want)
			}
		}
	})

	t.Run("q combines with the other filters", func(t *testing.T) {
		got := names(t, url.Values{"layer": {"test-plants"}, "q": {"centrale"}, "region": {"84"}})
		if !slices.Equal(got, []string{"CENTRALE NUCLEAIRE DE CRUAS"}) {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("q needs two to a hundred characters", func(t *testing.T) {
		var body errorBody
		res := getJSON(t, srv.URL+"/api/v1/infrastructures?layer=test-plants&q=a", &body)
		if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
	})

	t.Run("the place search also offers infrastructures of catalog layers", func(t *testing.T) {
		var body struct {
			Results         []searchResult         `json:"results"`
			Infrastructures []infrastructureResult `json:"infrastructures"`
		}
		res := getJSON(t, srv.URL+"/api/v1/search?q=cruas", &body)
		if res.StatusCode != http.StatusOK || len(body.Infrastructures) != 2 {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
		// Names starting with the query come first.
		first := body.Infrastructures[0]
		if first.ID != "test-plants-precise:cru2" || first.Layer != "test-plants" || first.Label != "Cruas-Meysse 2" ||
			first.Context != "Centrales de test · Auvergne-Rhône-Alpes" ||
			first.BBox[0] != 4.75 || first.BBox[1] != 44.62 || first.BBox[2] != 4.75 || first.BBox[3] != 44.62 {
			t.Fatalf("first = %+v", first)
		}
		// Communes are still found.
		res = getJSON(t, srv.URL+"/api/v1/search?q=lyon", &body)
		if len(body.Results) != 2 || len(body.Infrastructures) != 0 {
			t.Fatalf("lyon: %+v", body)
		}
	})
}
