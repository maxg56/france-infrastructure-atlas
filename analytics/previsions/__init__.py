"""Tendance et prévision des séries annuelles (production, consommation, parc installé).

Pour chaque série publiée, par territoire et par composante (filière), les
modèles candidats sont comparés en walk-forward (ajustement sur les années
passées, prévision de l'année suivante) ; le meilleur n'est retenu comme
prévision que s'il bat nettement la baseline (dernière valeur reconduite).
Résultats : ``analytics.analytics_previsions``. Méthode : ``methode.ipynb``.
"""

from collections.abc import Iterator

import numpy as np
import pandas as pd
import psycopg
from psycopg.types.json import Jsonb

from previsions.modeles import MODELES, NAIF, PAR_NOM, Modele, prevoir
from socle import Analyse

VERSION = "1"
ENTREE = ("series", "territory", "period", "key", "value")
COLONNES = (
    "serie",
    "territoire",
    "cle",
    "points",
    "premiere_annee",
    "derniere_annee",
    "statut",
    "modele",
    "plis",
    "mae",
    "rmse",
    "mape",
    "mae_baseline",
    "modeles",
    "projection",
)
# Années prévues après la dernière année publiée.
HORIZON = 3
# Années prévues en backtest au minimum pour juger un modèle.
PLIS_MINIMUM = 3
# Baisse relative de la MAE exigée face à la baseline : sur quelques plis, un
# écart plus faible ne se distingue pas du hasard.
GAIN_MINIMAL = 0.1
NIVEAUX = (0.8, 0.95)

