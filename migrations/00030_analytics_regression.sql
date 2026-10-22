-- +goose Up
-- Résultats de l'analyse « regression » (analytics/regression) : une ligne
-- par département métropolitain exploitable, avec les valeurs du modèle
-- (capacité renouvelable, population, superficie, densités), la prédiction
-- de la régression linéaire multiple, son résidu et les mesures d'influence.
-- Servie par l'endpoint générique et par la couche « Résidus de la
-- régression » du catalogue. La population est lue dans la vue
-- published_series_points (série « population », Dataset INSEE) et la
-- superficie dans departements_superficies (migration 00020) : aucun droit
-- nouveau pour le module.
CREATE TABLE analytics.analytics_regression (
    run_id                       bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    departement                  text NOT NULL,
    -- Puissance publiée des installations renouvelables (≥ 1 MW), en MW ;
    -- installations comptées, dont sans puissance publiée (exclues de la somme).
    capacite_mw                  double precision NOT NULL CHECK (capacite_mw >= 0),
    installations                integer NOT NULL CHECK (installations >= 0),
    installations_sans_puissance integer NOT NULL CHECK (installations_sans_puissance BETWEEN 0 AND installations),
    -- Population municipale du millésime lu (année du recensement).
    population                   integer NOT NULL CHECK (population > 0),
    annee_population             text NOT NULL,
    superficie_km2               double precision NOT NULL CHECK (superficie_km2 > 0),
    -- Habitants par km² ; grands sites industriels pour 1 000 km².
    densite_population           double precision NOT NULL CHECK (densite_population > 0),
    industrie_densite            double precision NOT NULL CHECK (industrie_densite >= 0),
    -- Capacité attendue par le modèle, en MW.
    capacite_predite_mw          double precision NOT NULL CHECK (capacite_predite_mw >= 0),
    -- Résidu sur l'échelle log(1 + MW) : > 0, capacité au-dessus de l'attendu.
    residu                       double precision NOT NULL,
    -- Résidu studentisé (externe) : au-delà de ±2, inhabituel.
    residu_studentise            double precision NOT NULL,
    levier                       double precision NOT NULL CHECK (levier BETWEEN 0 AND 1),
    distance_cook                double precision NOT NULL CHECK (distance_cook >= 0),
    -- Distance de Cook au-dessus de 4 / n.
    influent                     boolean NOT NULL,
    -- Qualité du modèle, identique sur chaque ligne : R² ajusté et R² en
    -- validation croisée du modèle linéaire.
    r2_ajuste                    double precision NOT NULL,
    r2_validation                double precision NOT NULL,
    -- Résumé des modèles comparés, identique sur chaque ligne (~2 Ko) :
    -- [{modele, r2_cv, rmse_cv, alpha, constante, coefficients, et pour le
    -- modèle linéaire intervalles95, p_valeurs, vif, diagnostics}].
    modeles                      jsonb NOT NULL,
    UNIQUE (run_id, departement)
);

-- +goose Down
DROP TABLE analytics.analytics_regression;
