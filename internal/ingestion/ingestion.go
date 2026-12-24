// Package ingestion is the common import pipeline. A source only implements
// Adapter (metadata, Fetch, Parse); everything else — licence gate, geometry
// reprojection and repair, attribute whitelist, staging, atomic publication
// and ImportJob bookkeeping — happens here.
package ingestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
)

type ValidationStatus string

const (
	Pending  ValidationStatus = "pending"
	Approved ValidationStatus = "approved"
	Rejected ValidationStatus = "rejected"
)

// Dataset is a source's metadata. ValidationStatus records the outcome of the
// licence evaluation documented in docs/DATA_SOURCES.md.
type Dataset struct {
	ID               string
	Name             string
	Publisher        string
	License          string
	LicenseURL       string
	SourceURL        string
	ValidationStatus ValidationStatus
	// Attributes is the whitelist of public attributes kept from the source.
	Attributes []string
}

// Record is one Infrastructure as parsed from a source. Its location is
// either Geometry (GeoJSON in SRID, 4326 when zero) or, when Geometry is nil,
// the centroid of the commune identified by CommuneCode.
type Record struct {
	SourceID    string
	Name        string
	Layer       string
	Subcategory string
	Geometry    json.RawMessage
	SRID        int
	CommuneCode string
	Attributes  map[string]any
}

// Point is one value of a statistical series (production, consumption…),
// published like Infrastructures but without a location.
type Point struct {
	// Series is the catalog series id.
	Series string
	// Territory is a région or département code; "" for the whole of France.
	Territory string
	// Period is ISO 8601, e.g. "2023".
	Period string
	// Key names the component (a filière…); "" for a single value.
	Key   string
	Value float64
}

// Sink receives parsed records.
type Sink interface {
	// Emit stages a record for import.
	Emit(Record) error
	// EmitPoint stages a value of a statistical series.
	EmitPoint(Point) error
	// Skip counts a source row deliberately left out (out of scope, aggregated…).
	Skip(reason string)
}

// Adapter is the only thing a new source has to implement.
type Adapter interface {
	Dataset() Dataset
	// Fetch downloads the raw source to w.
	Fetch(ctx context.Context, w io.Writer) error
	// Parse reads what Fetch wrote and emits normalized records.
	Parse(r io.Reader, sink Sink) error
}

// Result summarizes an ImportJob.
type Result struct {
	JobID    int64
	Imported int
	Rejected int
	Repaired int
	Skipped  int
	// Merged is the number of records absorbed by dedup in the layers the
	// source feeds, after this import.
	Merged int
}

// PublicError is an import failure whose message can be shown to users (in
// /datasets). Other errors are logged in full and shown as a generic message.
type PublicError struct {
	Message string
	Err     error
}

func (e *PublicError) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return e.Message + " : " + e.Err.Error()
}

func (e *PublicError) Unwrap() error { return e.Err }

func public(message string, err error) error { return &PublicError{Message: message, Err: err} }

// publicMessage is what users may see of an import failure.
func publicMessage(err error, jobID int64) string {
	var pe *PublicError
	if errors.As(err, &pe) {
		return pe.Message
	}
	return fmt.Sprintf("erreur technique lors de l'import (détails dans les journaux du worker, job %d)", jobID)
}

// ErrAlreadyRunning is returned when another import of the same source holds its lock.
var ErrAlreadyRunning = errors.New("un import de cette source est déjà en cours")

// DefaultMaxDrop is the largest share of objects a new version may lose
// compared with the published one before publication is refused.
const DefaultMaxDrop = 0.5

type options struct {
	maxDrop   float64
	minCount  int
	force     bool
	startedAt time.Time
	catalog   *catalog.Catalog
}

// Option tunes a Run.
type Option func(*options)

// Force publishes even if the post-load validations fail (an expected drop).
func Force() Option { return func(o *options) { o.force = true } }

// MaxDrop sets the largest acceptable drop in object count (0.5 = 50 %).
func MaxDrop(share float64) Option { return func(o *options) { o.maxDrop = share } }

