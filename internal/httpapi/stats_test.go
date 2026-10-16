package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type statSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Publisher string `json:"publisher"`
	License   string `json:"license"`
	SourceURL string `json:"sourceUrl"`
}

type indicator struct {
	ID          string       `json:"id"`
	Layer       string       `json:"layer"`
	Family      string       `json:"family"`
	Label       string       `json:"label"`
	Value       float64      `json:"value"`
	Unit        string       `json:"unit"`
	Period      string       `json:"period"`
	Sources     []statSource `json:"sources"`
	Limitations string       `json:"limitations"`
	Breakdown   []struct {
		Key   string  `json:"key"`
		Label string  `json:"label"`
		Value float64 `json:"value"`
	} `json:"breakdown"`
}

func byID(list []indicator) map[string]indicator {
	m := map[string]indicator{}
	for _, i := range list {
		m[i.ID] = i
	}
	return m
}

func breakdown(i indicator) map[string]float64 {
	m := map[string]float64{}
	for _, b := range i.Breakdown {
		m[b.Key] = b.Value
	}
	return m
}

func TestStats(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	// Cruas 915 MW (84), Cattenom 1300 MW (44), Rance 12 MW wind (53), Grenelle 60 MW thermal (11).
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatal(err)
	}
	importedOn := func(t *testing.T) string {
		t.Helper()
		d := datasetsByID(t, srv.URL)["odre-registre-production"]
		return d.UpdatedAt.UTC().Format("2006-01-02")
	}

	// Every indicator states its unit, period, sources and limitations.
	checkMeta := func(t *testing.T, i indicator) {
		t.Helper()
		if i.Unit == "" || i.Period != importedOn(t) || i.Limitations == "" || len(i.Sources) != 1 ||
			i.Sources[0].ID != "odre-registre-production" || i.Sources[0].License == "" ||
			i.Sources[0].Publisher == "" || i.Sources[0].SourceURL == "" {
			t.Fatalf("%s: metadata = %+v", i.ID, i)
		}
	}

	t.Run("national indicators count installations and sum power by filière", func(t *testing.T) {
		var body struct {
			Indicators []indicator `json:"indicators"`
		}
		res := getJSON(t, srv.URL+"/api/v1/stats/overview", &body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", res.StatusCode)
		}
		ind := byID(body.Indicators)
		count, ok := ind["production-installations:count"]
		if !ok {
			t.Fatalf("indicators = %+v", body.Indicators)
		}
		checkMeta(t, count)
		if count.Value != 4 || count.Family != "production" || count.Unit != "installations" {
			t.Fatalf("count = %+v", count)
		}
		if b := breakdown(count); b["nucleaire"] != 2 || b["eolien"] != 1 || b["thermique"] != 1 || len(b) != 3 {
			t.Fatalf("count breakdown = %+v", count.Breakdown)
		}
		if count.Breakdown[0].Label != "Nucléaire" {
			t.Fatalf("breakdown labels = %+v", count.Breakdown)
		}

		power := ind["production-installations:puissance_mw"]
		checkMeta(t, power)
		if power.Value != 2287 || power.Unit != "MW" || power.Label != "Puissance installée" {
			t.Fatalf("power = %+v", power)
		}
		if b := breakdown(power); b["nucleaire"] != 2215 || b["eolien"] != 12 || b["thermique"] != 60 {
			t.Fatalf("power breakdown = %+v", power.Breakdown)
		}

		// A layer with nothing published has no indicator rather than a zero.
		if _, ok := ind["rail-lignes:count"]; ok {
			t.Fatalf("unpublished layer has indicators: %+v", ind["rail-lignes:count"])
		}
	})

	type region struct {
		Code       string      `json:"code"`
		Nom        string      `json:"nom"`
		Indicators []indicator `json:"indicators"`
	}

	t.Run("regional indicators split the same figures by région", func(t *testing.T) {
		var body struct {
			Regions []region `json:"regions"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/regions", &body)
		got := map[string]map[string]indicator{}
		for _, r := range body.Regions {
			got[r.Code] = byID(r.Indicators)
		}
		if len(body.Regions) != 4 || body.Regions[0].Code != "11" || body.Regions[0].Nom != "Île-de-France" {
			t.Fatalf("regions = %+v", body.Regions)
		}
		for code, want := range map[string]float64{"11": 60, "44": 1300, "53": 12, "84": 915} {
			p := got[code]["production-installations:puissance_mw"]
			checkMeta(t, p)
			if p.Value != want {
				t.Errorf("%s: power = %v, want %v", code, p.Value, want)
			}
			if c := got[code]["production-installations:count"]; c.Value != 1 {
				t.Errorf("%s: count = %v", code, c.Value)
			}
		}
		// The breakdown keeps every declared filière, so régions compare value by value.
		if b := breakdown(got["53"]["production-installations:count"]); b["eolien"] != 1 || b["nucleaire"] != 0 || len(b) != 3 {
			t.Fatalf("Bretagne breakdown = %+v", got["53"]["production-installations:count"].Breakdown)
		}
	})

	t.Run("one région can be asked for", func(t *testing.T) {
		var body struct {
			Regions []region `json:"regions"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/regions?region=84", &body)
		if len(body.Regions) != 1 || byID(body.Regions[0].Indicators)["production-installations:puissance_mw"].Value != 915 {
			t.Fatalf("regions = %+v", body.Regions)
		}
		var e errorBody
		if res := getJSON(t, srv.URL+"/api/v1/stats/regions?region=xx", &e); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid code: %d", res.StatusCode)
		}
		if res := getJSON(t, srv.URL+"/api/v1/stats/regions?region=93", &e); res.StatusCode != http.StatusNotFound || e.Error.Code != "not_found" {
			t.Fatalf("unknown région: %d %+v", res.StatusCode, e)
		}
	})
}
