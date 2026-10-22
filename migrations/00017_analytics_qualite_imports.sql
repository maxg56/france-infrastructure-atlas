-- +goose Up
-- Résultats de l'analyse « qualite_imports » (analytics/qualite_imports) :
-- cartes de contrôle des imports. Une ligne par import réussi et par
-- indicateur (volume importé, taux de rejet, taux de réparation), avec les
-- limites de contrôle de la série et les règles de dérive déclenchées.
CREATE TABLE analytics.analytics_qualite_imports (
    run_id           bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    dataset_id       text NOT NULL,
    indicateur       text NOT NULL CHECK (indicateur IN ('volume', 'taux_rejet', 'taux_reparation')),
    debut            timestamptz NOT NULL,
    job_id           bigint NOT NULL,
    valeur           double precision NOT NULL,
    -- Moyenne des derniers imports (fenêtre en paramètre) ; NULL au début de la série.
    moyenne_mobile   double precision,
    -- Limites de la série, estimées sur ses premiers points ; NULL tant que
    -- l'historique est trop court pour les estimer.
    centre           double precision,
    sigma            double precision,
    -- Intervalle de confiance à 95 % de sigma : l'incertitude des limites.
    sigma_bas        double precision,
    sigma_haut       double precision,
    limite_basse     double precision,
    limite_haute     double precision,
    -- Nombre de points ayant servi à estimer les limites.
    points_reference integer NOT NULL CHECK (points_reference >= 0),
    -- Règles de dérive déclenchées par ce point : '1' à '4' (Western
    -- Electric), 'mm' (moyenne mobile hors de ses limites).
    regles           text[] NOT NULL DEFAULT '{}',
    -- Règle actuelle du pipeline (baisse de plus de 50 % par rapport à
    -- l'import précédent), pour le volume seulement.
    regle_actuelle   boolean,
    UNIQUE (run_id, dataset_id, indicateur, job_id)
);

-- +goose Down
DROP TABLE analytics.analytics_qualite_imports;
