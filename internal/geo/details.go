package geo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotFound is returned when no published Infrastructure has the id.
var ErrNotFound = errors.New("not found")

// DatasetInfo describes a published Dataset.
type DatasetInfo struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Publisher  string    `json:"publisher"`
	License    string    `json:"license"`
	LicenseURL string    `json:"licenseUrl"`
	SourceURL  string    `json:"sourceUrl"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Count      int       `json:"count,omitempty"`
}

// DatasetStatus is a Dataset whose licence is approved, with its published
// version (if any) and its last import, successful or not.
type DatasetStatus struct {
	DatasetInfo
	UpdatedAt  *time.Time  `json:"updatedAt"`
	Published  bool        `json:"published"`
	LastImport *ImportInfo `json:"lastImport"`
}

// ImportInfo summarizes an ImportJob.
type ImportInfo struct {
	ID         int64      `json:"id"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	DurationMs *int64     `json:"durationMs"`
	Imported   int        `json:"imported"`
	Rejected   int        `json:"rejected"`
	Repaired   int        `json:"repaired"`
	Skipped    int        `json:"skipped"`
	Errors     []string   `json:"errors"`
}

// Rank situates an Infrastructure among those of its layer in its région.
type Rank struct {
	Attribute string `json:"attribute"`
	Rank      int    `json:"rank"`
	Of        int    `json:"of"`
	Scope     string `json:"scope"`
}

// Detail is the full sheet of one Infrastructure.
type Detail struct {
	Feature
	Layer   string      `json:"layer"`
	Dataset DatasetInfo `json:"dataset"`
	Context *Rank       `json:"context,omitempty"`
	// Merged lists the records of other sources describing the same object.
	Merged []MergedRecord `json:"merged"`
}

// MergedRecord is a record absorbed by dedup into the sheet's object.
type MergedRecord struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Dataset    DatasetInfo    `json:"dataset"`
	Properties map[string]any `json:"properties"`
}

// Get returns the published Infrastructure with this id. When rankBy returns a
// numeric attribute for its layer, the sheet also ranks it within its région
// by that attribute.
func (s Store) Get(ctx context.Context, id string, rankBy func(layer string) string) (Detail, error) {
	var (
		d                                Detail
		geometry                         string
		name                             string
		subcategory, region, departement *string
		attributes                       map[string]any
	)
	err := s.Pool.QueryRow(ctx, `
		SELECT i.id, i.layer, ST_AsGeoJSON(i.geom, 6), i.name, i.subcategory, i.region, i.departement, i.attributes,
			d.id, d.name, d.publisher, d.license, d.license_url, d.source_url, v.imported_at
		FROM published_infrastructures i
		JOIN datasets d ON d.id = i.dataset_id
		JOIN dataset_versions v ON v.id = i.version_id
		WHERE i.id = $1`, id,
	).Scan(&d.ID, &d.Layer, &geometry, &name, &subcategory, &region, &departement, &attributes,
		&d.Dataset.ID, &d.Dataset.Name, &d.Dataset.Publisher, &d.Dataset.License, &d.Dataset.LicenseURL,
		&d.Dataset.SourceURL, &d.Dataset.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("get infrastructure: %w", err)
	}
	d.Type = "Feature"
	d.Geometry = []byte(geometry)
	d.Properties = properties(attributes, name, &d.Dataset.ID, subcategory, region, departement)

	merged, err := s.merged(ctx, d.ID)
	if err != nil {
		return Detail{}, err
	}
	d.Merged = merged

	attr := rankBy(d.Layer)
	if v, ok := attributes[attr].(float64); ok && attr != "" && region != nil {
		r := Rank{Attribute: attr}
		err := s.Pool.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE (i.attributes ->> $3)::numeric > $4) + 1, count(*), max(r.nom)
			FROM published_infrastructures i
			JOIN regions r ON r.code = i.region
			WHERE i.layer = $1 AND i.region = $2 AND jsonb_typeof(i.attributes -> $3) = 'number'`,
			d.Layer, *region, attr, v,
		).Scan(&r.Rank, &r.Of, &r.Scope)
		if err != nil {
			return Detail{}, fmt.Errorf("rank infrastructure: %w", err)
		}
		if r.Of > 0 {
			d.Context = &r
		}
	}
	return d, nil
}

// Datasets lists the Datasets whose licence is approved: the published
// version (date and object count) and the last import, whatever its outcome.
func (s Store) Datasets(ctx context.Context) ([]DatasetStatus, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT d.id, d.name, d.publisher, d.license, d.license_url, d.source_url,
			v.imported_at, coalesce(pj.imported, 0),
			j.id, j.status, j.started_at, j.finished_at, coalesce(j.imported, 0), coalesce(j.rejected, 0),
			coalesce(j.repaired, 0), coalesce(j.skipped, 0), coalesce(j.errors, '[]')
		FROM datasets d
		LEFT JOIN dataset_versions v ON v.id = d.published_version_id
		LEFT JOIN import_jobs pj ON pj.id = v.import_job_id
		LEFT JOIN LATERAL (
			SELECT * FROM import_jobs WHERE dataset_id = d.id ORDER BY started_at DESC, id DESC LIMIT 1
		) j ON true
		WHERE d.validation_status = 'approved'
		ORDER BY d.id`)
	if err != nil {
		return nil, fmt.Errorf("list datasets: %w", err)
	}
	defer rows.Close()
	out := []DatasetStatus{}
	for rows.Next() {
		var (
			ds     DatasetStatus
			jobID  *int64
			status *string
			start  *time.Time
			job    ImportInfo
		)
		if err := rows.Scan(&ds.ID, &ds.Name, &ds.Publisher, &ds.License, &ds.LicenseURL, &ds.SourceURL,
			&ds.UpdatedAt, &ds.Count,
			&jobID, &status, &start, &job.FinishedAt, &job.Imported, &job.Rejected, &job.Repaired, &job.Skipped, &job.Errors); err != nil {
			return nil, err
		}
		ds.Published = ds.UpdatedAt != nil
		if jobID != nil {
			job.ID, job.Status, job.StartedAt = *jobID, *status, *start
			if job.FinishedAt != nil {
				d := job.FinishedAt.Sub(job.StartedAt).Milliseconds()
				job.DurationMs = &d
			}
			ds.LastImport = &job
		}
		out = append(out, ds)
	}
	return out, rows.Err()
}

// merged returns the published records absorbed into this one.
func (s Store) merged(ctx context.Context, id string) ([]MergedRecord, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT i.id, i.name, i.attributes, d.id, d.name, d.publisher, d.license, d.license_url, d.source_url, v.imported_at
		FROM infrastructure_merges m
		JOIN infrastructures i ON i.id = m.absorbed_id
		JOIN datasets d ON d.id = i.dataset_id AND d.validation_status = 'approved' AND i.version_id = d.published_version_id
		JOIN dataset_versions v ON v.id = i.version_id
		WHERE m.primary_id = $1
		ORDER BY i.name, i.id`, id)
	if err != nil {
		return nil, fmt.Errorf("merged records: %w", err)
	}
	defer rows.Close()
	out := []MergedRecord{}
	for rows.Next() {
		var r MergedRecord
		if err := rows.Scan(&r.ID, &r.Name, &r.Properties, &r.Dataset.ID, &r.Dataset.Name, &r.Dataset.Publisher,
			&r.Dataset.License, &r.Dataset.LicenseURL, &r.Dataset.SourceURL, &r.Dataset.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
