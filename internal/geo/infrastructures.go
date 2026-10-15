// Package geo queries the published Infrastructures.
package geo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BBox is a lon/lat bounding box in EPSG:4326.
type BBox struct{ MinLon, MinLat, MaxLon, MaxLat float64 }

// Query selects published Infrastructures of one layer.
type Query struct {
	Layer       string
	BBox        *BBox
	Region      string
	Departement string
	Limit       int
	// After is the decoded cursor: the last id of the previous page.
	After string
}

// Feature is a GeoJSON Feature.
type Feature struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	Geometry   json.RawMessage `json:"geometry"`
	Properties map[string]any  `json:"properties"`
}

// Page is a GeoJSON FeatureCollection with keyset pagination.
type Page struct {
	Type       string    `json:"type"`
	Features   []Feature `json:"features"`
	NextCursor *string   `json:"nextCursor"`
	// Total is counted on the first page only (no cursor), to keep paging cheap.
	Total *int `json:"total,omitempty"`
}

// ErrInvalidCursor is returned for a cursor this API did not produce.
var ErrInvalidCursor = errors.New("invalid cursor")

// EncodeCursor and DecodeCursor keep cursors opaque to clients.
func EncodeCursor(lastID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(lastID))
}

func DecodeCursor(c string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) == 0 {
		return "", ErrInvalidCursor
	}
	return string(b), nil
}

// Store reads Infrastructures from PostGIS.
type Store struct{ Pool *pgxpool.Pool }

// List returns one page of the published Infrastructures matching q. Only the
// published version of approved Datasets is ever visible.
func (s Store) List(ctx context.Context, q Query) (Page, error) {
	if q.Limit < 1 {
		return Page{}, fmt.Errorf("list infrastructures: limit must be positive, got %d", q.Limit)
	}
	where := []string{
		"i.layer = $1",
		"d.validation_status = 'approved'",
		"i.version_id = d.published_version_id",
	}
	args := []any{q.Layer}
	if q.BBox != nil {
		args = append(args, q.BBox.MinLon, q.BBox.MinLat, q.BBox.MaxLon, q.BBox.MaxLat)
		where = append(where, fmt.Sprintf("i.geom && ST_MakeEnvelope($%d, $%d, $%d, $%d, 4326)",
			len(args)-3, len(args)-2, len(args)-1, len(args)))
	}
	if q.Region != "" {
		args = append(args, q.Region)
		where = append(where, fmt.Sprintf("i.region = $%d", len(args)))
	}
	if q.Departement != "" {
		args = append(args, q.Departement)
		where = append(where, fmt.Sprintf("i.departement = $%d", len(args)))
	}
	from := "FROM infrastructures i JOIN datasets d ON d.id = i.dataset_id WHERE " + strings.Join(where, " AND ")

	page := Page{Type: "FeatureCollection", Features: []Feature{}}
	if q.After == "" {
		var total int
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) "+from, args...).Scan(&total); err != nil {
			return Page{}, fmt.Errorf("count infrastructures: %w", err)
		}
		page.Total = &total
	}

	pageWhere := ""
	if q.After != "" {
		args = append(args, q.After)
		pageWhere = fmt.Sprintf(" AND i.id > $%d", len(args))
	}
	// Fetch one extra row to know whether there is a next page.
	args = append(args, q.Limit+1)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT i.id, ST_AsGeoJSON(i.geom, 6), i.name, i.subcategory, i.dataset_id,
			i.region, i.departement, i.attributes
		%s%s ORDER BY i.id LIMIT $%d`, from, pageWhere, len(args)), args...)
	if err != nil {
		return Page{}, fmt.Errorf("list infrastructures: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			f                                Feature
			geometry                         string
			name, dataset                    string
			subcategory, region, departement *string
			attributes                       map[string]any
		)
		if err := rows.Scan(&f.ID, &geometry, &name, &subcategory, &dataset, &region, &departement, &attributes); err != nil {
			return Page{}, err
		}
		f.Type = "Feature"
		f.Geometry = json.RawMessage(geometry)
		// Public attributes first, so they can never shadow the reserved keys.
		f.Properties = attributes
		if f.Properties == nil {
			f.Properties = map[string]any{}
		}
		f.Properties["name"] = name
		f.Properties["dataset"] = dataset
		setIfPresent(f.Properties, "subcategory", subcategory)
		setIfPresent(f.Properties, "region", region)
		setIfPresent(f.Properties, "departement", departement)
		page.Features = append(page.Features, f)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if len(page.Features) > q.Limit {
		page.Features = page.Features[:q.Limit]
		next := EncodeCursor(page.Features[q.Limit-1].ID)
		page.NextCursor = &next
	}
	return page, nil
}

func setIfPresent(m map[string]any, key string, v *string) {
	if v != nil {
		m[key] = *v
	}
}
