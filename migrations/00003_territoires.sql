-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent;

-- Forme de recherche : minuscules, sans accents, tirets et apostrophes en
-- espaces (« Saint-Malo » ↔ « saint malo »). unaccent() n'est que STABLE ;
-- ce wrapper IMMUTABLE permet d'indexer l'expression.
-- +goose StatementBegin
CREATE FUNCTION atlas_normalize(text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT translate(lower(public.unaccent('public.unaccent'::regdictionary, $1)), '-''’', '   ')
$$;
-- +goose StatementEnd

CREATE TABLE regions (
    code text PRIMARY KEY,
    nom  text NOT NULL,
    geom geometry(MultiPolygon, 4326) NOT NULL
);

CREATE TABLE departements (
    code   text PRIMARY KEY,
    nom    text NOT NULL,
    region text NOT NULL REFERENCES regions (code),
    geom   geometry(MultiPolygon, 4326) NOT NULL
);

-- Les communes portent désormais leur contour ; le centre est dérivé du contour.
ALTER TABLE communes
    ADD COLUMN geom geometry(MultiPolygon, 4326),
    -- Commune de rattachement d'un arrondissement municipal (Paris, Lyon, Marseille).
    ADD COLUMN commune_parent text;

CREATE INDEX regions_geom_idx ON regions USING gist (geom);
CREATE INDEX departements_geom_idx ON departements USING gist (geom);
CREATE INDEX communes_geom_idx ON communes USING gist (geom);
CREATE INDEX regions_nom_idx ON regions (atlas_normalize(nom) text_pattern_ops);
CREATE INDEX departements_nom_idx ON departements (atlas_normalize(nom) text_pattern_ops);
CREATE INDEX communes_nom_idx ON communes (atlas_normalize(nom) text_pattern_ops);

-- +goose Down
DROP INDEX communes_nom_idx;
DROP INDEX communes_geom_idx;
ALTER TABLE communes DROP COLUMN commune_parent, DROP COLUMN geom;
DROP TABLE departements;
DROP TABLE regions;
DROP FUNCTION atlas_normalize(text);
DROP EXTENSION IF EXISTS unaccent;
