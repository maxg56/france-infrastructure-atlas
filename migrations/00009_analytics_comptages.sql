-- +goose Up
-- Résultats de l'analyse « comptages » (analytics/comptages) : nombre
-- d'Infrastructures publiées par couche et par département. Les lignes sont
-- servies dans l'ordre des colonnes.
CREATE TABLE analytics.analytics_comptages (
    run_id      bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    layer       text NOT NULL,
    -- NULL : objet hors de tout territoire métropolitain.
    region      text,
    departement text,
    count       integer NOT NULL CHECK (count > 0),
    UNIQUE NULLS NOT DISTINCT (run_id, layer, region, departement)
);

-- +goose Down
DROP TABLE analytics.analytics_comptages;
