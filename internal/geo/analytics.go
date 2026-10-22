package geo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AnalyticsRun is the latest run of an analysis.
type AnalyticsRun struct {
	ID         int64
	Version    string
	ComputedAt time.Time
}

// LatestRun returns the latest run of an analysis; nil when it has never run.
func (s Store) LatestRun(ctx context.Context, analysis string) (*AnalyticsRun, error) {
	var r AnalyticsRun
	err := s.Pool.QueryRow(ctx, `
		SELECT id, version, computed_at FROM analytics.analytics_runs
		WHERE analysis = $1
		ORDER BY computed_at DESC, id DESC
		LIMIT 1`, analysis).Scan(&r.ID, &r.Version, &r.ComputedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest run of %s: %w", analysis, err)
	}
	return &r, nil
}

// Group is one group of an analysis's run: its value and its label (the
// value when the label is missing).
type Group struct {
	Value string `db:"value"`
	Label string `db:"label"`
}

// Groups returns the distinct (value, label) pairs of a run, by value (as
// text: "1" < "10" < "2", so analyses number fewer than 10 groups).
// Column names are catalog identifiers, validated by the catalog.
func (s Store) Groups(ctx context.Context, analysis string, runID int64, attribute, label string) ([]Group, error) {
	table := pgx.Identifier{"analytics", "analytics_" + analysis}.Sanitize()
	value, name := pgx.Identifier{attribute}.Sanitize(), pgx.Identifier{label}.Sanitize()
	rows, _ := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT DISTINCT %[1]s::text AS value, coalesce(%[2]s::text, %[1]s::text) AS label FROM %[3]s
		WHERE run_id = $1 AND %[1]s IS NOT NULL
		ORDER BY 1`, value, name, table), runID)
	groups, err := pgx.CollectRows(rows, pgx.RowToStructByName[Group])
	if err != nil {
		return nil, fmt.Errorf("groups of %s: %w", analysis, err)
	}
	return groups, nil
}

// CheckAnalysisColumns verifies that the results table of an analysis has
// these columns, so a catalog layer cannot point at a table or column that
// does not exist.
func (s Store) CheckAnalysisColumns(ctx context.Context, analysis string, columns []string) error {
	rows, _ := s.Pool.Query(ctx, `
		SELECT column_name::text FROM information_schema.columns
		WHERE table_schema = 'analytics' AND table_name = $1`, "analytics_"+analysis)
	existing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("columns of analytics_%s: %w", analysis, err)
	}
	if len(existing) == 0 {
		return fmt.Errorf("table analytics.analytics_%s does not exist", analysis)
	}
	var missing []string
	for _, c := range columns {
		if !slices.Contains(existing, c) {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("table analytics.analytics_%s has no column %s", analysis, strings.Join(missing, ", "))
	}
	return nil
}
