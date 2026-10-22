-- +goose Up
-- Voisinage des départements pour l'analyse « autocorrelation » (ticket #31) :
-- une ligne par couple de départements contigus, dans les deux sens
-- (contiguïté « reine » : une frontière commune ou un seul point commun
-- suffit). Les contours (Admin Express simplifié) partagent leurs limites :
-- deux départements voisins se touchent exactement. La Corse (2A, 2B) forme
-- un voisinage à part. Comme departements_superficies, la vue ouvre au module
-- le strict nécessaire, sans les contours ni la table departements.
CREATE VIEW departements_voisins AS
SELECT a.code, b.code AS voisin
FROM departements a
JOIN departements b ON a.code <> b.code AND ST_Intersects(a.geom, b.geom);

GRANT SELECT ON departements_voisins TO atlas_analytics_ro;

-- +goose Down
DROP VIEW departements_voisins;
