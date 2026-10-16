-- +goose Up
-- Recherche d'Infrastructures par nom : sous-chaîne sans casse ni accents.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX infrastructures_name_trgm_idx ON infrastructures USING gin (atlas_normalize(name) gin_trgm_ops);

-- +goose Down
DROP INDEX infrastructures_name_trgm_idx;
DROP EXTENSION IF EXISTS pg_trgm;
