package httpapi_test

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/insee"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// inseeZip builds INSEE's archive of the populations légales: one CSV file
// per territorial level.
func inseeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serveBytes(t *testing.T, body []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func importPopulations(t *testing.T, db *testkit.PostGIS, archive []byte) (ingestion.Result, error) {
	t.Helper()
	return ingestion.Run(t.Context(), db.Pool, insee.NewAdapter(serveBytes(t, archive), "2021"))
}

// TestPopulations imports INSEE's populations légales from a local archive.
func TestPopulations(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	departements, err := os.ReadFile("testdata/insee/donnees_departements.csv")
	if err != nil {
		t.Fatal(err)
	}
	archive := inseeZip(t, map[string]string{
		"donnees_departements.csv": string(departements),
		// Other levels of the archive are not read.
		"donnees_communes.csv": "CODREG;REG;CODDEP;CODARR;CODCAN;CODCOM;COM;PMUN;PCAP;PTOT\n84;Auvergne-Rhône-Alpes;69;1;99;69123;Lyon;522250;7340;529590\n",
	})
	result, err := importPopulations(t, db, archive)
	if err != nil {
		t.Fatalf("import: %v (%+v)", err, result)
	}

	population := func(t *testing.T) map[string]float64 {
		t.Helper()
		rows, _ := db.Pool.Query(t.Context(), `
			SELECT territory, value FROM published_series_points
			WHERE dataset_id = 'insee-populations-legales' AND series = 'population' AND period = '2021' AND key = ''`)
		out := map[string]float64{}
		for rows.Next() {
			var code string
			var v float64
			if err := rows.Scan(&code, &v); err != nil {
				t.Fatal(err)
			}
			out[code] = v
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}

	t.Run("the population of each metropolitan département is published as a series value", func(t *testing.T) {
		// 10 metropolitan départements, Corsica included; 4 overseas skipped.
		if result.Imported != 10 || result.Skipped != 4 || result.Rejected != 0 {
			t.Fatalf("result = %+v", result)
		}
		got := population(t)
		if len(got) != 10 || got["69"] != 1883437 || got["2A"] != 160814 || got["75"] != 2133111 {
			t.Fatalf("populations = %v", got)
		}
		if _, ok := got["971"]; ok {
			t.Fatal("overseas département imported")
		}
		var status, license string
		if err := db.Pool.QueryRow(t.Context(),
			`SELECT validation_status, license FROM datasets WHERE id = 'insee-populations-legales'`).Scan(&status, &license); err != nil {
			t.Fatal(err)
		}
		if status != "approved" || !strings.Contains(license, "Licence Ouverte") {
			t.Fatalf("dataset = %s, %s", status, license)
		}
	})

	t.Run("the header of the published 2021 archive (codes in REG and DEP) is read too", func(t *testing.T) {
		_, rows, _ := strings.Cut(string(departements), "\n")
		published := "REG;Région;DEP;Département;NBARR;NBCAN;NBCOM;PMUN;PTOT\n" + rows
		res, err := importPopulations(t, db, inseeZip(t, map[string]string{"donnees_departements.csv": published}))
		if err != nil || res.Imported != 10 || res.Skipped != 4 {
			t.Fatalf("err = %v (%+v)", err, res)
		}
		if got := population(t); len(got) != 10 || got["69"] != 1883437 || got["2A"] != 160814 {
			t.Fatalf("populations = %v", got)
		}
	})

	t.Run("an unreadable archive fails and keeps the published version", func(t *testing.T) {
		header := "CODREG;REG;CODDEP;DEP;NBARR;NBCAN;NBCOM;PTOT\n84;Auvergne-Rhône-Alpes;69;Rhône;2;13;208;1907548\n"
		for name, broken := range map[string][]byte{
			"no départements file": inseeZip(t, map[string]string{"donnees_regions.csv": "REG;Région;PMUN\n84;ARA;8000000\n"}),
			"no PMUN column":       inseeZip(t, map[string]string{"donnees_departements.csv": header}),
			"not a zip archive":    departements,
		} {
			res, err := importPopulations(t, db, broken)
			if err == nil || !strings.Contains(err.Error(), "fichier source illisible") {
				t.Fatalf("%s: err = %v (%+v)", name, err, res)
			}
		}
		if got := population(t); len(got) != 10 {
			t.Fatalf("published populations after failures = %v", got)
		}
	})

	t.Run("a truncated file is refused by the volume check", func(t *testing.T) {
		lines := strings.SplitAfter(string(departements), "\n")
		res, err := importPopulations(t, db, inseeZip(t, map[string]string{"donnees_departements.csv": strings.Join(lines[:4], "")}))
		if err == nil || !strings.Contains(err.Error(), "baisse de volume") {
			t.Fatalf("err = %v (%+v)", err, res)
		}
	})

	srv := newServer(t, db, "../../configs/layers.yaml")

	t.Run("the import leaves statistics on datasets for the planner", func(t *testing.T) {
		var n int
		if err := db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stats WHERE tablename = 'datasets'`).Scan(&n); err != nil || n == 0 {
			t.Fatalf("statistics of datasets = %d (%v)", n, err)
		}
	})

	t.Run("population is not a dashboard series of the régions", func(t *testing.T) {
		// The Vaucluse (84) shares its code with Auvergne-Rhône-Alpes.
		vaucluse := string(departements) + "93;Provence-Alpes-Côte d'Azur;84;Vaucluse;3;17;151;564566;575930\n"
		if res, err := importPopulations(t, db, inseeZip(t, map[string]string{"donnees_departements.csv": vaucluse})); err != nil || res.Imported != 11 {
			t.Fatalf("err = %v (%+v)", err, res)
		}
		defer func() {
			if _, err := importPopulations(t, db, archive); err != nil {
				t.Error(err)
			}
		}()
		var body struct {
			Regions []struct {
				Series []series `json:"series"`
			} `json:"regions"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/regions?region=84", &body)
		for _, s := range body.Regions[0].Series {
			if s.ID == "population" {
				t.Fatalf("series = %+v", body.Regions[0].Series)
			}
		}
	})

	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatalf("set analytics password: %v", err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatalf("analytics login: %v", err)
	}

	t.Run("the analytics role reads the populations through the published series", func(t *testing.T) {
		var n int
		var rhone float64
		if err := analytics.QueryRow(t.Context(), `
			SELECT count(*), max(value) FILTER (WHERE territory = '69')
			FROM published_series_points WHERE series = 'population'`).Scan(&n, &rhone); err != nil {
			t.Fatal(err)
		}
		if n != 10 || rhone != 1883437 {
			t.Fatalf("count = %d, Rhône = %v", n, rhone)
		}
	})
}
