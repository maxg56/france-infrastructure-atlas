package ingestion

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxRetryDelay caps how soon a failed source is first retried; repeated
// failures back off further, up to the source's own period.
const MaxRetryDelay = 6 * time.Hour

// Scheduled is a source imported periodically.
type Scheduled struct {
	Adapter Adapter
	// Every is the refresh period, following the source's publication rhythm.
	Every   time.Duration
	Options []Option
}

// ScheduledRun is the outcome of one scheduled import.
type ScheduledRun struct {
	Dataset string
	Result  Result
	Err     error
}

// RunDue imports, one after the other, the sources due at the given time: never
// imported, last import older than their period, failed and past their retry
// delay, or left "running" by a dead worker. Errors are logged and reported,
// not returned: one failing source never stops the others. A source already
// being imported (e.g. by hand) is skipped.
func RunDue(ctx context.Context, pool *pgxpool.Pool, sources []Scheduled, at time.Time) []ScheduledRun {
	tickStart := time.Now()
	var runs []ScheduledRun
	for _, s := range sources {
		id := s.Adapter.Dataset().ID
		due, err := isDue(ctx, pool, id, s.Every, at.Add(time.Since(tickStart)))
		if err != nil {
			slog.ErrorContext(ctx, "schedule: cannot read last import", "dataset", id, "error", err)
			continue
		}
		if !due {
			continue
		}
		// Imports run one after the other: each starts at its own time.
		res, err := Run(ctx, pool, s.Adapter, append(s.Options, StartedAt(at.Add(time.Since(tickStart))))...)
		if errors.Is(err, ErrAlreadyRunning) {
			slog.InfoContext(ctx, "schedule: import already in progress, skipped", "dataset", id)
			continue
		}
		if err != nil {
			slog.ErrorContext(ctx, "schedule: import failed", "dataset", id, "import_job", res.JobID, "error", err)
		}
		runs = append(runs, ScheduledRun{Dataset: id, Result: res, Err: err})
		if ctx.Err() != nil {
			break
		}
	}
	return runs
}

func isDue(ctx context.Context, pool *pgxpool.Pool, dataset string, every time.Duration, at time.Time) (bool, error) {
	// The last jobs, newest first, to know the status and how many failures in a row.
	rows, err := pool.Query(ctx, `
		SELECT status, started_at FROM import_jobs WHERE dataset_id = $1
		ORDER BY started_at DESC, id DESC LIMIT 8`, dataset)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var (
		last     time.Time
		status   string
		failures int
		n        int
	)
	for rows.Next() {
		var s string
		var started time.Time
		if err := rows.Scan(&s, &started); err != nil {
			return false, err
		}
		if n == 0 {
			status, last = s, started
		}
		if s == "failed" && failures == n {
			failures++
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	switch {
	case n == 0:
		return true, nil
	case status == "running":
		// Alive only if an import holds the source's lock; otherwise the
		// worker died and Run will close the job.
		running, err := importRunning(ctx, pool, dataset)
		return !running, err
	case status == "failed":
		return at.Sub(last) >= retryDelay(every, failures), nil
	default:
		return at.Sub(last) >= every, nil
	}
}

// retryDelay doubles from min(every, MaxRetryDelay) with each failure in a
// row, up to every: a failure needing a person (licence, expected drop to
// force) does not hit the source every few hours forever.
func retryDelay(every time.Duration, failures int) time.Duration {
	d := min(every, MaxRetryDelay)
	for i := 1; i < failures && d < every; i++ {
		d *= 2
	}
	return min(d, every)
}
