-- +goose Up
-- Module analytics (Python, dossier analytics/) : il lit les données publiées
-- et écrit ses résultats dans le schéma « analytics », que l'API sert en
-- lecture (/api/v1/analytics/{analyse}). Chaque analyse a sa table de
-- résultats analytics.analytics_<analyse>, créée par une migration.
CREATE SCHEMA analytics;

-- Une exécution d'une analyse. Le module remplace, dans une seule
-- transaction, l'exécution précédente de la même analyse et ses résultats :
-- l'API ne voit jamais un calcul à moitié écrit.
CREATE TABLE analytics.analytics_runs (
    id            bigserial PRIMARY KEY,
    analysis      text NOT NULL,
    -- Version de la méthode, incrémentée par l'analyse quand son calcul change.
    version       text NOT NULL,
    computed_at   timestamptz NOT NULL DEFAULT now(),
    duration_ms   integer NOT NULL,
    parameters    jsonb NOT NULL DEFAULT '{}',
    -- Versions publiées lues lors du calcul : { "<dataset>": <version> }.
    data_versions jsonb NOT NULL DEFAULT '{}',
    input_rows    integer NOT NULL,
    output_rows   integer NOT NULL
);
CREATE INDEX analytics_runs_analysis_idx ON analytics.analytics_runs (analysis, computed_at DESC);

-- Rôles du module. Les rôles sont communs à tout le serveur PostgreSQL : ils
-- peuvent déjà exister (autre base du même serveur, restauration).
--   atlas_analytics_ro : lecture des vues publiées et des communes, rien d'autre ;
--   atlas_analytics_rw : écriture dans le schéma analytics, rien d'autre ;
--   atlas_analytics    : rôle de connexion du module, membre des deux. Son mot
--                        de passe est posé par l'API au démarrage, depuis
--                        ATLAS_ANALYTICS_PASSWORD (sans variable, pas de connexion).
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'atlas_analytics_ro') THEN
        CREATE ROLE atlas_analytics_ro NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'atlas_analytics_rw') THEN
        CREATE ROLE atlas_analytics_rw NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'atlas_analytics') THEN
        CREATE ROLE atlas_analytics LOGIN PASSWORD NULL;
    END IF;
END
$$;
-- +goose StatementEnd
GRANT atlas_analytics_ro, atlas_analytics_rw TO atlas_analytics;

-- Les vues publiées appliquent la règle de publication avec les droits de leur
-- propriétaire : le module n'a aucun droit sur les tables sous-jacentes. Une
-- nouvelle vue published_* doit lui être ouverte par sa propre migration.
GRANT SELECT ON published_infrastructures, published_series_points, communes TO atlas_analytics_ro;

GRANT USAGE ON SCHEMA analytics TO atlas_analytics_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA analytics TO atlas_analytics_rw;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA analytics TO atlas_analytics_rw;
-- Les tables de résultats créées par les migrations suivantes (même rôle que
-- celle-ci) reçoivent les mêmes droits.
ALTER DEFAULT PRIVILEGES IN SCHEMA analytics
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO atlas_analytics_rw;
ALTER DEFAULT PRIVILEGES IN SCHEMA analytics
    GRANT USAGE ON SEQUENCES TO atlas_analytics_rw;

-- +goose Down
-- Retire tous les droits accordés aux rôles dans cette base (privilèges par
-- défaut compris) ; les rôles eux-mêmes restent s'ils servent ailleurs.
DROP OWNED BY atlas_analytics, atlas_analytics_ro, atlas_analytics_rw;
DROP SCHEMA analytics CASCADE;
