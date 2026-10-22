"""Cartes de contrôle des imports : dérives de volume, de taux de rejet et de réparation.

Chaque source a trois séries, un point par import réussi : le volume importé,
le taux de rejet et le taux de réparation des géométries. Chaque série a une
carte de contrôle des valeurs individuelles (limites à 3 sigma, sigma estimé
par l'étendue mobile) et des règles de détection de dérive de type Western
Electric ; la règle actuelle du pipeline (« baisse de plus de 50 % ») est
calculée en regard. Résultats dans ``analytics.analytics_qualite_imports``.
Méthode et choix des seuils : ``methode.ipynb``.
"""

from dataclasses import dataclass

import numpy as np
import pandas as pd
import psycopg
from scipy import stats

from socle import Analyse

VERSION = "1"
INDICATEURS = ("volume", "taux_rejet", "taux_reparation")
COLONNES = (
    "dataset_id",
    "indicateur",
    "debut",
    "job_id",
    "valeur",
    "moyenne_mobile",
    "centre",
    "sigma",
    "sigma_bas",
    "sigma_haut",
    "limite_basse",
    "limite_haute",
    "points_reference",
    "regles",
    "regle_actuelle",
)
JOBS = ("job_id", "dataset_id", "debut", "imported", "rejected", "repaired")

# d2 pour une étendue mobile de deux points : sigma = étendue mobile moyenne / d2.
D2 = 1.128
# Degrés de liberté équivalents d'un sigma estimé par l'étendue mobile moyenne
# sur n points : environ 0,62 (n - 1) (Wheeler).
DDL_ETENDUE_MOBILE = 0.62

