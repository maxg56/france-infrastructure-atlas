package httpapi_test

import (
	"math"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// Great-circle figures on a sphere of radius 6371 km, an independent
// reference for PostGIS's ellipsoidal ones (they agree within 0.5 %).
const earthRadiusKm = 6371.0

func meridianKm(fromLat, toLat float64) float64 {
	return earthRadiusKm * (toLat - fromLat) * math.Pi / 180
}

// boxKm2 is the area of a longitude/latitude box.
func boxKm2(minLon, minLat, maxLon, maxLat float64) float64 {
	rad := math.Pi / 180
	return earthRadiusKm * earthRadiusKm * (maxLon - minLon) * rad * (math.Sin(maxLat*rad) - math.Sin(minLat*rad))
}

func within1Percent(got, want float64) bool { return math.Abs(got-want) <= 0.01*want }

func railLine(id, kind, coords string) ingestion.Record {
	return ingestion.Record{
		SourceID: id, Name: "Ligne " + id, Layer: "rail-lignes", Subcategory: kind,
		Geometry: []byte(`{"type":"LineString","coordinates":` + coords + `}`),
	}
}

func TestLengthsAndDensities(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	lines := memAdapter{
		meta: ingestion.Dataset{
			ID: "sncf-lignes", Name: "Lignes", Publisher: "SNCF Réseau", License: "ODbL",
			LicenseURL: "https://example.org", SourceURL: "https://example.org", ValidationStatus: ingestion.Approved,
		},
		records: []ingestion.Record{
			// Along the 4.5° E meridian: 44.5° → 46.5° lies in Auvergne-Rhône-Alpes
			// (43.95° → 46.65° in the fixtures); 46.5° → 47.5° leaves it at 46.65°.
			railLine("a", "lgv", `[[4.5,44.5],[4.5,46.5]]`),
			railLine("b", "classique", `[[4.5,46.5],[4.5,47.5]]`),
		},
	}
	if _, err := ingestion.Run(t.Context(), db.Pool, lines); err != nil {
		t.Fatal(err)
	}

	t.Run("national length is measured on the ellipsoid, not in degrees", func(t *testing.T) {
		var body struct {
			Indicators []indicator `json:"indicators"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/overview", &body)
		length := byID(body.Indicators)["rail-lignes:length"]
		if length.Unit != "km" || length.Period == "" || len(length.Sources) != 1 || length.Limitations == "" {
			t.Fatalf("length = %+v", length)
		}
		if want := meridianKm(44.5, 47.5); !within1Percent(length.Value, want) {
			t.Fatalf("length = %v km, want %v ± 1 %%", length.Value, want)
		}
		b := breakdown(length)
		if !within1Percent(b["lgv"], meridianKm(44.5, 46.5)) || !within1Percent(b["classique"], meridianKm(46.5, 47.5)) {
			t.Fatalf("breakdown = %+v", length.Breakdown)
		}
	})

	t.Run("a région counts the part of each line inside it, and its density", func(t *testing.T) {
		var body struct {
			Regions []struct {
				Code       string      `json:"code"`
				Indicators []indicator `json:"indicators"`
			} `json:"regions"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/regions?region=84", &body)
		ind := byID(body.Regions[0].Indicators)
		want := meridianKm(44.5, 46.65)
		if got := ind["rail-lignes:length"].Value; !within1Percent(got, want) {
			t.Fatalf("length in 84 = %v, want %v", got, want)
		}
		density := ind["rail-lignes:density"]
		if density.Unit != "km/km²" || density.Limitations == "" {
			t.Fatalf("density = %+v", density)
		}
		if wantD := want / boxKm2(3.6, 43.95, 5.45, 46.65); !within1Percent(density.Value, wantD) {
			t.Fatalf("density in 84 = %v, want %v", density.Value, wantD)
		}
	})

	t.Run("départements get the same indicators, for comparison", func(t *testing.T) {
		var body struct {
			Departements []struct {
				Code       string      `json:"code"`
				Nom        string      `json:"nom"`
				Indicators []indicator `json:"indicators"`
			} `json:"departements"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/departements", &body)
		got := map[string]float64{}
		for _, d := range body.Departements {
			got[d.Code] = byID(d.Indicators)["rail-lignes:length"].Value
		}
		// Ardèche spans 44.15° → 45.35°, Rhône 45.25° → 46.45° in the fixtures.
		if !within1Percent(got["07"], meridianKm(44.5, 45.35)) || !within1Percent(got["69"], meridianKm(45.25, 46.45)) || got["35"] != 0 {
			t.Fatalf("lengths = %v", got)
		}
		var e errorBody
		if res := getJSON(t, srv.URL+"/api/v1/stats/departements?departement=2A", &e); res.StatusCode != 404 {
			t.Fatalf("unknown département: %d", res.StatusCode)
		}
	})
}
