-- +goose Up
-- Résultats de l'analyse « autocorrelation » (analytics/autocorrelation) :
-- indice de Moran global et local (LISA) de la puissance éolienne et solaire
-- installée par département, une ligne par département métropolitain. Les
-- colonnes *_moran_* (indice global et sa p-valeur) sont les mêmes sur toutes
-- les lignes d'un calcul. Servie par l'endpoint générique et par les couches
-- « Zones chaudes et froides » du catalogue.
CREATE TABLE analytics.analytics_autocorrelation (
    run_id               bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    departement          text NOT NULL,
    voisins              integer NOT NULL CHECK (voisins >= 0),
    -- Puissance installée en MW pour 1 000 km² ; NULL sans donnée publiée.
    eolien_densite       double precision CHECK (eolien_densite >= 0),
    -- Indice local, pseudo p-valeur (permutations conditionnelles) et zone :
    -- chaud, froid, haut-bas, bas-haut ou non-significatif.
    eolien_lisa          double precision,
    eolien_p             double precision CHECK (eolien_p > 0 AND eolien_p <= 1),
    eolien_zone          text CHECK (eolien_zone IN ('chaud', 'froid', 'haut-bas', 'bas-haut', 'non-significatif')),
    eolien_moran_i       double precision,
    eolien_moran_p       double precision CHECK (eolien_moran_p > 0 AND eolien_moran_p <= 1),
    solaire_densite      double precision CHECK (solaire_densite >= 0),
    solaire_lisa         double precision,
    solaire_p            double precision CHECK (solaire_p > 0 AND solaire_p <= 1),
    solaire_zone         text CHECK (solaire_zone IN ('chaud', 'froid', 'haut-bas', 'bas-haut', 'non-significatif')),
    solaire_moran_i      double precision,
    solaire_moran_p      double precision CHECK (solaire_moran_p > 0 AND solaire_moran_p <= 1),
    UNIQUE (run_id, departement)
);

-- +goose Down
DROP TABLE analytics.analytics_autocorrelation;