// MinCount refuses to publish a version with fewer objects.
func MinCount(n int) Option { return func(o *options) { o.minCount = n } }

// StartedAt records the job as started at t (the scheduler's clock).
func StartedAt(t time.Time) Option { return func(o *options) { o.startedAt = t } }

// Run executes the whole pipeline for one source. On any error the job is
// marked failed and the previously published version stays in place. Imports
// of one source never overlap: a concurrent Run returns ErrAlreadyRunning.
func Run(ctx context.Context, pool *pgxpool.Pool, a Adapter, opts ...Option) (Result, error) {
	o := options{maxDrop: DefaultMaxDrop, minCount: 1, startedAt: time.Now()}
	for _, opt := range opts {
		opt(&o)
	}
	meta := a.Dataset()
	log := slog.With("dataset", meta.ID)

	unlock, err := lockSource(ctx, pool, meta.ID)
	if err != nil {
		return Result{}, err
	}
	defer unlock()

	if err := upsertDataset(ctx, pool, meta); err != nil {
		return Result{}, err
	}
	// Holding the lock, any job still "running" for this source was left by a crash.
	if _, err := pool.Exec(ctx, `
		UPDATE import_jobs SET status = 'failed', finished_at = now(),
			errors = '["import interrompu (arrêt du worker)"]'
		WHERE dataset_id = $1 AND status = 'running'`, meta.ID); err != nil {
		return Result{}, fmt.Errorf("close abandoned jobs: %w", err)
	}
	var res Result
	if err := pool.QueryRow(ctx,
		`INSERT INTO import_jobs (dataset_id, status, started_at) VALUES ($1, 'running', $2) RETURNING id`, meta.ID, o.startedAt,
	).Scan(&res.JobID); err != nil {
		return Result{}, fmt.Errorf("create import job: %w", err)
	}
	log = log.With("import_job", res.JobID)
	log.Info("import started")
	start := time.Now()

	runErr := run(ctx, pool, a, meta, o, &res)
	if runErr == nil && o.catalog != nil {
		merged, err := mergeLayers(ctx, pool, o.catalog, meta.ID)
		if err != nil {
			// The new version is published; only the merges are stale.
			log.Error("dedup failed", "error", err)
		}
		res.Merged = merged
	}
	// Both ends of the job on the same clock (the caller's, for the scheduler).
	finished := o.startedAt.Add(time.Since(start))
	if err := finishJob(ctx, pool, res, finished, runErr); err != nil {
		return res, errors.Join(runErr, err)
	}
	if runErr != nil {
		log.Error("import failed", "error", runErr, "duration", time.Since(start))
		return res, runErr
	}
	log.Info("import succeeded", "imported", res.Imported, "rejected", res.Rejected,
		"repaired", res.Repaired, "skipped", res.Skipped, "merged", res.Merged, "duration", time.Since(start))
	return res, nil
}

// lockSource takes the source's advisory lock on a dedicated connection, for
// the whole import. The lock goes with the session if the worker dies.
// The lock uses its own connection, outside the pool, so it never competes
// with the import's own queries for pool slots.
func lockSource(ctx context.Context, pool *pgxpool.Pool, dataset string) (unlock func(), err error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, fmt.Errorf("lock import: %w", err)
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('atlas-import:' || $1))`, dataset).Scan(&locked); err != nil {
		_ = conn.Close(context.Background())
		return nil, fmt.Errorf("lock import: %w", err)
	}
	if !locked {
		_ = conn.Close(context.Background())
		return nil, fmt.Errorf("%s : %w", dataset, ErrAlreadyRunning)
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Closing the session releases the lock too, even if this fails.
		_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('atlas-import:' || $1))`, dataset)
		_ = conn.Close(ctx)
	}, nil
}

// importRunning reports whether an import of the dataset holds its lock now.
func importRunning(ctx context.Context, pool *pgxpool.Pool, dataset string) (bool, error) {
	unlock, err := lockSource(ctx, pool, dataset)
	if errors.Is(err, ErrAlreadyRunning) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	unlock()
	return false, nil
}