PARAMETRES = {
    # Points (les premiers imports) qui estiment le centre et sigma.
    "reference": 20,
    # En dessous, pas de limites : l'historique est trop court.
    "minimum": 5,
    # Fenêtre de la moyenne mobile.
    "fenetre": 3,
    # Règle actuelle du pipeline (ingestion.DefaultMaxDrop).
    "baisse_max": 0.5,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Compteurs des imports réussis des Datasets validés."""
    with conn.cursor() as cur:
        cur.execute(
            """
            SELECT id, dataset_id, started_at, imported, rejected, repaired
            FROM published_import_jobs
            ORDER BY dataset_id, started_at, id
            """
        )
        return pd.DataFrame(cur.fetchall(), columns=list(JOBS))


def indicateurs(jobs: pd.DataFrame) -> pd.DataFrame:
    """Une ligne par import et par indicateur défini.

    Taux de rejet : rejetés / (importés + rejetés), les objets écartés
    volontairement par la source (« skipped ») n'en font pas partie. Taux de
    réparation : géométries réparées / importés. Un taux sans dénominateur
    n'est pas défini : le point est absent de sa série, pas nul.
    """
    importes = jobs["imported"].astype(float)
    rejetes = jobs["rejected"].astype(float)
    soumis = importes + rejetes
    valeurs = {
        "volume": importes,
        "taux_rejet": rejetes.div(soumis.where(soumis > 0)),
        "taux_reparation": jobs["repaired"].astype(float).div(importes.where(importes > 0)),
    }
    parties = [
        jobs.loc[:, ["dataset_id", "debut", "job_id"]].assign(indicateur=nom, valeur=serie)
        for nom, serie in valeurs.items()
    ]
    return (
        pd.concat(parties, ignore_index=True)
        .dropna(subset=["valeur"])
        .sort_values(["dataset_id", "indicateur", "debut", "job_id"], ignore_index=True)
    )


@dataclass(frozen=True)
class Limites:
    """Limites d'une carte de contrôle et leur incertitude."""

    centre: float
    sigma: float
    # Intervalle de confiance à 95 % de sigma.
    sigma_bas: float
    sigma_haut: float
    points: int

    @property
    def basse(self) -> float:
        return self.centre - 3 * self.sigma

    @property
    def haute(self) -> float:
        return self.centre + 3 * self.sigma


def limites(valeurs: np.ndarray, reference: int, minimum: int) -> Limites | None:
    """Centre et sigma estimés sur les ``reference`` premiers points.

    Sigma vient de l'étendue mobile moyenne (écarts entre imports successifs)
    plutôt que de l'écart-type : un changement de niveau dans la période de
    référence ne gonfle qu'une étendue, pas toutes. ``None`` sous ``minimum``
    points.
    """
    base = valeurs[:reference]
    n = len(base)
    if n < max(minimum, 2):
        return None
    sigma = float(np.mean(np.abs(np.diff(base)))) / D2
    ddl = DDL_ETENDUE_MOBILE * (n - 1)
    return Limites(
        centre=float(np.mean(base)),
        sigma=sigma,
        sigma_bas=sigma * float(np.sqrt(ddl / stats.chi2.ppf(0.975, ddl))),
        sigma_haut=sigma * float(np.sqrt(ddl / stats.chi2.ppf(0.025, ddl))),
        points=n,
    )


def _ecarts_reduits(valeurs: np.ndarray, centre: float, sigma: float) -> np.ndarray:
    """Écarts au centre en nombre de sigma ; infinis si sigma est nul, NaN conservés."""
    ecart = valeurs - centre
    with np.errstate(divide="ignore", invalid="ignore"):
        return np.where(ecart == 0, 0.0, ecart / sigma)


def _au_moins(au_dela: np.ndarray, i: int, parmi: int, combien: int) -> bool:
    """Le point i et au moins ``combien`` des ``parmi`` derniers points sont au-delà."""
    if i + 1 < parmi or not au_dela[i]:
        return False
    return int(au_dela[i + 1 - parmi : i + 1].sum()) >= combien


def regles(valeurs: np.ndarray, lim: Limites, fenetre: int) -> list[list[str]]:
    """Règles de dérive déclenchées par chaque point.

    - ``1`` : un point au-delà de 3 sigma ;
    - ``2`` : 2 points sur 3 consécutifs au-delà de 2 sigma, du même côté ;
    - ``3`` : 4 points sur 5 consécutifs au-delà de 1 sigma, du même côté ;
    - ``4`` : 8 points consécutifs du même côté du centre ;
    - ``mm`` : moyenne mobile des ``fenetre`` derniers points au-delà de
      3 sigma / racine(fenetre).

    Une règle est attribuée au point qui la complète, et qui doit lui-même
    être au-delà de la zone. Avec un sigma nul (série constante pendant la
    référence), tout écart au centre est hors limites.
    """
    z = _ecarts_reduits(valeurs, lim.centre, lim.sigma)
    moyennes = pd.Series(valeurs).rolling(fenetre).mean().to_numpy()
    z_mm = _ecarts_reduits(moyennes, lim.centre, lim.sigma / np.sqrt(fenetre))
    resultat = []
    for i in range(len(valeurs)):
        declenchees = []
        if abs(z[i]) > 3:
            declenchees.append("1")
        for regle, parmi, combien, seuil in (("2", 3, 2, 2), ("3", 5, 4, 1)):
            if _au_moins(z > seuil, i, parmi, combien) or _au_moins(z < -seuil, i, parmi, combien):
                declenchees.append(regle)
        if _au_moins(z > 0, i, 8, 8) or _au_moins(z < 0, i, 8, 8):
            declenchees.append("4")
        if abs(z_mm[i]) > 3:
            declenchees.append("mm")
        resultat.append(declenchees)
    return resultat


def regle_actuelle(volumes: np.ndarray, baisse_max: float) -> list[bool]:
    """La règle du pipeline : moins de (1 - baisse_max) fois le volume de l'import précédent."""
    precedents = np.concatenate([[np.nan], volumes[:-1]])
    with np.errstate(invalid="ignore"):
        return list(volumes < precedents * (1 - baisse_max))


def carte(serie: pd.DataFrame, reference: int, minimum: int, fenetre: int) -> pd.DataFrame:
    """Carte de contrôle d'une série (un indicateur d'une source), triée par date."""
    valeurs = serie["valeur"].to_numpy(dtype=float)
    lim = limites(valeurs, reference, minimum)
    points = serie.assign(
        moyenne_mobile=serie["valeur"].rolling(fenetre).mean(),
        points_reference=lim.points if lim else min(len(valeurs), reference),
    )
    if lim is None:
        champs = ("centre", "sigma", "sigma_bas", "sigma_haut", "limite_basse", "limite_haute")
        return points.assign(**dict.fromkeys(champs, np.nan), regles=[[] for _ in valeurs])
    return points.assign(
        centre=lim.centre,
        sigma=lim.sigma,
        sigma_bas=lim.sigma_bas,
        sigma_haut=lim.sigma_haut,
        limite_basse=lim.basse,
        limite_haute=lim.haute,
        regles=regles(valeurs, lim, fenetre),
    )


def controler(
    jobs: pd.DataFrame,
    reference: int = PARAMETRES["reference"],
    minimum: int = PARAMETRES["minimum"],
    fenetre: int = PARAMETRES["fenetre"],
    baisse_max: float = PARAMETRES["baisse_max"],
) -> pd.DataFrame:
    """Cartes de contrôle de chaque indicateur de chaque source."""
    points = indicateurs(jobs)
    cartes = [
        carte(serie.reset_index(drop=True), reference, minimum, fenetre)
        for _, serie in points.groupby(["dataset_id", "indicateur"], sort=True)
    ]
    if not cartes:
        return pd.DataFrame(columns=list(COLONNES))
    resultat = pd.concat(cartes, ignore_index=True)
    volume = resultat["indicateur"] == "volume"
    resultat["regle_actuelle"] = pd.Series(pd.NA, index=resultat.index, dtype="boolean")
    for _, serie in resultat[volume].groupby("dataset_id"):
        resultat.loc[serie.index, "regle_actuelle"] = regle_actuelle(
            serie["valeur"].to_numpy(dtype=float), baisse_max
        )
    return resultat.loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="qualite_imports",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=controler,
    parametres=PARAMETRES,
)
