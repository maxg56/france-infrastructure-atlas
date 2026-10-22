-- +goose Up
-- Résultats de l'analyse « accessibilite » (analytics/accessibilite) : une
-- ligne par commune (arrondissements municipaux compris), avec la distance à
-- vol d'oiseau, depuis son centre, à la gare de voyageurs, à l'aéroport et
-- au port de commerce publiés les plus proches, et un score d'accessibilité
-- de 0 à 100. Servie par l'endpoint générique et par la couche
-- « Accessibilité des communes » du catalogue.
CREATE TABLE analytics.analytics_accessibilite (
    run_id               bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    commune              text NOT NULL,
    -- « Saint-Malo (35) » : titre de la fiche.
    nom                  text NOT NULL,
    -- Distances en km et nom de l'équipement ; NULL quand la couche n'a
    -- aucune donnée publiée.
    distance_gare_km     double precision CHECK (distance_gare_km >= 0),
    gare                 text,
    distance_aeroport_km double precision CHECK (distance_aeroport_km >= 0),
    aeroport             text,
    distance_port_km     double precision CHECK (distance_port_km >= 0),
    port                 text,
    -- Moyenne des sous-scores des équipements connus ; NULL sans aucun.
    score                double precision CHECK (score BETWEEN 0 AND 100),
    -- Nombre d'équipements entrant dans le score (0 à 3).
    equipements          integer NOT NULL CHECK (equipements BETWEEN 0 AND 3),
    UNIQUE (run_id, commune)
);

-- +goose Down
DROP TABLE analytics.analytics_accessibilite;
