package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// analysisName is the identifier of an analysis: its results are in
// analytics.analytics_<name> (63 bytes at most, PostgreSQL's limit).
var analysisName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,52}$`)

type analysisRun struct {
	id           int64
	Version      string          `json:"version"`
	ComputedAt   time.Time       `json:"computedAt"`
	DurationMs   int             `json:"durationMs"`
	Parameters   json.RawMessage `json:"parameters"`
	DataVersions json.RawMessage `json:"dataVersions"`
	InputRows    int             `json:"inputRows"`
	OutputRows   int             `json:"outputRows"`
}

type analysisResult struct {
	Analysis string                       `json:"analysis"`
	Run      analysisRun                  `json:"run"`
	Rows     []map[string]json.RawMessage `json:"rows"`
}

// analytics serves the latest run of an analysis computed by the analytics
// module, with its rows. Any table analytics.analytics_<name> is served
// generically: columns become camelCase keys, rows come in column order.
func (d Deps) analytics(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("analysis")
	notFound := func() {
		writeError(w, http.StatusNotFound, "not_found", "analyse inconnue ou pas encore calculée : "+name)
	}
	if !analysisName.MatchString(name) {
		notFound()
		return
	}
	ctx := r.Context()
	res := analysisResult{Analysis: name}
	err := d.DB.QueryRow(ctx, `
		SELECT id, version, computed_at, duration_ms, parameters, data_versions, input_rows, output_rows
		FROM analytics.analytics_runs
		WHERE analysis = $1
		ORDER BY computed_at DESC, id DESC
		LIMIT 1`, name).Scan(&res.Run.id, &res.Run.Version, &res.Run.ComputedAt, &res.Run.DurationMs,
		&res.Run.Parameters, &res.Run.DataVersions, &res.Run.InputRows, &res.Run.OutputRows)
	if errors.Is(err, pgx.ErrNoRows) {
		notFound()
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "analytics run", "analysis", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture de l'analyse")
		return
	}

	// The name is validated above and quoted as an identifier. ORDER BY the
	// row itself sorts column by column: the table's column order decides.
	table := pgx.Identifier{"analytics", "analytics_" + name}.Sanitize()
	// CollectRows reports the query's error as well (pgx's documented idiom).
	rows, _ := d.DB.Query(ctx, `SELECT to_jsonb(t) - 'run_id' FROM `+table+` t WHERE run_id = $1 ORDER BY t`, res.Run.id)
	res.Rows, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]json.RawMessage, error) {
		var raw []byte
		if err := row.Scan(&raw); err != nil {
			return nil, err
		}
		return camelKeys(raw)
	})
	if err != nil {
		slog.ErrorContext(ctx, "analytics rows", "analysis", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture de l'analyse")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// camelKeys decodes a JSON object and renames its snake_case keys to the
// API's camelCase; values are kept verbatim (no float rounding).
func camelKeys(raw []byte) (map[string]json.RawMessage, error) {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(in))
	for k, v := range in {
		parts := strings.Split(k, "_")
		for i := 1; i < len(parts); i++ {
			if parts[i] != "" {
				parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
			}
		}
		out[strings.Join(parts, "")] = v
	}
	return out, nil
}