func run(ctx context.Context, pool *pgxpool.Pool, a Adapter, meta Dataset, o options, res *Result) error {
	if meta.ValidationStatus != Approved {
		return public(fmt.Sprintf("licence non validée (statut %q) : publication refusée", meta.ValidationStatus), nil)
	}

	raw, err := os.CreateTemp("", "atlas-import-"+meta.ID+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(raw.Name())
	defer raw.Close()

	if err := a.Fetch(ctx, raw); err != nil {
		return public("téléchargement de la source impossible", err)
	}
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return err
	}

	staged := newStage(meta.Attributes)
	if err := a.Parse(raw, staged); err != nil {
		return public("fichier source illisible ou incomplet", err)
	}
	res.Skipped = staged.skipped
	res.Rejected = staged.rejected
	return publish(ctx, pool, meta, staged, o, res)
}

// upsertDataset records the adapter's metadata, licence status included, even
// when the run is then refused: withdrawing a licence approval in the code
// must also withdraw the already published data from the API.
func upsertDataset(ctx context.Context, pool *pgxpool.Pool, d Dataset) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO datasets (id, name, publisher, license, license_url, source_url, validation_status)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, publisher = EXCLUDED.publisher, license = EXCLUDED.license,
			license_url = EXCLUDED.license_url, source_url = EXCLUDED.source_url,
			validation_status = EXCLUDED.validation_status, updated_at = now()`,
		d.ID, d.Name, d.Publisher, d.License, d.LicenseURL, d.SourceURL, string(d.ValidationStatus))
	if err != nil {
		return fmt.Errorf("upsert dataset %s: %w", d.ID, err)
	}
	return nil
}

func finishJob(ctx context.Context, pool *pgxpool.Pool, res Result, finished time.Time, runErr error) error {
	status, errs := "succeeded", []string{}
	if runErr != nil {
		status, errs = "failed", []string{publicMessage(runErr, res.JobID)}
	}
	// The run context may be the reason for the failure: always record the outcome.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := pool.Exec(ctx, `
		UPDATE import_jobs SET status = $2, finished_at = $8, imported = $3, rejected = $4,
			repaired = $5, skipped = $6, errors = $7, merged = $9
		WHERE id = $1`,
		res.JobID, status, res.Imported, res.Rejected, res.Repaired, res.Skipped, errs, finished, res.Merged)
	if err != nil {
		return fmt.Errorf("finish import job: %w", err)
	}
	return nil
}

// stage validates records in memory before they reach the database.
type stage struct {
	whitelist  map[string]bool
	seen       map[string]bool
	rows       [][]any
	seenPoints map[Point]bool
	points     [][]any
	skipped    int
	rejected   int
}

func newStage(attributes []string) *stage {
	wl := make(map[string]bool, len(attributes))
	for _, a := range attributes {
		wl[a] = true
	}
	return &stage{whitelist: wl, seen: map[string]bool{}, seenPoints: map[Point]bool{}}
}

func (s *stage) EmitPoint(p Point) error {
	key := p
	key.Value = 0
	if p.Series == "" || p.Period == "" || math.IsNaN(p.Value) || math.IsInf(p.Value, 0) || s.seenPoints[key] {
		s.rejected++
		return nil
	}
	s.seenPoints[key] = true
	s.points = append(s.points, []any{p.Series, p.Territory, p.Period, p.Key, p.Value})
	return nil
}

func (s *stage) Skip(string) { s.skipped++ }

func (s *stage) Emit(r Record) error {
	if r.SourceID == "" || r.Name == "" || r.Layer == "" || s.seen[r.SourceID] ||
		(r.Geometry == nil && r.CommuneCode == "") {
		s.rejected++
		return nil
	}
	s.seen[r.SourceID] = true

	attrs := make(map[string]json.RawMessage, len(s.whitelist))
	for k, v := range r.Attributes {
		if !s.whitelist[k] {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("record %s: attribute %s: %w", r.SourceID, k, err)
		}
		// Absent values (nil, typed nil pointers, empty strings) are not stored.
		if string(b) == "null" || string(b) == `""` {
			continue
		}
		attrs[k] = b
	}
	attrJSON, err := json.Marshal(attrs)
	if err != nil {
		return fmt.Errorf("record %s: attributes: %w", r.SourceID, err)
	}
	srid := r.SRID
	if srid == 0 {
		srid = 4326
	}
	var geometry, commune *string
	if r.Geometry != nil {
		g := string(r.Geometry)
		geometry = &g
	} else {
		commune = &r.CommuneCode
	}
	var subcategory *string
	if r.Subcategory != "" {
		subcategory = &r.Subcategory
	}
	s.rows = append(s.rows, []any{r.SourceID, r.Name, r.Layer, subcategory, geometry, srid, commune, string(attrJSON)})
	return nil
}

// publish writes the staged records as a new dataset version and switches the
// published version to it, all in one transaction.
func publish(ctx context.Context, pool *pgxpool.Pool, meta Dataset, s *stage, o options, res *Result) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE staging (
			source_id text, name text, layer text, subcategory text,
			geometry text, srid integer, commune text, attributes jsonb
		) ON COMMIT DROP`); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"staging"},
		[]string{"source_id", "name", "layer", "subcategory", "geometry", "srid", "commune", "attributes"},
		pgx.CopyFromRows(s.rows)); err != nil {
		return fmt.Errorf("staging: %w", err)
	}

	var versionID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO dataset_versions (dataset_id, import_job_id) VALUES ($1, $2) RETURNING id`,
		meta.ID, res.JobID).Scan(&versionID); err != nil {
		return err
	}

	// Resolve every location to a valid 4326 geometry, or leave it NULL to
	// reject it, and attach it to its région and département: from the
	// commune when located by commune, otherwise by spatial join, falling back
	// to the nearest département (coastal and offshore objects). Known limit:
	// the fallback also catches points just across a land border; sources are
	// French, so this only concerns cross-border objects.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE resolved ON COMMIT DROP AS
		WITH parsed AS (
			SELECT s.*, atlas_try_geometry(s.geometry, s.srid) AS raw_geom
			FROM staging s
		), located AS (
			SELECT p.source_id, p.name, p.layer, p.subcategory, p.attributes, c.region, c.departement,
				p.raw_geom IS NOT NULL AND NOT ST_IsValid(p.raw_geom) AS repaired,
				CASE
					WHEN p.geometry IS NOT NULL THEN
						ST_Transform(ST_CollectionExtract(ST_MakeValid(p.raw_geom)), 4326)
					ELSE c.centre
				END AS geom
			FROM parsed p
			LEFT JOIN communes c ON p.geometry IS NULL AND c.code = p.commune
		)
		SELECT l.source_id, l.name, l.layer, l.subcategory, l.attributes, l.repaired, l.geom,
			COALESCE(l.region, d.region) AS region,
			COALESCE(l.departement, d.code) AS departement
		FROM located l
		LEFT JOIN LATERAL (
			SELECT dep.code, dep.region FROM departements dep
			WHERE l.departement IS NULL AND l.geom IS NOT NULL AND NOT ST_IsEmpty(l.geom)
			  AND ST_DWithin(dep.geom, ST_PointOnSurface(l.geom), 0.2)
			ORDER BY ST_Distance(dep.geom, ST_PointOnSurface(l.geom))
			LIMIT 1
		) d ON true`); err != nil {
		return fmt.Errorf("resolve geometries: %w", err)
	}

	// Layers declaring a maximum precision are generalized now, after the
	// territory was taken from the exact position, which is not kept.
	if err := generalize(ctx, tx, o.catalog); err != nil {
		return err
	}

	var valid int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM resolved WHERE geom IS NOT NULL AND NOT ST_IsEmpty(geom)`).Scan(&valid); err != nil {
		return err
	}
	valid += len(s.points)
	if valid == 0 {
		return public("aucun objet ni aucune valeur valide : publication annulée", nil)
	}
	// Checked before writing any row: a doomed version costs no writes.
	if err := validateVolume(ctx, tx, meta.ID, valid, o); err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO infrastructures
			(version_id, id, dataset_id, source_id, name, layer, subcategory, region, departement, attributes, geom)
		SELECT $1, $2 || ':' || r.source_id, $2, r.source_id, r.name, r.layer, r.subcategory,
			r.region, r.departement, r.attributes, r.geom
		FROM resolved r
		WHERE r.geom IS NOT NULL AND NOT ST_IsEmpty(r.geom)`,
		versionID, meta.ID)
	if err != nil {
		return fmt.Errorf("insert infrastructures: %w", err)
	}
	res.Imported = int(tag.RowsAffected())
	res.Rejected += len(s.rows) - res.Imported
	if len(s.points) > 0 {
		points := make([][]any, len(s.points))
		for i, p := range s.points {
			points[i] = append([]any{versionID, meta.ID}, p...)
		}
		n, err := tx.CopyFrom(ctx, pgx.Identifier{"series_points"},
			[]string{"version_id", "dataset_id", "series", "territory", "period", "key", "value"},
			pgx.CopyFromRows(points))
		if err != nil {
			return fmt.Errorf("insert series points: %w", err)
		}
		res.Imported += int(n)
	}
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM resolved WHERE repaired AND geom IS NOT NULL AND NOT ST_IsEmpty(geom)`,
	).Scan(&res.Repaired); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE datasets SET published_version_id = $2, updated_at = now() WHERE id = $1`,
		meta.ID, versionID); err != nil {
		return err
	}
	// Older versions are no longer reachable: drop them (rows cascade).
	if _, err := tx.Exec(ctx,
		`DELETE FROM dataset_versions WHERE dataset_id = $1 AND id <> $2`, meta.ID, versionID); err != nil {
		return err
	}
	// Every published view joins datasets, too small a table for autovacuum to
	// ever analyze: without statistics, the planner drops the spatial indexes.
	if _, err := tx.Exec(ctx, `ANALYZE datasets`); err != nil {
		return fmt.Errorf("analyze datasets: %w", err)
	}
	return tx.Commit(ctx)
}

