-- +goose Up

-- Référentiel des communes (centroïdes). Complété par les polygones IGN plus tard.
CREATE TABLE communes (
    code        text PRIMARY KEY,
    nom         text NOT NULL,
    departement text NOT NULL,
    region      text NOT NULL,
    centre      geometry(Point, 4326) NOT NULL
);

CREATE TABLE datasets (
    id                   text PRIMARY KEY,
    name                 text NOT NULL,
    publisher            text NOT NULL,
    license              text NOT NULL,
    license_url          text NOT NULL,
    source_url           text NOT NULL,
    validation_status    text NOT NULL DEFAULT 'pending'
                         CHECK (validation_status IN ('pending', 'approved', 'rejected')),
    published_version_id bigint,
    updated_at           timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE import_jobs (
    id          bigserial PRIMARY KEY,
    dataset_id  text NOT NULL REFERENCES datasets (id),
    status      text NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    imported    integer NOT NULL DEFAULT 0,
    rejected    integer NOT NULL DEFAULT 0,
    repaired    integer NOT NULL DEFAULT 0,
    skipped     integer NOT NULL DEFAULT 0,
    errors      jsonb NOT NULL DEFAULT '[]'
);

CREATE TABLE dataset_versions (
    id                  bigserial PRIMARY KEY,
    dataset_id          text NOT NULL REFERENCES datasets (id),
    import_job_id       bigint NOT NULL REFERENCES import_jobs (id),
    source_published_at timestamptz,
    imported_at         timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE datasets
    ADD CONSTRAINT datasets_published_version_fk
    FOREIGN KEY (published_version_id) REFERENCES dataset_versions (id);

-- Une ligne par Infrastructure et par version de Dataset. Seules les lignes de
-- la version publiée sont servies ; une nouvelle version n'est visible qu'après
-- la bascule atomique de datasets.published_version_id.
CREATE TABLE infrastructures (
    version_id  bigint NOT NULL REFERENCES dataset_versions (id) ON DELETE CASCADE,
    -- Identifiant public stable entre imports : "<dataset>:<identifiant source>".
    id          text NOT NULL,
    dataset_id  text NOT NULL REFERENCES datasets (id),
    source_id   text NOT NULL,
    name        text NOT NULL,
    layer       text NOT NULL,
    subcategory text,
    region      text,
    departement text,
    attributes  jsonb NOT NULL DEFAULT '{}',
    geom        geometry(Geometry, 4326) NOT NULL,
    PRIMARY KEY (version_id, id)
);

CREATE INDEX infrastructures_geom_idx ON infrastructures USING gist (geom);
CREATE INDEX infrastructures_layer_id_idx ON infrastructures (layer, id);
CREATE INDEX infrastructures_region_idx ON infrastructures (region);
CREATE INDEX infrastructures_departement_idx ON infrastructures (departement);
CREATE INDEX infrastructures_attributes_idx ON infrastructures USING gin (attributes);

-- Lit une géométrie GeoJSON dans le SRID donné ; NULL si elle est illisible.
-- +goose StatementBegin
CREATE FUNCTION atlas_try_geometry(geojson text, srid integer) RETURNS geometry
LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN
    IF geojson IS NULL THEN
        RETURN NULL;
    END IF;
    RETURN ST_SetSRID(ST_GeomFromGeoJSON(geojson), srid);
EXCEPTION WHEN OTHERS THEN
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION atlas_try_geometry(text, integer);
DROP TABLE infrastructures;
ALTER TABLE datasets DROP CONSTRAINT datasets_published_version_fk;
DROP TABLE dataset_versions;
DROP TABLE import_jobs;
DROP TABLE datasets;
DROP TABLE communes;
