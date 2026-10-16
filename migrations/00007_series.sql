-- +goose Up
-- Séries statistiques (production, consommation, parc installé) : valeurs
-- annuelles publiées par une source, par territoire ('' : France entière) et
-- par composante (filière…, '' pour une valeur unique). Versionnées et
-- publiées comme les Infrastructures.
CREATE TABLE series_points (
    version_id bigint NOT NULL REFERENCES dataset_versions (id) ON DELETE CASCADE,
    dataset_id text NOT NULL REFERENCES datasets (id),
    series     text NOT NULL,
    territory  text NOT NULL,
    period     text NOT NULL,
    key        text NOT NULL,
    value      double precision NOT NULL,
    PRIMARY KEY (version_id, series, territory, period, key)
);

CREATE VIEW published_series_points AS
SELECT p.*
FROM series_points p
JOIN datasets d ON d.id = p.dataset_id
WHERE d.validation_status = 'approved'
  AND p.version_id = d.published_version_id;

-- +goose Down
DROP VIEW published_series_points;
DROP TABLE series_points;
