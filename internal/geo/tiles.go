package geo

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// TileColumn is a public attribute carried by vector tiles, so the map can
// style and filter features. Name is a catalog attribute name (a plain
// identifier, validated by the catalog).
type TileColumn struct {
	Name string
	Kind ColumnKind
}

// ColumnKind is the type a tile column is written with, so map expressions
// compare like with like (a boolean filter needs a real boolean).
type ColumnKind int

const (
	TextColumn ColumnKind = iota
	NumberColumn
	BoolColumn
)

// TileQuery selects one tile of a layer, with the same filters as Query.
type TileQuery struct {
	Query
	Z, X, Y int
	Columns []TileColumn
}

// Tile returns the Mapbox Vector Tile of the published Infrastructures of a
// layer (or of its analysis rows), with one MVT layer named after it. An
// empty tile is nil.
func (s Store) Tile(ctx context.Context, q TileQuery) ([]byte, error) {
	args := []any{}
	rel, err := relation(q.Query, &args)
	if err != nil {
		return nil, err
	}
	where, err := conditions(q.Query, &args)
	if err != nil {
		return nil, err
	}
	args = append(args, q.Z, q.X, q.Y)
	z, x, y := len(args)-2, len(args)-1, len(args)

	cols := []string{"i.id", "i.name", "i.subcategory", "i.region", "i.departement"}
	for _, c := range q.Columns {
		// Names are catalog identifiers (^[a-z][a-z0-9_]*$); quoting also
		// covers SQL reserved words.
		alias := pgx.Identifier{c.Name}.Sanitize()
		switch c.Kind {
		case NumberColumn:
			cols = append(cols, fmt.Sprintf(
				"CASE WHEN jsonb_typeof(i.attributes -> '%[1]s') = 'number' THEN (i.attributes ->> '%[1]s')::float8 END AS %[2]s", c.Name, alias))
		case BoolColumn:
			cols = append(cols, fmt.Sprintf(
				"CASE WHEN jsonb_typeof(i.attributes -> '%[1]s') = 'boolean' THEN (i.attributes ->> '%[1]s')::boolean END AS %[2]s", c.Name, alias))
		default:
			cols = append(cols, fmt.Sprintf("i.attributes ->> '%[1]s' AS %[2]s", c.Name, alias))
		}
	}
	args = append(args, q.Layer)
	sql := fmt.Sprintf(`
		WITH env AS (
			SELECT ST_TileEnvelope($%[1]d, $%[2]d, $%[3]d) AS g,
				-- The 64/4096 clip buffer, so lines crossing tile edges join up.
				ST_TileEnvelope($%[1]d, $%[2]d, $%[3]d, margin => 64.0 / 4096) AS buffered
		),
		features AS (
			SELECT ST_AsMVTGeom(ST_Transform(i.geom, 3857), env.g, 4096, 64, true) AS geom, %[4]s
			FROM %[7]s i, env
			WHERE %[5]s AND i.geom && ST_Transform(env.buffered, 4326)
		)
		SELECT ST_AsMVT(features.*, $%[6]d, 4096, 'geom') FROM features WHERE geom IS NOT NULL`,
		z, x, y, strings.Join(cols, ", "), strings.Join(where, " AND "), len(args), rel)

	var tile []byte
	if err := s.Pool.QueryRow(ctx, sql, args...).Scan(&tile); err != nil {
		return nil, fmt.Errorf("tile %d/%d/%d: %w", q.Z, q.X, q.Y, err)
	}
	if len(tile) == 0 {
		return nil, nil
	}
	return tile, nil
}

// PublishedVersions identifies the published versions of these datasets, so
// cached content derived from them can be revalidated after an import.
// The layer's merges count too: they change after a publication.
func (s Store) PublishedVersions(ctx context.Context, layer string, datasets []string) (string, error) {
	var key string
	err := s.Pool.QueryRow(ctx, `
		SELECT coalesce(string_agg(id || '@' || coalesce(published_version_id::text, '-') || ':' || validation_status, ',' ORDER BY id), '')
			|| '|' || coalesce((SELECT md5(string_agg(absorbed_id || '>' || primary_id, ',' ORDER BY absorbed_id))
				FROM infrastructure_merges WHERE layer = $2), '')
		FROM datasets WHERE id = ANY($1)`, datasets, layer).Scan(&key)
	if err != nil {
		return "", fmt.Errorf("published versions: %w", err)
	}
	return key, nil
}
