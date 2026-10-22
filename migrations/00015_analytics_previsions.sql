-- +goose Up
-- Résultats de l'analyse « previsions » (analytics/previsions) : tendance et
-- prévision de chaque série annuelle publiée, par territoire et par
-- composante, avec le backtest qui justifie (ou non) la prévision.
CREATE TABLE analytics.analytics_previsions (
    run_id         bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE,
    serie          text NOT NULL,
    -- '' : France entière, sinon code INSEE de la région.
    territoire     text NOT NULL,
    -- '' : valeur tracée par le dashboard (somme des composantes), sinon filière.
    cle            text NOT NULL,
    -- Années publiées, toutes utilisées pour ajuster le modèle retenu.
    points         integer NOT NULL CHECK (points > 0),
    premiere_annee integer NOT NULL,
    derniere_annee integer NOT NULL CHECK (derniere_annee >= premiere_annee),
    -- prevision : un modèle bat la baseline ; repli_baseline : aucun ne la bat,
    -- la dernière valeur reconduite n'est pas une prévision ;
    -- donnees_insuffisantes : trop peu d'années pour un backtest.
    statut         text NOT NULL CHECK (statut IN ('prevision', 'repli_baseline', 'donnees_insuffisantes')),
    -- Modèle retenu (naif en repli ; NULL si données insuffisantes).
    modele         text,
    -- Années prévues en walk-forward, communes à tous les modèles comparés.
    plis           integer NOT NULL CHECK (plis >= 0),
    -- Erreurs à un an du modèle retenu et de la baseline (unité de la série) ;
    -- mape en fraction, NULL si une valeur réelle est nulle.
    mae            double precision,
    rmse           double precision,
    mape           double precision,
    mae_baseline   double precision,
    -- Scores de chaque modèle comparé : [{modele, mae, rmse, mape, couverture80, couverture95}].
    modeles        jsonb NOT NULL,
    -- Années prévues : [{annee, valeur, bas80, haut80, bas95, haut95}] ; vide sans modèle.
    projection     jsonb NOT NULL,
    UNIQUE (run_id, serie, territoire, cle),
    CHECK ((statut = 'donnees_insuffisantes') = (modele IS NULL))
);

-- +goose Down
DROP TABLE analytics.analytics_previsions;
