package ingestion

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
)

// WithCatalog lets Run recompute, after publishing, the merges of the layers
// the source feeds when the catalog declares dedup rules for them.
func WithCatalog(c *catalog.Catalog) Option { return func(o *options) { o.catalog = c } }

// mergeLayers recomputes the merges of every dedup layer the dataset feeds
// and returns how many records are absorbed in them.
func mergeLayers(ctx context.Context, pool *pgxpool.Pool, c *catalog.Catalog, dataset string) (int, error) {
	total := 0
	for _, l := range c.Layers {
		if l.Dedup == nil || !slices.Contains(l.Datasets, dataset) {
			continue
		}
		n, err := mergeLayer(ctx, pool, l)
		if err != nil {
			return total, fmt.Errorf("dedup %s: %w", l.ID, err)
		}
		total += n
	}
	return total, nil
}

// mergeLayer replaces the layer's merges, in one transaction. Candidates are
// pairs (primary, other) closer than the distance and equal on the declared
// attributes. With a numeric rule, a primary absorbs all its candidates when
// their sum matches its value (the units of a plant), otherwise the single
// candidate closest in value if it matches. An absorbed record goes to its
// nearest primary.
func mergeLayer(ctx context.Context, pool *pgxpool.Pool, l catalog.Layer) (int, error) {
	dd := l.Dedup
	same := []string{}
	for _, a := range dd.SameAttributes {
		if a == "subcategory" {
			same = append(same, "o.subcategory IS NOT DISTINCT FROM p.subcategory")
		} else {
			// Attribute names are catalog identifiers (validated).
			same = append(same, fmt.Sprintf("o.attributes -> '%[1]s' IS NOT DISTINCT FROM p.attributes -> '%[1]s'", a))
		}
	}
	sameSQL := "true"
	if len(same) > 0 {
		sameSQL = strings.Join(same, " AND ")
	}

	numeric := func(alias string) string { return "NULL::numeric" }
	if dd.Numeric != nil {
		numeric = func(alias string) string {
			return fmt.Sprintf("(CASE WHEN jsonb_typeof(%[1]s.attributes -> '%[2]s') = 'number' THEN (%[1]s.attributes -> '%[2]s')::numeric END)", alias, dd.Numeric.Attribute)
		}
	}
	tolerance := 0.0
	if dd.Numeric != nil {
		tolerance = dd.Numeric.Tolerance
	}

	sql := fmt.Sprintf(`
		WITH live AS (
			SELECT i.* FROM infrastructures i
			JOIN datasets d ON d.id = i.dataset_id
			WHERE d.validation_status = 'approved' AND i.version_id = d.published_version_id AND i.layer = $1
		),
		cand AS (
			SELECT p.id AS pid, o.id AS oid, %[2]s AS pval, %[3]s AS oval,
				ST_Distance(p.geom::geography, o.geom::geography) AS dist
			FROM live p JOIN live o
			  ON p.dataset_id = $2 AND o.dataset_id <> $2
			 AND ST_DWithin(p.geom::geography, o.geom::geography, $3)
			 AND %[1]s
		),
		-- The sum only counts when every candidate has a value.
		agg AS (SELECT pid, CASE WHEN count(oval) = count(*) THEN sum(oval) END AS total, max(pval) AS pval FROM cand GROUP BY pid),
		matched AS (
			-- No numeric rule: every candidate.
			SELECT c.pid, c.oid, c.dist FROM cand c WHERE NOT $5
			UNION ALL
			-- All candidates together when their sum matches.
			SELECT c.pid, c.oid, c.dist FROM cand c JOIN agg a USING (pid)
			WHERE $5 AND abs(a.total - a.pval) <= $4 * greatest(a.total, a.pval)
			UNION ALL
			-- Otherwise the candidate closest in value, if it matches.
			SELECT * FROM (
				SELECT DISTINCT ON (c.pid) c.pid, c.oid, c.dist FROM cand c JOIN agg a USING (pid)
				WHERE $5 AND NOT coalesce(abs(a.total - a.pval) <= $4 * greatest(a.total, a.pval), false)
				  AND abs(c.oval - c.pval) <= $4 * greatest(c.oval, c.pval)
				ORDER BY c.pid, abs(c.oval - c.pval), c.dist
			) single
		)
		INSERT INTO infrastructure_merges (layer, primary_id, absorbed_id, distance_m)
		SELECT DISTINCT ON (oid) $1, pid, oid, dist FROM matched ORDER BY oid, dist`,
		sameSQL, numeric("p"), numeric("o"))

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Imports of the layer's datasets may run at the same time: one merge of
	// the layer at a time, each seeing the versions published before it.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('atlas-merge:' || $1))`, l.ID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM infrastructure_merges WHERE layer = $1`, l.ID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, sql, l.ID, dd.Prefer, dd.MaxDistanceKm*1000, tolerance, dd.Numeric != nil)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
