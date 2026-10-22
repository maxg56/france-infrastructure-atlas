package httpapi_test

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/maxg56/france-infrastructure-atlas/internal/database"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/ourairports"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/wikidata"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// haversineM is the great-circle distance in metres on the mean Earth sphere.
func haversineM(lon1, lat1, lon2, lat2 float64) float64 {
	const r = 6371008.8
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

// testPoints is a source of points of one layer, with this licence status.
func testPoints(id, layer string, status ingestion.ValidationStatus, records ...ingestion.Record) memAdapter {
	for i := range records {
		records[i].Layer = layer
	}
	return memAdapter{
		meta: ingestion.Dataset{
			ID: id, Name: id, Publisher: "Tests", License: "Licence Ouverte v2.0",
			LicenseURL: "https://example.org/licence", SourceURL: "https://example.org/" + id,
			ValidationStatus: status,
		},
		records: records,
	}
}

func point(id, name, subcategory string, lon, lat float64) ingestion.Record {
	return ingestion.Record{
		SourceID: id, Name: name, Subcategory: subcategory, SRID: 4326,
		Geometry: json.RawMessage(`{"type":"Point","coordinates":[` + ftoa(lon) + `,` + ftoa(lat) + `]}`),
	}
}

type nearest struct {
	ID       *string
	Name     *string
	Distance *float64
}

type accessRow struct {
	Code, Nom, Departement, Region string
	Gare, Aeroport, Port           nearest
}

func TestCommunesAccessibility(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	importSNCF(t, db)
	cat := loadTestCatalog(t)
	for _, a := range []ingestion.Adapter{
		ourairports.NewAdapter(serveFile(t, "testdata/ourairports/airports.csv")),
		wikidata.NewPortsAdapter(serveFile(t, "testdata/wikidata/ports.json")),
		// An LNG terminal is not a commercial port, even right at Cruas.
		testPoints("test-terminaux", "ports", ingestion.Approved, point("cruas", "Terminal de Cruas", "terminal-methanier", 4.7597, 44.6578)),
		// A station of a source whose licence is then rejected (below).
		testPoints("test-gares", "rail-gares", ingestion.Approved, point("sm", "Gare de Saint-Malo", "gare-nationale", -1.99, 48.64)),
	} {
		if _, err := ingestion.Run(t.Context(), db.Pool, a, ingestion.WithCatalog(cat)); err != nil {
			t.Fatalf("import %s: %v", a.Dataset().ID, err)
		}
	}
	if _, err := db.Pool.Exec(t.Context(), `UPDATE datasets SET validation_status = 'rejected' WHERE id = 'test-gares'`); err != nil {
		t.Fatal(err)
	}
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatal(err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatal(err)
	}

	rows, _ := analytics.Query(t.Context(), `SELECT * FROM communes_accessibilite ORDER BY code`)
	communes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (accessRow, error) {
		var c accessRow
		err := r.Scan(&c.Code, &c.Nom, &c.Departement, &c.Region,
			&c.Gare.ID, &c.Gare.Name, &c.Gare.Distance,
			&c.Aeroport.ID, &c.Aeroport.Name, &c.Aeroport.Distance,
			&c.Port.ID, &c.Port.Name, &c.Port.Distance)
		return c, err
	})
	if err != nil {
		t.Fatalf("the analytics role reads communes_accessibilite: %v", err)
	}
	byCode := map[string]accessRow{}
	for _, c := range communes {
		byCode[c.Code] = c
	}

	t.Run("one row per commune, municipal arrondissements instead of the commune grouping them", func(t *testing.T) {
		var codes []string
		for _, c := range communes {
			codes = append(codes, c.Code)
		}
		// Lyon (69123) and Paris (75056) are covered by their arrondissements.
		if want := []string{"07076", "35288", "57124", "69381", "75115"}; !slices.Equal(codes, want) {
			t.Fatalf("communes = %v, want %v", codes, want)
		}
	})

	t.Run("known cases: the nearest station, airport and port of a commune", func(t *testing.T) {
		within := func(got *float64, want float64) bool {
			return got != nil && math.Abs(*got-want) <= 0.006*want
		}
		lyon := byCode["69381"]
		// Lyon 1er (centre 4.83, 45.77): Vaise at 2.3 km, ahead of Perrache (2.4 km) and Part-Dieu (2.5 km).
		if *lyon.Gare.Name != "Lyon Vaise" || !within(lyon.Gare.Distance, haversineM(4.83, 45.77, 4.8045, 45.7807)) ||
			*lyon.Port.Name != "port Édouard-Herriot" || *lyon.Aeroport.Name != "Lyon Saint-Exupéry Airport" {
			t.Fatalf("Lyon 1er = %s", mustJSON(t, lyon))
		}
		malo := byCode["35288"]
		// The Saint-Malo station of a rejected source is not published: the nearest is in Lyon.
		if *malo.Aeroport.Name != "Rennes-Saint-Jacques Airport" || !within(malo.Aeroport.Distance, haversineM(-1.989, 48.64, -1.73479, 48.0695)) ||
			!strings.HasPrefix(*malo.Gare.Name, "Lyon") {
			t.Fatalf("Saint-Malo = %s", mustJSON(t, malo))
		}
		if cruas := byCode["07076"]; *cruas.Port.Name != "port Édouard-Herriot" {
			t.Fatalf("Cruas = %s (an LNG terminal is not a port)", mustJSON(t, cruas))
		}
	})

	t.Run("every distance is that of the nearest published object, measured on the ellipsoid", func(t *testing.T) {
		type candidate struct {
			id       string
			lon, lat float64
		}
		published := map[string][]candidate{}
		rows, _ := db.Pool.Query(t.Context(), `
			SELECT layer, id, ST_X(geom), ST_Y(geom) FROM published_infrastructures
			WHERE layer IN ('rail-gares', 'aeroports', 'ports') AND subcategory IS DISTINCT FROM 'terminal-methanier'`)
		var layer string
		var c candidate
		if _, err := pgx.ForEachRow(rows, []any{&layer, &c.id, &c.lon, &c.lat}, func() error {
			published[layer] = append(published[layer], c)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, com := range communes {
			var lon, lat float64
			if err := db.Pool.QueryRow(t.Context(), `SELECT ST_X(centre), ST_Y(centre) FROM communes WHERE code = $1`, com.Code).Scan(&lon, &lat); err != nil {
				t.Fatal(err)
			}
			for layer, got := range map[string]nearest{"rail-gares": com.Gare, "aeroports": com.Aeroport, "ports": com.Port} {
				best, bestID := math.Inf(1), ""
				for _, p := range published[layer] {
					if d := haversineM(lon, lat, p.lon, p.lat); d < best {
						best, bestID = d, p.id
					}
				}
				// Sphere and ellipsoid differ by 0.5 % at most.
				if got.ID == nil || *got.ID != bestID || math.Abs(*got.Distance-best) > 0.006*best {
					t.Fatalf("%s, %s: got %s, want %s at %.0f m", com.Code, layer, mustJSON(t, got), bestID, best)
				}
			}
		}
	})

	t.Run("a layer without published data gives no distance", func(t *testing.T) {
		if _, err := db.Pool.Exec(t.Context(), `UPDATE datasets SET validation_status = 'rejected' WHERE id = 'ourairports-aeroports'`); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := analytics.QueryRow(t.Context(), `
			SELECT count(*) FROM communes_accessibilite WHERE aeroport_id IS NULL AND aeroport_distance_m IS NULL AND gare_id IS NOT NULL`).Scan(&n); err != nil || n != len(communes) {
			t.Fatalf("communes without airport = %d (%v), want %d", n, err, len(communes))
		}
	})

	t.Run("each nearest-neighbour search walks its layer's spatial index", func(t *testing.T) {
		var plan []string
		err := pgx.BeginFunc(t.Context(), db.Pool, func(tx pgx.Tx) error {
			// The fixture is too small for the planner to prefer the index:
			// forbid sequential scans to see whether the query can use it.
			if _, err := tx.Exec(t.Context(), `SET LOCAL enable_seqscan = off`); err != nil {
				return err
			}
			rows, _ := tx.Query(t.Context(), `EXPLAIN SELECT * FROM communes_accessibilite`)
			var err error
			plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(plan, "\n")
		for _, index := range []string{"infrastructures_gares_geog_idx", "infrastructures_aeroports_geog_idx", "infrastructures_ports_geog_idx"} {
			if !strings.Contains(text, "Index Scan using "+index) {
				t.Fatalf("plan without %s:\n%s", index, text)
			}
		}
		if strings.Count(text, "Order By: ((geom)::geography <-> (c.centre)::geography)") != 3 {
			t.Fatalf("plan without ordered index scans:\n%s", text)
		}
	})
}

func TestDepartementsNeighbours(t *testing.T) {
	db := testkit.StartPostGIS(t)
	// A 3 × 3 grid of square départements (11 to 33, column then row), and an
	// island apart.
	if _, err := db.Pool.Exec(t.Context(), `
		INSERT INTO regions (code, nom, geom) VALUES ('r', 'R', ST_Multi(ST_MakeEnvelope(0, 0, 10, 10, 4326)));
		INSERT INTO departements (code, nom, region, geom)
		SELECT x || '' || y, 'D' || x || y, 'r', ST_Multi(ST_MakeEnvelope(x - 1, y - 1, x, y, 4326))
		FROM generate_series(1, 3) x, generate_series(1, 3) y;
		INSERT INTO departements (code, nom, region, geom)
		VALUES ('99', 'Île', 'r', ST_Multi(ST_MakeEnvelope(8, 8, 9, 9, 4326)))`); err != nil {
		t.Fatal(err)
	}
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatal(err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := analytics.Query(t.Context(), `SELECT code, voisin FROM departements_voisins ORDER BY code, voisin`)
	neighbours := map[string][]string{}
	var code, voisin string
	if _, err := pgx.ForEachRow(rows, []any{&code, &voisin}, func() error {
		neighbours[code] = append(neighbours[code], voisin)
		return nil
	}); err != nil {
		t.Fatalf("the analytics role reads departements_voisins: %v", err)
	}
	// Queen contiguity: a shared corner is enough.
	for code, want := range map[string][]string{
		"22": {"11", "12", "13", "21", "23", "31", "32", "33"},
		"11": {"12", "21", "22"},
		"12": {"11", "13", "21", "22", "23"},
	} {
		if !slices.Equal(neighbours[code], want) {
			t.Fatalf("neighbours of %s = %v, want %v", code, neighbours[code], want)
		}
	}
	if _, ok := neighbours["99"]; ok || len(neighbours) != 9 {
		t.Fatalf("neighbours = %v (the island has none)", neighbours)
	}
	// Symmetric: each pair in both directions.
	n := 0
	for _, vs := range neighbours {
		n += len(vs)
	}
	if n != 2*20 {
		t.Fatalf("%d directed pairs, want 40 (20 pairs)", n)
	}
}

// TestSpatialAnalysisLayers serves runs of the three spatial analyses, as the
// module writes them, through the layers of configs/layers.yaml.
func TestSpatialAnalysisLayers(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "../../configs/layers.yaml")
	if err := database.SetAnalyticsPassword(t.Context(), db.Pool, "mot-de-passe-de-test"); err != nil {
		t.Fatal(err)
	}
	analytics, err := connectAnalytics(t, db, "mot-de-passe-de-test")
	if err != nil {
		t.Fatal(err)
	}
	writeRun(t, analytics, "accessibilite", "1", func(tx pgx.Tx, runID int64) error {
		_, err := tx.Exec(t.Context(), `
			INSERT INTO analytics.analytics_accessibilite VALUES
				($1, '69381', 'Lyon 1er Arrondissement (69)', 2.31, 'Lyon Vaise', 21.4, 'Lyon Saint-Exupéry', 5.7, 'port Édouard-Herriot', 82.9, 3),
				($1, '35288', 'Saint-Malo (35)', 3.2, 'Saint-Malo', 66.0, 'Rennes', NULL, NULL, 52.6, 2)`, runID)
		return err
	})
	writeRun(t, analytics, "regroupements", "1", func(tx pgx.Tx, runID int64) error {
		_, err := tx.Exec(t.Context(), `
			INSERT INTO analytics.analytics_regroupements VALUES
				($1, 'eolien-1', 'eolien', 'Regroupement éolien 1 · Ille-et-Vilaine', '53', '35', 4, 48.5, 3.2, 'SRID=4326;POINT(-1.99 48.64)')`, runID)
		return err
	})
	writeRun(t, analytics, "autocorrelation", "1", func(tx pgx.Tx, runID int64) error {
		_, err := tx.Exec(t.Context(), `
			INSERT INTO analytics.analytics_autocorrelation VALUES
				($1, '69', 6, 12.0, 1.4, 0.004, 'chaud', 0.41, 0.001, 30.0, -0.2, 0.31, 'non-significatif', 0.12, 0.08),
				($1, '07', 5, 0.5, 0.9, 0.012, 'froid', 0.41, 0.001, 55.0, 0.3, 0.02, 'haut-bas', 0.12, 0.08)`, runID)
		return err
	})

	t.Run("the accessibility of the communes is a choropleth of tiles, coloured by score", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"accessibilite-communes"}, "attr.score.min": {"60"}})
		if got := ids(fc); !slices.Equal(got, []string{"accessibilite-communes:69381"}) {
			t.Fatalf("ids = %v", got)
		}
		if p := fc.Features[0].Properties; p["name"] != "Lyon 1er Arrondissement" || p["gare"] != "Lyon Vaise" ||
			p["score"] != 82.9 || p["departement"] != "69" || fc.Features[0].Geometry.Type != "MultiPolygon" {
			t.Fatalf("Lyon 1er = %s", mustJSON(t, fc.Features[0]))
		}
		x, y := tileAt(4.83, 45.77, 10)
		tile := getTile(t, srv.URL, "accessibilite-communes", 10, x, y, "", "")
		if tile.status != http.StatusOK || len(tile.features) != 1 || tile.features[0]["score"] != 82.9 ||
			tile.features[0]["distance_gare_km"] != 2.31 {
			t.Fatalf("tile = %d %v", tile.status, tile.features)
		}
	})

	t.Run("the clusters are points of their own", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"regroupements-production"}, "attr.filiere": {"eolien"}})
		if len(fc.Features) != 1 || fc.Features[0].ID != "regroupements-production:eolien-1" ||
			fc.Features[0].Geometry.Type != "Point" || fc.Features[0].Properties["puissance_mw"] != 48.5 {
			t.Fatalf("clusters = %s", mustJSON(t, fc))
		}
	})

	t.Run("hot and cold zones, one layer per energy", func(t *testing.T) {
		for layer, want := range map[string][]string{
			"zones-eolien":  {"zones-eolien:69"},
			"zones-solaire": {"zones-solaire:07"},
		} {
			attr := "attr." + strings.TrimPrefix(layer, "zones-") + "_zone"
			fc, res := listInfrastructures(t, srv, url.Values{"layer": {layer}, attr: {"chaud,haut-bas"}})
			if res.StatusCode != http.StatusOK || !slices.Equal(ids(fc), want) {
				t.Fatalf("%s: %d %v", layer, res.StatusCode, ids(fc))
			}
		}
	})
}
