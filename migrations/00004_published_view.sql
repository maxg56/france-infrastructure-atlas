-- +goose Up
-- La règle de publication en un seul endroit : seule la version publiée d'un
-- Dataset dont la licence est validée est visible.
CREATE VIEW published_infrastructures AS
SELECT i.*
FROM infrastructures i
JOIN datasets d ON d.id = i.dataset_id
WHERE d.validation_status = 'approved'
  AND i.version_id = d.published_version_id;

-- +goose Down
DROP VIEW published_infrastructures;
