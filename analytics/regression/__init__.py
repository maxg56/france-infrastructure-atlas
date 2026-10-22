"""Régression explicative de la capacité renouvelable installée par département.

La capacité renouvelable installée (installations de 1 MW et plus) de chaque
département métropolitain est mise en regard de trois caractéristiques du
territoire : sa superficie, sa densité de population et sa densité de grands
sites industriels. Une régression linéaire multiple (moindres carrés
ordinaires) sert de modèle de référence ; Ridge et Lasso, en comparaison,
disent si une régularisation change la lecture. Les diagnostics (résidus,
VIF, points influents, validation croisée) accompagnent les résidus, qui
désignent les départements au-dessus ou en dessous de ce qu'attendrait le
modèle. Association, pas causalité. Méthode : ``methode.ipynb``.
"""

from dataclasses import dataclass
from typing import Any

import numpy as np
import pandas as pd
import psycopg
import statsmodels.api as sm
from psycopg.types.json import Jsonb
from sklearn.base import clone
from sklearn.dummy import DummyRegressor
from sklearn.linear_model import LassoCV, LinearRegression, RidgeCV
from sklearn.model_selection import KFold
from sklearn.pipeline import make_pipeline
from sklearn.preprocessing import StandardScaler
from statsmodels.stats.diagnostic import het_breuschpagan
from statsmodels.stats.outliers_influence import variance_inflation_factor
from statsmodels.stats.stattools import jarque_bera

from socle import Analyse

VERSION = "1"

# Filières renouvelables de la couche « production-installations » ; le
# pompage-turbinage est classé « stockage » par les sources, donc exclu.
RENOUVELABLES = (
    "hydraulique",
    "eolien",
    "solaire",
    "bioenergies",
    "energies-marines",
    "geothermie",
)

# Variables explicatives, transformées (voir ``preparer``), dans l'ordre.
VARIABLES = {
    "log_superficie": "superficie (log)",
    "log_densite_population": "densité de population (log)",
    "log_industrie_densite": "densité de grands sites industriels (log(1 + x))",
}

LUES = (
    "departement",
    "superficie_km2",
    "population",
    "annee_population",
    "capacite_mw",
    "installations",
    "installations_sans_puissance",
    "industrie",
)

COLONNES = (
    "departement",
    "capacite_mw",
    "installations",
    "installations_sans_puissance",
    "population",
    "annee_population",
    "superficie_km2",
    "densite_population",
    "industrie_densite",
    "capacite_predite_mw",
    "residu",
    "residu_studentise",
    "levier",
    "distance_cook",
    "influent",
    "r2_ajuste",
    "r2_validation",
    "modeles",
)

PARAMETRES = {
    # Graine du découpage de la validation croisée.
    "graine": 2026,
    # Validation croisée : plis et répétitions (découpages différents).
    "plis": 5,
    "repetitions": 20,
    # Grilles des pénalités essayées (exposants de 10, bornes comprises).
    "ridge_log10_alpha": [-3, 3],
    "lasso_log10_alpha": [-4, 1],
    "alphas_par_grille": 41,
    # Point influent : distance de Cook au-dessus de seuil_cook / n.
    "seuil_cook": 4,
    # Levier élevé : au-dessus de seuil_levier * p / n (p : coefficients).
    "seuil_levier": 2,
}