// generalize snaps the positions of layers declaring a geometry precision
// to a grid of that step.
func generalize(ctx context.Context, tx pgx.Tx, c *catalog.Catalog) error {
	if c == nil {
		return nil
	}
	for _, l := range c.Layers {
		if l.GeometryPrecision <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `
			UPDATE resolved SET geom = ST_SnapToGrid(geom, $2)
			WHERE layer = $1 AND geom IS NOT NULL`, l.ID, l.GeometryPrecision); err != nil {
			return fmt.Errorf("generalize %s: %w", l.ID, err)
		}
	}
	return nil
}

// validateVolume refuses a version below the minimum count, or one that lost
// more than maxDrop of the published version's objects (a truncated or
// broken source), unless the import is forced.
func validateVolume(ctx context.Context, tx pgx.Tx, dataset string, imported int, o options) error {
	if o.force {
		return nil
	}
	if imported < o.minCount {
		return public(fmt.Sprintf("%d objets, sous le minimum de %d : publication refusée (forcer l'import si c'est attendu)", imported, o.minCount), nil)
	}
	var previous int
	err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM infrastructures i WHERE i.version_id = d.published_version_id)
			+ (SELECT count(*) FROM series_points p WHERE p.version_id = d.published_version_id)
		FROM datasets d WHERE d.id = $1`, dataset).Scan(&previous)
	if err != nil {
		return err
	}
	if previous > 0 && float64(imported) < float64(previous)*(1-o.maxDrop) {
		return public(fmt.Sprintf("baisse de volume de %.0f %% (%d → %d objets, seuil %.0f %%) : publication refusée (forcer l'import si c'est attendu)",
			100*(1-float64(imported)/float64(previous)), previous, imported, 100*o.maxDrop), nil)
	}
	return nil
}
