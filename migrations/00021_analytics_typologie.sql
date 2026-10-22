-- +goose Up
-- Résultats de l'analyse « typologie » (analytics/typologie) : une ligne par
-- département métropolitain, avec son groupe k-means, la description du
-- groupe, ses coordonnées sur les deux premières composantes de l'ACP et les
-- variables brutes de la classification. Servie par l'endpoint générique et
-- par la couche « Typologie des départements » du catalogue.
CREATE TABLE analytics.analytics_typologie (
    run_id             bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    departement        text NOT NULL,
    -- Groupe k-means, numéroté par effectif décroissant ('1', '2'…).
    groupe             text NOT NULL,
    groupe_libelle     text NOT NULL,
    groupe_description text NOT NULL,
    -- 1 : le département le plus proche du centre de son groupe.
    rang_typique       integer NOT NULL CHECK (rang_typique > 0),
    silhouette         double precision NOT NULL CHECK (silhouette BETWEEN -1 AND 1),
    -- Groupe HDBSCAN, pour comparaison ; NULL : département isolé (bruit).
    groupe_hdbscan     text,
    composante_1       double precision NOT NULL,
    composante_2       double precision NOT NULL,
    superficie_km2     double precision NOT NULL CHECK (superficie_km2 > 0),
    -- Densités pour 1 000 km² (routes : km pour 1 000 km²) et présences ;
    -- NULL quand aucune source de la variable n'est publiée.
    eolien_densite     double precision,
    solaire_densite    double precision,
    gares_densite      double precision,
    industrie_densite  double precision,
    routes_densite     double precision,
    port               boolean,
    aeroport           boolean,
    UNIQUE (run_id, departement)
);

-- +goose Down
DROP TABLE analytics.analytics_typologie;