# Il faut assez de départements pour estimer 4 coefficients et valider.
MINIMUM_DEPARTEMENTS = 10


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Capacité renouvelable, sites industriels, population et superficie par département.

    La capacité somme la puissance publiée des installations renouvelables
    rattachées au département ; une installation sans puissance publiée est
    comptée à part. La population est celle du dernier millésime publié. Un
    comptage vaut NULL quand la couche qui le fournit n'a aucune donnée
    publiée : une source absente n'est pas une absence d'installations.
    """
    with conn.cursor() as cur:
        cur.execute(
            """
            WITH publiees AS (
                SELECT array_agg(DISTINCT layer) AS couches FROM published_infrastructures
            ),
            renouvelables AS (
                SELECT departement,
                    CASE WHEN jsonb_typeof(attributes -> 'puissance_mw') = 'number'
                         THEN (attributes ->> 'puissance_mw')::double precision END AS mw
                FROM published_infrastructures
                WHERE layer = 'production-installations' AND subcategory = ANY (%(filieres)s)
                  AND departement IS NOT NULL
            ),
            capacites AS (
                SELECT departement, coalesce(sum(mw), 0) AS mw, count(*) AS installations,
                    count(*) FILTER (WHERE mw IS NULL) AS sans_puissance
                FROM renouvelables GROUP BY departement
            ),
            industrie AS (
                SELECT departement, count(*) AS sites
                FROM published_infrastructures
                WHERE layer = 'industrie-sites' AND departement IS NOT NULL
                GROUP BY departement
            ),
            population AS (
                SELECT DISTINCT ON (territory) territory, period, value
                FROM published_series_points
                WHERE series = 'population' AND key = ''
                ORDER BY territory, period DESC
            )
            SELECT d.code, d.superficie_km2, p.value, p.period,
                CASE WHEN 'production-installations' = ANY (pu.couches)
                     THEN coalesce(c.mw, 0) END,
                CASE WHEN 'production-installations' = ANY (pu.couches)
                     THEN coalesce(c.installations, 0) END,
                CASE WHEN 'production-installations' = ANY (pu.couches)
                     THEN coalesce(c.sans_puissance, 0) END,
                CASE WHEN 'industrie-sites' = ANY (pu.couches) THEN coalesce(i.sites, 0) END
            FROM departements_superficies d
            CROSS JOIN publiees pu
            LEFT JOIN capacites c ON c.departement = d.code
            LEFT JOIN industrie i ON i.departement = d.code
            LEFT JOIN population p ON p.territory = d.code
            ORDER BY d.code
            """,
            {"filieres": list(RENOUVELABLES)},
        )
        donnees = pd.DataFrame(cur.fetchall(), columns=list(LUES))
    numeriques = [c for c in LUES if c not in ("departement", "annee_population")]
    donnees[numeriques] = donnees[numeriques].astype("float64")
    return donnees


def preparer(donnees: pd.DataFrame) -> pd.DataFrame:
    """Une ligne par département exploitable : valeurs brutes, variables, cible.

    Densités : habitants par km², sites industriels pour 1 000 km². Les
    variables passent au logarithme (superficie et densité de population,
    toujours positives) ou à ``log(1 + x)`` (densité industrielle et
    capacité, souvent nulles) : leurs distributions sont très asymétriques et
    les effets attendus multiplicatifs. Un département sans superficie ou
    sans population publiée est écarté ; une source entièrement absente
    (capacités, sites industriels ou population) rend l'analyse impossible.
    """
    for colonne, source in (
        ("capacite_mw", "installations de production"),
        ("industrie", "sites industriels"),
        ("population", "population INSEE"),
    ):
        if donnees[colonne].isna().all():
            raise ValueError(f"regression : aucune donnée publiée ({source})")
    connus = donnees[(donnees["superficie_km2"] > 0) & (donnees["population"] > 0)].set_index(
        "departement"
    )
    connus = connus.dropna(subset=["capacite_mw", "industrie"]).sort_index()
    if len(connus) < MINIMUM_DEPARTEMENTS:
        raise ValueError(
            f"regression : {len(connus)} département(s) exploitable(s), "
            f"il en faut {MINIMUM_DEPARTEMENTS}"
        )
    sortie = connus.copy()
    sortie["densite_population"] = connus["population"] / connus["superficie_km2"]
    sortie["industrie_densite"] = connus["industrie"] / connus["superficie_km2"] * 1000
    sortie["log_superficie"] = np.log(connus["superficie_km2"])
    sortie["log_densite_population"] = np.log(sortie["densite_population"])
    sortie["log_industrie_densite"] = np.log1p(sortie["industrie_densite"])
    sortie["cible"] = np.log1p(connus["capacite_mw"])
    constantes = [v for v in VARIABLES if not sortie[v].std() > 0]
    if constantes or not sortie["cible"].std() > 0:
        raise ValueError(f"regression : variable constante ({constantes or ['capacité']})")
    return sortie


def standardiser(preparees: pd.DataFrame) -> pd.DataFrame:
    """Variables centrées et réduites : un coefficient = effet d'un écart-type."""
    x = preparees[list(VARIABLES)]
    return (x - x.mean()) / x.std(ddof=0)


