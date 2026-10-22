-- +goose Up
-- Résultats de l'analyse « regroupements » (analytics/regroupements) : les
-- regroupements spatiaux (DBSCAN, distance en mètres) d'installations
-- éoliennes et solaires publiées, un point par regroupement. Servie par
-- l'endpoint générique et par la couche « Regroupements éoliens et solaires »
-- du catalogue, qui dessine la colonne geom (ADR 0003).
CREATE TABLE analytics.analytics_regroupements (
    run_id        bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    -- « eolien-1 », « solaire-12 » : numéro par puissance décroissante.
    regroupement  text NOT NULL,
    filiere       text NOT NULL CHECK (filiere IN ('eolien', 'solaire')),
    libelle       text NOT NULL,
    -- Territoire de la plus grande puissance du regroupement (codes).
    region        text,
    departement   text,
    installations integer NOT NULL CHECK (installations >= 2),
    -- Somme des puissances connues ; NULL si aucune n'est publiée.
    puissance_mw  double precision CHECK (puissance_mw >= 0),
    -- Distance du centre à l'installation la plus éloignée.
    rayon_km      double precision NOT NULL CHECK (rayon_km >= 0),
    -- Centre du regroupement, pondéré par la puissance.
    geom          geometry(Point, 4326) NOT NULL,
    UNIQUE (run_id, regroupement)
);
CREATE INDEX analytics_regroupements_geom_idx ON analytics.analytics_regroupements USING gist (geom);

-- +goose Down
DROP TABLE analytics.analytics_regroupements;
