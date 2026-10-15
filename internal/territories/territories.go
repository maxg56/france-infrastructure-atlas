// Package territories loads the Territoire reference data: régions,
// départements and communes (with municipal arrondissements) of metropolitan
// France, with their boundaries.
package territories

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Edition is the Admin Express vintage loaded by default.
const Edition = "2026"

// BaseURL publishes Etalab's « contours administratifs » (Licence Ouverte v2.0,
// derived from IGN Admin Express), simplified to 100 m.
const BaseURL = "https://etalab-datasets.geo.data.gouv.fr/contours-administratifs/" + Edition + "/geojson/"

// FileURL returns the URL of one gzipped GeoJSON file ("regions", "departements", "communes").
func FileURL(name string) string { return BaseURL + name + "-100m.geojson.gz" }

// Metropolitan régions; the MVP excludes overseas territories.
var metropolitan = map[string]bool{
	"11": true, "24": true, "27": true, "28": true, "32": true, "44": true, "52": true,
	"53": true, "75": true, "76": true, "84": true, "93": true, "94": true,
}

// IsMetropolitanRegion reports whether an INSEE région code is in the MVP's
// scope (metropolitan France, Corsica included).
func IsMetropolitanRegion(code string) bool { return metropolitan[code] }

var httpClient = &http.Client{Timeout: 10 * time.Minute}

// Files are the three gzipped GeoJSON FeatureCollections, as published.
type Files struct {
	Regions, Departements, Communes io.Reader
}

type feature struct {
	Properties struct {
		Code        string `json:"code"`
		Nom         string `json:"nom"`
		Region      string `json:"region"`
		Departement string `json:"departement"`
		Commune     string `json:"commune"`
	} `json:"properties"`
	Geometry json.RawMessage `json:"geometry"`
}

// Fetch downloads one published file to w.
func Fetch(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", url, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: HTTP %d", url, res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

// Load replaces the territory reference, atomically. Infrastructures already
// published keep their attachment until their next import.
func Load(ctx context.Context, pool *pgxpool.Pool, f Files) error {
	regions, err := read(f.Regions, func(ft feature) bool { return metropolitan[ft.Properties.Code] })
	if err != nil {
		return fmt.Errorf("régions: %w", err)
	}
	deps, err := read(f.Departements, func(ft feature) bool { return metropolitan[ft.Properties.Region] })
	if err != nil {
		return fmt.Errorf("départements: %w", err)
	}
	communes, err := read(f.Communes, func(ft feature) bool { return metropolitan[ft.Properties.Region] })
	if err != nil {
		return fmt.Errorf("communes: %w", err)
	}
	if len(regions) == 0 || len(deps) == 0 || len(communes) == 0 {
		return fmt.Errorf("référentiel incomplet : %d régions, %d départements, %d communes", len(regions), len(deps), len(communes))
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE territoires_staging (
			kind text, code text, nom text, region text, departement text, parent text, geometry text
		) ON COMMIT DROP`); err != nil {
		return err
	}
	var rows [][]any
	add := func(kind string, fs []feature) {
		for _, ft := range fs {
			p := ft.Properties
			rows = append(rows, []any{kind, p.Code, p.Nom, p.Region, p.Departement, p.Commune, string(ft.Geometry)})
		}
	}
	add("region", regions)
	add("departement", deps)
	add("commune", communes)
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"territoires_staging"},
		[]string{"kind", "code", "nom", "region", "departement", "parent", "geometry"}, pgx.CopyFromRows(rows)); err != nil {
		return err
	}

	for _, stmt := range []string{
		`DELETE FROM communes`,
		`DELETE FROM departements`,
		`DELETE FROM regions`,
		`INSERT INTO regions (code, nom, geom)
		 SELECT code, nom, ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_SetSRID(ST_GeomFromGeoJSON(geometry), 4326)), 3))
		 FROM territoires_staging WHERE kind = 'region'`,
		`INSERT INTO departements (code, nom, region, geom)
		 SELECT code, nom, region, ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_SetSRID(ST_GeomFromGeoJSON(geometry), 4326)), 3))
		 FROM territoires_staging WHERE kind = 'departement'`,
		`INSERT INTO communes (code, nom, departement, region, commune_parent, geom, centre)
		 SELECT code, nom, departement, region, NULLIF(parent, ''), g,
		        CASE WHEN ST_Contains(g, ST_Centroid(g)) THEN ST_Centroid(g) ELSE ST_PointOnSurface(g) END
		 FROM (
		     SELECT DISTINCT ON (code) code, nom, departement, region, parent,
		            ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_SetSRID(ST_GeomFromGeoJSON(geometry), 4326)), 3)) AS g
		     FROM territoires_staging WHERE kind = 'commune' ORDER BY code
		 ) c`,
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("load territories: %w", err)
		}
	}
	return tx.Commit(ctx)
}

func read(r io.Reader, keep func(feature) bool) ([]feature, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	var fc struct {
		Features []feature `json:"features"`
	}
	if err := json.NewDecoder(gz).Decode(&fc); err != nil {
		return nil, err
	}
	out := fc.Features[:0]
	for _, ft := range fc.Features {
		if ft.Properties.Code != "" && len(ft.Geometry) > 0 && string(ft.Geometry) != "null" && keep(ft) {
			out = append(out, ft)
		}
	}
	return out, nil
}
