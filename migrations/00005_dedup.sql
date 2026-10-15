-- +goose Up
-- Fusions entre sources d'une même couche : l'objet « absorbé » n'est plus
-- servi, l'objet « principal » le cite dans sa fiche. Recalculées après
-- chaque import d'un Dataset de la couche.
CREATE TABLE infrastructure_merges (
    layer       text NOT NULL,
    primary_id  text NOT NULL,
    absorbed_id text PRIMARY KEY,
    distance_m  double precision NOT NULL
);
CREATE INDEX infrastructure_merges_primary_idx ON infrastructure_merges (primary_id);

ALTER TABLE import_jobs ADD COLUMN merged integer NOT NULL DEFAULT 0;

CREATE OR REPLACE VIEW published_infrastructures AS
SELECT i.*
FROM infrastructures i
JOIN datasets d ON d.id = i.dataset_id
WHERE d.validation_status = 'approved'
  AND i.version_id = d.published_version_id
  AND NOT EXISTS (SELECT 1 FROM infrastructure_merges m WHERE m.absorbed_id = i.id);

-- +goose Down
CREATE OR REPLACE VIEW published_infrastructures AS
SELECT i.*
FROM infrastructures i
JOIN datasets d ON d.id = i.dataset_id
WHERE d.validation_status = 'approved'
  AND i.version_id = d.published_version_id;
ALTER TABLE import_jobs DROP COLUMN merged;
DROP TABLE infrastructure_merges;
