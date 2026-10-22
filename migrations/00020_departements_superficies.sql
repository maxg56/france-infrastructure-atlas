-- +goose Up
-- Référentiel des départements pour les analyses : code, nom, région et
-- superficie (km², mesurée sur l'ellipsoïde), sans le contour. Le module
-- analytics n'a aucun droit sur la table departements : cette vue lui ouvre le
-- strict nécessaire pour calculer des densités par département (analyse
-- « typologie »). Comme les vues publiées, elle s'exécute avec les droits de
-- son propriétaire.
CREATE VIEW departements_superficies AS
SELECT code, nom, region, ST_Area(geom::geography) / 1e6 AS superficie_km2
FROM departements;

GRANT SELECT ON departements_superficies TO atlas_analytics_ro;

-- +goose Down
DROP VIEW departements_superficies;
