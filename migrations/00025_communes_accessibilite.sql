-- +goose Up
-- Équipements de transport les plus proches de chaque commune, pour l'analyse
-- « accessibilite » (ticket #31) : gare de voyageurs, aéroport et port de
-- commerce publiés les plus proches du centre de la commune, avec leur
-- distance à vol d'oiseau en mètres (ellipsoïde WGS 84).
--
-- Plus proches voisins indexés : pour chaque commune, un parcours d'un index
-- GiST ci-dessous dans l'ordre des distances (opérateur <-> sur la géographie,
-- distance sur la sphère) s'arrête au premier équipement publié de la couche ;
-- sa distance est ensuite mesurée sur l'ellipsoïde (ST_Distance). Un index
-- partiel par couche (quelques milliers d'objets au plus), sur l'expression
-- geom::geography de la requête : un index commun aux trois couches ferait
-- parcourir les gares avant d'atteindre un aéroport (2,5 fois plus lent).
-- Plan et temps de calcul : analytics/accessibilite/methode.ipynb.
--
-- Communes : celles du référentiel, arrondissements municipaux de Paris, Lyon
-- et Marseille compris, sans la commune qui les regroupe (son contour les
-- recouvre). Un équipement d'une couche sans donnée publiée est NULL.
-- Ports : ports maritimes et fluviaux, sans les terminaux méthaniers, qui ne
-- sont pas des ports de commerce ouverts à tous les trafics.
--
-- La vue s'exécute avec les droits de son propriétaire, sur les vues publiées
-- et les communes que le module lit déjà : elle place la requête et son index
-- en un seul endroit, testé par le seam backend.
CREATE INDEX infrastructures_gares_geog_idx ON infrastructures
    USING gist ((geom::geography)) WHERE layer = 'rail-gares';
CREATE INDEX infrastructures_aeroports_geog_idx ON infrastructures
    USING gist ((geom::geography)) WHERE layer = 'aeroports';
CREATE INDEX infrastructures_ports_geog_idx ON infrastructures
    USING gist ((geom::geography)) WHERE layer = 'ports';

CREATE VIEW communes_accessibilite AS
SELECT c.code, c.nom, c.departement, c.region,
       g.id AS gare_id, g.name AS gare_nom, g.distance_m AS gare_distance_m,
       a.id AS aeroport_id, a.name AS aeroport_nom, a.distance_m AS aeroport_distance_m,
       p.id AS port_id, p.name AS port_nom, p.distance_m AS port_distance_m
FROM communes c
LEFT JOIN LATERAL (
    SELECT i.id, i.name, ST_Distance(i.geom::geography, c.centre::geography) AS distance_m
    FROM published_infrastructures i
    WHERE i.layer = 'rail-gares'
    ORDER BY i.geom::geography <-> c.centre::geography
    LIMIT 1
) g ON true
LEFT JOIN LATERAL (
    SELECT i.id, i.name, ST_Distance(i.geom::geography, c.centre::geography) AS distance_m
    FROM published_infrastructures i
    WHERE i.layer = 'aeroports'
    ORDER BY i.geom::geography <-> c.centre::geography
    LIMIT 1
) a ON true
LEFT JOIN LATERAL (
    SELECT i.id, i.name, ST_Distance(i.geom::geography, c.centre::geography) AS distance_m
    FROM published_infrastructures i
    WHERE i.layer = 'ports' AND i.subcategory IS DISTINCT FROM 'terminal-methanier'
    ORDER BY i.geom::geography <-> c.centre::geography
    LIMIT 1
) p ON true
WHERE NOT EXISTS (SELECT 1 FROM communes r WHERE r.commune_parent = c.code);

GRANT SELECT ON communes_accessibilite TO atlas_analytics_ro;

-- +goose Down
DROP VIEW communes_accessibilite;
DROP INDEX infrastructures_ports_geog_idx;
DROP INDEX infrastructures_aeroports_geog_idx;
DROP INDEX infrastructures_gares_geog_idx;
