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
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// Sink receives parsed records.
type Sink interface {
	// Emit stages a record for import.
	Emit(Record) error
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
}

// Run executes the whole pipeline for one source. On any error the job is
// marked failed and the previously published version stays in place.
func Run(ctx context.Context, pool *pgxpool.Pool, a Adapter) (Result, error) {
	meta := a.Dataset()
	log := slog.With("dataset", meta.ID)

	if err := upsertDataset(ctx, pool, meta); err != nil {
		return Result{}, err
	}
	var res Result
	if err := pool.QueryRow(ctx,
		`INSERT INTO import_jobs (dataset_id, status) VALUES ($1, 'running') RETURNING id`, meta.ID,
	).Scan(&res.JobID); err != nil {
		return Result{}, fmt.Errorf("create import job: %w", err)
	}
	log = log.With("import_job", res.JobID)
	log.Info("import started")
	start := time.Now()

	runErr := run(ctx, pool, a, meta, &res)
	if err := finishJob(ctx, pool, res, runErr); err != nil {
		return res, errors.Join(runErr, err)
	}
	if runErr != nil {
		log.Error("import failed", "error", runErr, "duration", time.Since(start))
		return res, runErr
	}
	log.Info("import succeeded", "imported", res.Imported, "rejected", res.Rejected,
		"repaired", res.Repaired, "skipped", res.Skipped, "duration", time.Since(start))
	return res, nil
}

func run(ctx context.Context, pool *pgxpool.Pool, a Adapter, meta Dataset, res *Result) error {
	if meta.ValidationStatus != Approved {
		return fmt.Errorf("licence du dataset %s non validée (statut %q) : publication refusée", meta.ID, meta.ValidationStatus)
	}

	raw, err := os.CreateTemp("", "atlas-import-"+meta.ID+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(raw.Name())
	defer raw.Close()

	if err := a.Fetch(ctx, raw); err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return err
	}

	staged := newStage(meta.Attributes)
	if err := a.Parse(raw, staged); err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	res.Skipped = staged.skipped
	res.Rejected = staged.rejected
	return publish(ctx, pool, meta, staged, res)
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

func finishJob(ctx context.Context, pool *pgxpool.Pool, res Result, runErr error) error {
	status, errs := "succeeded", []string{}
	if runErr != nil {
		status, errs = "failed", []string{runErr.Error()}
	}
	// The run context may be the reason for the failure: always record the outcome.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := pool.Exec(ctx, `
		UPDATE import_jobs SET status = $2, finished_at = now(), imported = $3, rejected = $4,
			repaired = $5, skipped = $6, errors = $7
		WHERE id = $1`,
		res.JobID, status, res.Imported, res.Rejected, res.Repaired, res.Skipped, errs)
	if err != nil {
		return fmt.Errorf("finish import job: %w", err)
	}
	return nil
}

// stage validates records in memory before they reach the database.
type stage struct {
	whitelist map[string]bool
	seen      map[string]bool
	rows      [][]any
	skipped   int
	rejected  int
}

func newStage(attributes []string) *stage {
	wl := make(map[string]bool, len(attributes))
	for _, a := range attributes {
		wl[a] = true
	}
	return &stage{whitelist: wl, seen: map[string]bool{}}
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
func publish(ctx context.Context, pool *pgxpool.Pool, meta Dataset, s *stage, res *Result) error {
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
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM resolved WHERE repaired AND geom IS NOT NULL AND NOT ST_IsEmpty(geom)`,
	).Scan(&res.Repaired); err != nil {
		return err
	}

	if res.Imported == 0 {
		return errors.New("aucune infrastructure valide : publication annulée")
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
	return tx.Commit(ctx)
}