PREVISION = "prevision"
REPLI = "repli_baseline"
INSUFFISANT = "donnees_insuffisantes"


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Points publiés de toutes les séries."""
    with conn.cursor() as cur:
        cur.execute(f"SELECT {', '.join(ENTREE)} FROM published_series_points")
        return pd.DataFrame(cur.fetchall(), columns=list(ENTREE))


def composantes(points: pd.DataFrame) -> Iterator[tuple[str, str, str, pd.Series]]:
    """Chaque série à prévoir : (série, territoire, clé, valeurs indexées par année).

    La clé ``""`` est la valeur que trace le dashboard : la somme des
    composantes publiées de l'année (ou la valeur unique d'une série sans
    ventilation). Chaque filière est aussi prévue seule. Seules les périodes
    annuelles (« AAAA ») sont retenues.
    """
    annuels = points[points["period"].str.fullmatch(r"\d{4}")].assign(
        annee=lambda p: p["period"].astype(int)
    )
    for (serie, territoire), groupe in annuels.groupby(["series", "territory"], sort=True):
        total = groupe.groupby("annee")["value"].sum().sort_index()
        yield serie, territoire, "", total
        for cle, part in groupe.groupby("key", sort=True):
            if cle != "":
                yield serie, territoire, cle, part.set_index("annee")["value"].sort_index()


def candidats(annees: np.ndarray, plis_minimum: int) -> list[Modele]:
    """Modèles assez simples pour la longueur de la série (baseline comprise).

    Un modèle n'est candidat que s'il peut être jugé sur ``plis_minimum``
    années au moins ; Holt et ARIMA exigent en plus des années consécutives.
    """
    consecutives = bool(np.all(np.diff(annees) == 1))
    return [
        m
        for m in MODELES
        if len(annees) - m.minimum >= plis_minimum and (consecutives or not m.consecutif)
    ]


def scores(
    reel: np.ndarray, prevu: np.ndarray, bornes: dict[float, tuple[np.ndarray, np.ndarray]]
) -> dict:
    """MAE, RMSE, MAPE (fraction ; absente si une valeur réelle est nulle) et couverture."""
    erreurs = prevu - reel
    resultat = {
        "mae": float(np.mean(np.abs(erreurs))),
        "rmse": float(np.sqrt(np.mean(erreurs**2))),
        "mape": float(np.mean(np.abs(erreurs) / np.abs(reel))) if np.all(reel != 0) else None,
    }
    for niveau, (bas, haut) in bornes.items():
        resultat[f"couverture{round(niveau * 100)}"] = float(
            np.mean((reel >= bas) & (reel <= haut))
        )
    return resultat


def backtester(
    modeles: list[Modele], annees: np.ndarray, valeurs: np.ndarray
) -> tuple[int, dict[str, dict]]:
    """Walk-forward : chaque année à partir de la première jugeable est prévue
    par chaque modèle ajusté sur les seules années précédentes.

    Tous les modèles sont jugés sur les mêmes années (celles que le plus
    exigeant permet) ; un modèle qui échoue sur un pli est écarté.
    Renvoie le nombre de plis et les scores par modèle.
    """
    debut = max(m.minimum for m in modeles)
    reel = valeurs[debut:]
    resultats = {}
    for modele in modeles:
        prevu, bornes = [], {n: ([], []) for n in NIVEAUX}
        try:
            for i in range(debut, len(annees)):
                p = prevoir(modele, annees[:i], valeurs[:i], annees[i : i + 1], NIVEAUX)
                prevu.append(p.centre[0])
                for n in NIVEAUX:
                    bornes[n][0].append(p.bornes[n][0][0])
                    bornes[n][1].append(p.bornes[n][1][0])
        except (ValueError, np.linalg.LinAlgError):
            continue
        resultats[modele.nom] = scores(
            reel, np.array(prevu), {n: (np.array(b), np.array(h)) for n, (b, h) in bornes.items()}
        )
    return len(reel), resultats


def selectionner(resultats: dict[str, dict], gain_minimal: float) -> str:
    """Modèle retenu : la baseline, sauf si un modèle fait nettement mieux qu'elle.

    Un modèle bat la baseline si sa MAE est inférieure d'au moins
    ``gain_minimal`` (relatif) à la sienne. Parmi ceux-là est retenu le plus
    simple (ordre de ``MODELES``) dont la MAE ne dépasse pas la meilleure de
    plus de ``gain_minimal`` : sur quelques plis, un écart plus faible ne
    départage pas deux modèles.
    """
    seuil = (1 - gain_minimal) * resultats[NAIF]["mae"]
    battants = [
        m.nom
        for m in MODELES
        if m.nom != NAIF and m.nom in resultats and resultats[m.nom]["mae"] < seuil
    ]
    if not battants:
        return NAIF
    meilleure = min(resultats[nom]["mae"] for nom in battants)
    return next(nom for nom in battants if resultats[nom]["mae"] <= (1 + gain_minimal) * meilleure)


def projection(modele: Modele, annees: np.ndarray, valeurs: np.ndarray, horizon: int) -> list:
    """Prévision des ``horizon`` années suivant la dernière, ajustée sur toute la série."""
    cibles = np.arange(annees[-1] + 1, annees[-1] + 1 + horizon)
    p = prevoir(modele, annees, valeurs, cibles, NIVEAUX)
    return [
        {
            "annee": int(annee),
            "valeur": round(float(p.centre[k]), 2),
            **{
                f"{borne}{round(n * 100)}": round(float(p.bornes[n][j][k]), 2)
                for n in NIVEAUX
                for j, borne in enumerate(("bas", "haut"))
            },
        }
        for k, annee in enumerate(cibles)
    ]


def _arrondi(valeur: float | None, chiffres: int) -> float | None:
    return None if valeur is None else round(valeur, chiffres)


def prevoir_serie(valeurs: pd.Series, horizon: int, plis_minimum: int, gain_minimal: float) -> dict:
    """Sélection du modèle et prévision d'une série indexée par année."""
    annees = valeurs.index.to_numpy(dtype=int)
    y = valeurs.to_numpy(dtype=float)
    ligne = {
        "points": len(y),
        "premiere_annee": int(annees[0]),
        "derniere_annee": int(annees[-1]),
        "statut": INSUFFISANT,
        "modele": None,
        "plis": 0,
        "mae": None,
        "rmse": None,
        "mape": None,
        "mae_baseline": None,
        "modeles": [],
        "projection": [],
    }
    modeles = candidats(annees, plis_minimum)
    if not modeles:
        return ligne
    plis, resultats = backtester(modeles, annees, y)
    if NAIF not in resultats:
        return ligne
    retenu = selectionner(resultats, gain_minimal)
    choisi = resultats[retenu]
    ligne.update(
        statut=PREVISION if retenu != NAIF else REPLI,
        modele=retenu,
        plis=plis,
        mae=_arrondi(choisi["mae"], 2),
        rmse=_arrondi(choisi["rmse"], 2),
        mape=_arrondi(choisi["mape"], 4),
        mae_baseline=_arrondi(resultats[NAIF]["mae"], 2),
        modeles=[
            {
                "modele": nom,
                **{k: _arrondi(v, 2 if k in ("mae", "rmse") else 4) for k, v in s.items()},
            }
            for nom, s in resultats.items()
        ],
        projection=projection(PAR_NOM[retenu], annees, y, horizon),
    )
    return ligne


def prevoir_series(
    points: pd.DataFrame,
    horizon: int = HORIZON,
    plis_minimum: int = PLIS_MINIMUM,
    gain_minimal: float = GAIN_MINIMAL,
) -> pd.DataFrame:
    """Une ligne par série, territoire et composante (calcul pur)."""
    lignes = [
        {
            "serie": serie,
            "territoire": territoire,
            "cle": cle,
            **prevoir_serie(valeurs, horizon, plis_minimum, gain_minimal),
        }
        for serie, territoire, cle, valeurs in composantes(points)
    ]
    return pd.DataFrame(lignes, columns=list(COLONNES))


def calculer(points: pd.DataFrame, **parametres) -> pd.DataFrame:
    """Résultat prêt pour la table : les colonnes JSON sont passées en ``jsonb``."""
    resultat = prevoir_series(points, **parametres)
    for colonne in ("modeles", "projection"):
        resultat[colonne] = resultat[colonne].map(Jsonb)
    return resultat


ANALYSE = Analyse(
    nom="previsions",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=calculer,
    parametres={"horizon": HORIZON, "plis_minimum": PLIS_MINIMUM, "gain_minimal": GAIN_MINIMAL},
)