def mco(preparees: pd.DataFrame) -> Any:
    """Moindres carrés ordinaires sur les variables standardisées, avec constante.

    Les intervalles et p-valeurs utilisent des erreurs-types robustes à
    l'hétéroscédasticité (HC3), prudentes sur un petit échantillon ; les
    coefficients sont ceux des moindres carrés ordinaires.
    """
    x = sm.add_constant(standardiser(preparees))
    return sm.OLS(preparees["cible"], x).fit(cov_type="HC3")


def vif(preparees: pd.DataFrame) -> pd.Series:
    """Facteur d'inflation de la variance de chaque variable (1 : aucune colinéarité)."""
    x = sm.add_constant(standardiser(preparees)).to_numpy()
    return pd.Series(
        [variance_inflation_factor(x, i + 1) for i in range(len(VARIABLES))],
        index=list(VARIABLES),
        name="vif",
    )


def diagnostics(ajuste: Any) -> dict[str, float]:
    """Tests sur les résidus du MCO.

    Breusch-Pagan : variance des résidus liée aux variables
    (hétéroscédasticité) si p est petite. Jarque-Bera : résidus non normaux
    si p est petite (les intervalles HC3 restent valables asymptotiquement).
    """
    _, bp_p, _, _ = het_breuschpagan(ajuste.resid, ajuste.model.exog)
    _, jb_p, asymetrie, aplatissement = jarque_bera(ajuste.resid)
    return {
        "n": int(ajuste.nobs),
        "r2": float(ajuste.rsquared),
        "r2_ajuste": float(ajuste.rsquared_adj),
        "breusch_pagan_p": float(bp_p),
        "jarque_bera_p": float(jb_p),
        "asymetrie": float(asymetrie),
        "aplatissement": float(aplatissement),
    }


def influence(ajuste: Any, seuil_cook: float, seuil_levier: float) -> pd.DataFrame:
    """Levier, distance de Cook et résidu studentisé de chaque département.

    Influent : distance de Cook au-dessus de ``seuil_cook / n`` (règle
    usuelle 4 / n). Levier élevé : au-dessus de ``seuil_levier * p / n``.
    Le résidu studentisé (externe) est le résidu rapporté à son écart-type
    estimé sans le département : au-delà de ±2, il est inhabituel.
    """
    mesures = ajuste.get_influence()
    n, p = ajuste.model.exog.shape
    return pd.DataFrame(
        {
            "levier": mesures.hat_matrix_diag,
            "distance_cook": mesures.cooks_distance[0],
            "residu_studentise": mesures.resid_studentized_external,
            "influent": mesures.cooks_distance[0] > seuil_cook / n,
            "levier_eleve": mesures.hat_matrix_diag > seuil_levier * p / n,
        },
        index=ajuste.model.data.row_labels,
    )


def grilles(
    ridge_log10_alpha: list[float], lasso_log10_alpha: list[float], alphas_par_grille: int
) -> tuple[np.ndarray, np.ndarray]:
    """Grilles de pénalités de Ridge et de Lasso."""
    return (
        np.logspace(*ridge_log10_alpha, alphas_par_grille),
        np.logspace(*lasso_log10_alpha, alphas_par_grille),
    )


