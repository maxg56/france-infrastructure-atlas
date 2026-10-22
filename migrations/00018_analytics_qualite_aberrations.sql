-- +goose Up
-- Résultats de l'analyse « qualite_aberrations » (analytics/qualite_aberrations) :
-- valeurs aberrantes des attributs numériques des Infrastructures publiées.
-- Une ligne par valeur signalée par au moins une des deux méthodes (IQR,
-- Isolation Forest), comparée aux objets de la même source, couche,
-- sous-catégorie et du même attribut.
CREATE TABLE analytics.analytics_qualite_aberrations (
    run_id            bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    dataset_id        text NOT NULL,
    layer             text NOT NULL,
    -- '' : objets sans sous-catégorie.
    subcategory       text NOT NULL,
    attribut          text NOT NULL,
    infrastructure_id text NOT NULL,
    nom               text NOT NULL,
    valeur            double precision NOT NULL,
    -- 'log' : méthodes appliquées au logarithme des valeurs (toutes positives).
    echelle           text NOT NULL CHECK (echelle IN ('log', 'lineaire')),
    -- Bornes de la méthode IQR, dans l'unité de l'attribut.
    borne_basse       double precision NOT NULL,
    borne_haute       double precision NOT NULL,
    aberrant_iqr      boolean NOT NULL,
    -- Score d'anomalie de l'Isolation Forest, entre 0 et 1 (au-delà de 0,5 : aberrant).
    score_if          double precision NOT NULL,
    aberrant_if       boolean NOT NULL,
    -- Nombre de valeurs du groupe de comparaison.
    effectif          integer NOT NULL CHECK (effectif > 0),
    CHECK (aberrant_iqr OR aberrant_if),
    UNIQUE (run_id, attribut, infrastructure_id)
);

-- +goose Down
DROP TABLE analytics.analytics_qualite_aberrations;
