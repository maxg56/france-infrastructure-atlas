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
	d.Properties = properties(attributes, name, d.Dataset.ID, subcategory, region, departement)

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

// Datasets lists the published, approved Datasets with their object count.
func (s Store) Datasets(ctx context.Context) ([]DatasetInfo, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT d.id, d.name, d.publisher, d.license, d.license_url, d.source_url, v.imported_at, j.imported
		FROM datasets d
		JOIN dataset_versions v ON v.id = d.published_version_id
		JOIN import_jobs j ON j.id = v.import_job_id
		WHERE d.validation_status = 'approved'
		ORDER BY d.id`)
	if err != nil {
		return nil, fmt.Errorf("list datasets: %w", err)
	}
	defer rows.Close()
	out := []DatasetInfo{}
	for rows.Next() {
		var ds DatasetInfo
		if err := rows.Scan(&ds.ID, &ds.Name, &ds.Publisher, &ds.License, &ds.LicenseURL, &ds.SourceURL,
			&ds.UpdatedAt, &ds.Count); err != nil {
			return nil, err
		}
		out = append(out, ds)
	}
	return out, rows.Err()
}