def modeles(
    alphas_ridge: np.ndarray, alphas_lasso: np.ndarray, plis: int, graine: int
) -> dict[str, Any]:
    """Les modèles comparés, standardisation comprise.

    La standardisation est apprise sur les seules données d'entraînement
    (pipeline), et la pénalité de Ridge et de Lasso choisie sur ces seules
    données : l'évaluation reste honnête (validation croisée imbriquée).
    Ridge choisit sa pénalité par validation croisée « un contre tous »
    (calcul exact et rapide), Lasso par ``plis`` plis internes. « moyenne »
    prédit la moyenne d'entraînement : c'est la référence qu'un modèle doit
    battre.
    """
    interne = KFold(n_splits=plis, shuffle=True, random_state=graine)
    return {
        "moyenne": DummyRegressor(strategy="mean"),
        "mco": make_pipeline(StandardScaler(), LinearRegression()),
        "ridge": make_pipeline(StandardScaler(), RidgeCV(alphas=alphas_ridge)),
        "lasso": make_pipeline(
            StandardScaler(), LassoCV(alphas=alphas_lasso, cv=interne, max_iter=100_000)
        ),
    }


def validation_croisee(
    preparees: pd.DataFrame, candidats: dict[str, Any], plis: int, repetitions: int, graine: int
) -> pd.DataFrame:
    """R² et RMSE hors échantillon de chaque modèle, sur l'échelle de la cible.

    Pour chaque répétition, chaque département est prédit par un modèle
    ajusté sans lui (``plis`` plis) ; R² et RMSE sont calculés sur ces
    prédictions, puis moyennés sur les répétitions (écart-type entre
    répétitions en contrôle). Tous les modèles voient les mêmes découpages.
    """
    x = preparees[list(VARIABLES)].to_numpy()
    y = preparees["cible"].to_numpy()
    scores: dict[str, list[tuple[float, float]]] = {nom: [] for nom in candidats}
    for r in range(repetitions):
        decoupage = KFold(n_splits=plis, shuffle=True, random_state=graine + r)
        predites = {nom: np.empty_like(y) for nom in candidats}
        for entrainement, test in decoupage.split(x):
            for nom, modele in candidats.items():
                ajuste = clone(modele).fit(x[entrainement], y[entrainement])
                predites[nom][test] = ajuste.predict(x[test])
        for nom, prediction in predites.items():
            erreur = y - prediction
            r2 = 1 - (erreur**2).sum() / ((y - y.mean()) ** 2).sum()
            scores[nom].append((r2, float(np.sqrt((erreur**2).mean()))))
    lignes = []
    for nom, valeurs in scores.items():
        r2, rmse = np.array(valeurs).T
        lignes.append(
            {
                "modele": nom,
                "r2_cv": r2.mean(),
                "r2_cv_ecart_type": r2.std(),
                "rmse_cv": rmse.mean(),
                "rmse_cv_ecart_type": rmse.std(),
            }
        )
    return pd.DataFrame(lignes).set_index("modele")


def coefficients(preparees: pd.DataFrame, candidats: dict[str, Any]) -> pd.DataFrame:
    """Coefficients standardisés et pénalité de chaque modèle, ajusté sur tous les départements."""
    x = preparees[list(VARIABLES)].to_numpy()
    y = preparees["cible"].to_numpy()
    lignes = {}
    for nom, modele in candidats.items():
        if nom == "moyenne":
            continue
        estimateur = clone(modele).fit(x, y)[-1]
        lignes[nom] = {
            **dict(zip(VARIABLES, estimateur.coef_, strict=True)),
            "constante": estimateur.intercept_,
            "alpha": getattr(estimateur, "alpha_", np.nan),
        }
    return pd.DataFrame(lignes).T


def _arrondi(valeur: float) -> float | None:
    """Une valeur JSON lisible : 6 chiffres significatifs, NaN en null."""
    return None if pd.isna(valeur) else float(f"{valeur:.6g}")


