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
	// Name keeps names containing it, ignoring case and accents.
	Name       string
	Attributes []AttributeFilter
	Limit      int
	// After is the decoded cursor: the last id of the previous page.
	After string
}

// conditions returns the SQL conditions (on alias i) selecting q's layer,
// territory and attribute filters, appending their arguments to args.
func conditions(q Query, args *[]any) ([]string, error) {
	arg := func(v any) int {
		*args = append(*args, v)
		return len(*args)
	}
	where := []string{fmt.Sprintf("i.layer = $%d", arg(q.Layer))}
	if q.BBox != nil {
		where = append(where, fmt.Sprintf("i.geom && ST_MakeEnvelope($%d, $%d, $%d, $%d, 4326)",
			arg(q.BBox.MinLon), arg(q.BBox.MinLat), arg(q.BBox.MaxLon), arg(q.BBox.MaxLat)))
	}
	if q.Region != "" {
		where = append(where, fmt.Sprintf("i.region = $%d", arg(q.Region)))
	}
	if q.Departement != "" {
		where = append(where, fmt.Sprintf("i.departement = $%d", arg(q.Departement)))
	}
	if q.Name != "" {
		where = append(where, fmt.Sprintf("atlas_normalize(i.name) LIKE '%%' || atlas_normalize($%d) || '%%'", arg(escapeLike(q.Name))))
	}
	for _, f := range q.Attributes {
		if f.Attribute == "subcategory" && f.Values == nil {
			return nil, fmt.Errorf("subcategory only supports enum filters")
		}
		var text, number string
		key := 0
		if f.Attribute == "subcategory" {
			text = "i.subcategory"
		} else {
			key = arg(f.Attribute)
			text = fmt.Sprintf("(i.attributes ->> $%d::text)", key)
			number = fmt.Sprintf("(CASE WHEN jsonb_typeof(i.attributes -> $%[1]d::text) = 'number' THEN (i.attributes -> $%[1]d::text)::numeric END)", key)
		}
		switch {
		case f.Values != nil:
			where = append(where, fmt.Sprintf("%s = ANY($%d)", text, arg(f.Values)))
		case f.Bool != nil:
			where = append(where, fmt.Sprintf("(i.attributes -> $%d::text) = to_jsonb($%d::boolean)", key, arg(*f.Bool)))
		default:
			if f.Min != nil {
				where = append(where, fmt.Sprintf("%s >= $%d", number, arg(*f.Min)))
			}
			if f.Max != nil {
				where = append(where, fmt.Sprintf("%s <= $%d", number, arg(*f.Max)))
			}
		}
	}
	return where, nil
}

// AttributeFilter restricts an attribute. Exactly one of Values (enum),
// Min/Max (range) or Bool (boolean) is set. The attribute "subcategory" is the
// Infrastructure's subcategory; any other name is a public attribute.
type AttributeFilter struct {
	Attribute string
	Values    []string
	Min, Max  *float64
	Bool      *bool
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
	args := []any{}
	where, err := conditions(q, &args)
	if err != nil {
		return Page{}, err
	}
	from := "FROM published_infrastructures i WHERE " + strings.Join(where, " AND ")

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
		f.Properties = properties(attributes, name, dataset, subcategory, region, departement)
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

// properties merges the public attributes with the reserved keys. Attributes
// go first, so they can never shadow name, dataset, subcategory or territory.
func properties(attributes map[string]any, name, dataset string, subcategory, region, departement *string) map[string]any {
	p := attributes
	if p == nil {
		p = map[string]any{}
	}
	p["name"] = name
	p["dataset"] = dataset
	setIfPresent(p, "subcategory", subcategory)
	setIfPresent(p, "region", region)
	setIfPresent(p, "departement", departement)
	return p
}

func setIfPresent(m map[string]any, key string, v *string) {
	if v != nil {
		m[key] = *v
	}
}
