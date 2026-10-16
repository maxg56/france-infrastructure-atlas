package geo

import (
	"context"
	"fmt"
	"strings"
)

// Territory is a région or département with its extent.
type Territory struct {
	Code   string     `json:"code"`
	Nom    string     `json:"nom"`
	Region string     `json:"region,omitempty"`
	BBox   [4]float64 `json:"bbox"`
}

// Territories lists régions and départements.
type Territories struct {
	Regions      []Territory `json:"regions"`
	Departements []Territory `json:"departements"`
}

// bboxOf selects the extent of a geometry column, rounded to 6 decimals.
func bboxOf(col string) string {
	return fmt.Sprintf(`round(ST_XMin(%[1]s)::numeric, 6)::float8, round(ST_YMin(%[1]s)::numeric, 6)::float8,
	round(ST_XMax(%[1]s)::numeric, 6)::float8, round(ST_YMax(%[1]s)::numeric, 6)::float8`, col)
}

var bboxSQL = bboxOf("geom")

// Territories returns every région and département, ordered by code.
func (s Store) Territories(ctx context.Context) (Territories, error) {
	out := Territories{Regions: []Territory{}, Departements: []Territory{}}
	for _, q := range []struct {
		sql  string
		into *[]Territory
	}{
		{`SELECT code, nom, '', ` + bboxSQL + ` FROM regions ORDER BY code`, &out.Regions},
		{`SELECT code, nom, region, ` + bboxSQL + ` FROM departements ORDER BY code`, &out.Departements},
	} {
		rows, err := s.Pool.Query(ctx, q.sql)
		if err != nil {
			return Territories{}, fmt.Errorf("list territories: %w", err)
		}
		for rows.Next() {
			var t Territory
			if err := rows.Scan(&t.Code, &t.Nom, &t.Region, &t.BBox[0], &t.BBox[1], &t.BBox[2], &t.BBox[3]); err != nil {
				rows.Close()
				return Territories{}, err
			}
			*q.into = append(*q.into, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Territories{}, err
		}
	}
	return out, nil
}

// SearchResult is one match of a search, with the extent to zoom to.
type SearchResult struct {
	Type    string     `json:"type"`
	Code    string     `json:"code"`
	Label   string     `json:"label"`
	Context string     `json:"context,omitempty"`
	BBox    [4]float64 `json:"bbox"`
}

// Search finds régions, départements and communes whose name starts with q,
// ignoring case, accents, hyphens and apostrophes. Exact matches come first,
// then larger territories, then shorter names.
func (s Store) Search(ctx context.Context, q string, limit int) ([]SearchResult, error) {
	prefix := escapeLike(q) + "%"
	rows, err := s.Pool.Query(ctx, `
		SELECT type, code, label, context, `+bboxSQL+`
		FROM (
			-- atlas_normalize($2) is inlined (not shared through a CTE) so the
			-- planner folds it into a constant and uses the *_nom_idx indexes.
			SELECT 'region' AS type, r.code, r.nom AS label, '' AS context, r.geom, 0 AS rank
			FROM regions r WHERE atlas_normalize(r.nom) LIKE atlas_normalize($2)
			UNION ALL
			SELECT 'departement', d.code, d.nom, r.nom, d.geom, 1
			FROM departements d JOIN regions r ON r.code = d.region
			WHERE atlas_normalize(d.nom) LIKE atlas_normalize($2)
			UNION ALL
			SELECT 'commune', c.code, c.nom, d.nom || ' · ' || r.nom, c.geom, 2
			FROM communes c
			JOIN departements d ON d.code = c.departement
			JOIN regions r ON r.code = c.region
			WHERE atlas_normalize(c.nom) LIKE atlas_normalize($2) AND c.geom IS NOT NULL
		) matches
		ORDER BY atlas_normalize(label) = atlas_normalize($1) DESC, rank, length(label), label
		LIMIT $3`, q, prefix, limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	results := []SearchResult{}
	for rows.Next() {
		var r SearchResult
		if err := rows.Scan(&r.Type, &r.Code, &r.Label, &r.Context, &r.BBox[0], &r.BBox[1], &r.BBox[2], &r.BBox[3]); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// InfrastructureResult is a published Infrastructure whose name matches a
// search. Context holds the name of its région until the caller completes it.
type InfrastructureResult struct {
	ID      string     `json:"id"`
	Layer   string     `json:"layer"`
	Label   string     `json:"label"`
	Context string     `json:"context,omitempty"`
	BBox    [4]float64 `json:"bbox"`
}

// SearchInfrastructures finds published Infrastructures of these layers whose
// name contains q, ignoring case and accents. Names starting with q come
// first, then shorter names.
func (s Store) SearchInfrastructures(ctx context.Context, q string, layers []string, limit int) ([]InfrastructureResult, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT i.id, i.layer, i.name, coalesce(r.nom, ''), `+bboxOf("i.geom")+`
		FROM (
			SELECT i.id, i.layer, i.name, i.region, i.geom,
				atlas_normalize(i.name) LIKE atlas_normalize($1) || '%' AS prefix
			FROM published_infrastructures i
			WHERE i.layer = ANY($2) AND atlas_normalize(i.name) LIKE '%' || atlas_normalize($1) || '%'
		) i
		LEFT JOIN regions r ON r.code = i.region
		ORDER BY i.prefix DESC, length(i.name), i.name, i.id
		LIMIT $3`, escapeLike(q), layers, limit)
	if err != nil {
		return nil, fmt.Errorf("search infrastructures: %w", err)
	}
	defer rows.Close()
	out := []InfrastructureResult{}
	for rows.Next() {
		var r InfrastructureResult
		if err := rows.Scan(&r.ID, &r.Layer, &r.Label, &r.Context, &r.BBox[0], &r.BBox[1], &r.BBox[2], &r.BBox[3]); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