def resume(
    ajuste: Any, facteurs: pd.Series, scores: pd.DataFrame, coefs: pd.DataFrame
) -> list[dict[str, Any]]:
    """Résumé des modèles, identique pour chaque département (colonne ``modeles``)."""
    intervalles = ajuste.conf_int()
    sortie = []
    for nom, score in scores.iterrows():
        entree: dict[str, Any] = {
            "modele": nom,
            "r2_cv": _arrondi(score["r2_cv"]),
            "rmse_cv": _arrondi(score["rmse_cv"]),
        }
        if nom in coefs.index:
            entree["alpha"] = _arrondi(coefs.loc[nom, "alpha"])
            entree["constante"] = _arrondi(coefs.loc[nom, "constante"])
            entree["coefficients"] = {v: _arrondi(coefs.loc[nom, v]) for v in VARIABLES}
        if nom == "mco":
            entree["intervalles95"] = {
                v: [_arrondi(intervalles.loc[v, 0]), _arrondi(intervalles.loc[v, 1])]
                for v in VARIABLES
            }
            entree["p_valeurs"] = {v: _arrondi(ajuste.pvalues[v]) for v in VARIABLES}
            entree["vif"] = {v: _arrondi(facteurs[v]) for v in VARIABLES}
            entree["diagnostics"] = {
                k: v if isinstance(v, int) else _arrondi(v) for k, v in diagnostics(ajuste).items()
            }
        sortie.append(entree)
    return sortie


@dataclass(frozen=True)
class Regression:
    """Tout ce que calcule l'analyse, pour la table et pour le notebook."""

    preparees: pd.DataFrame
    ajuste: Any
    vif: pd.Series
    influence: pd.DataFrame
    scores: pd.DataFrame
    coefficients: pd.DataFrame


def ajuster(
    donnees: pd.DataFrame,
    *,
    graine: int,
    plis: int,
    repetitions: int,
    ridge_log10_alpha: list[float],
    lasso_log10_alpha: list[float],
    alphas_par_grille: int,
    seuil_cook: float,
    seuil_levier: float,
) -> Regression:
    """Prépare les données, ajuste et compare les modèles, mesure l'influence."""
    preparees = preparer(donnees)
    ajuste = mco(preparees)
    plis = min(plis, len(preparees))
    candidats = modeles(
        *grilles(ridge_log10_alpha, lasso_log10_alpha, alphas_par_grille), plis, graine
    )
    return Regression(
        preparees=preparees,
        ajuste=ajuste,
        vif=vif(preparees),
        influence=influence(ajuste, seuil_cook, seuil_levier),
        scores=validation_croisee(preparees, candidats, plis, repetitions, graine),
        coefficients=coefficients(preparees, candidats),
    )


def regression(donnees: pd.DataFrame, **parametres: Any) -> pd.DataFrame:
    """Une ligne par département : valeurs, prédiction, résidu et influence.

    Le résidu est celui du MCO, sur l'échelle de la cible (``log(1 + MW)``) :
    +0,7 signifie une capacité (plus 1 MW) environ deux fois supérieure à ce
    qu'attend le modèle pour un département de mêmes caractéristiques.
    La capacité attendue en MW est bornée à 0 : une prédiction sous 0 sur
    l'échelle log (départements très denses, Paris) ne correspond à aucune
    capacité, et le résidu reste celui de l'échelle log (positif pour une
    capacité nulle prédite « en dessous de rien »).
    """
    r = ajuster(donnees, **parametres)
    p = r.preparees
    predite = r.ajuste.fittedvalues
    resultat = pd.DataFrame(index=p.index)
    for colonne in (
        "capacite_mw",
        "installations",
        "installations_sans_puissance",
        "population",
        "annee_population",
        "superficie_km2",
        "densite_population",
        "industrie_densite",
    ):
        resultat[colonne] = p[colonne]
    for colonne in ("installations", "installations_sans_puissance", "population"):
        resultat[colonne] = resultat[colonne].round().astype("int64")
    resultat["capacite_predite_mw"] = np.expm1(predite).clip(lower=0)
    resultat["residu"] = r.ajuste.resid
    resultat = resultat.join(r.influence[["residu_studentise", "levier", "distance_cook"]])
    resultat["influent"] = r.influence["influent"]
    resultat["r2_ajuste"] = r.ajuste.rsquared_adj
    resultat["r2_validation"] = r.scores.loc["mco", "r2_cv"]
    modeles_json = resume(r.ajuste, r.vif, r.scores, r.coefficients)
    resultat["modeles"] = [Jsonb(modeles_json) for _ in range(len(resultat))]
    return resultat.reset_index().loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="regression",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=regression,
    parametres=PARAMETRES,
)
