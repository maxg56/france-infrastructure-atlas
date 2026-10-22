-- +goose Up
-- Résultats de l'analyse « qualite_completude » (analytics/qualite_completude) :
-- part des Infrastructures publiées de chaque source et couche qui renseignent
-- chaque attribut, et score de complétude de la source (moyenne sur ses attributs).
CREATE TABLE analytics.analytics_qualite_completude (
    run_id       bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    dataset_id   text NOT NULL,
    layer        text NOT NULL,
    attribut     text NOT NULL,
    objets       integer NOT NULL CHECK (objets > 0),
    renseignes   integer NOT NULL CHECK (renseignes > 0 AND renseignes <= objets),
    completude   double precision NOT NULL CHECK (completude > 0 AND completude <= 1),
    score_source double precision NOT NULL CHECK (score_source > 0 AND score_source <= 1),
    UNIQUE (run_id, dataset_id, layer, attribut)
);

-- +goose Down
DROP TABLE analytics.analytics_qualite_completude;
