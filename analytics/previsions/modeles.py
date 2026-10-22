"""Modèles de prévision d'une série annuelle courte.

Chaque modèle s'ajuste sur des couples (année, valeur) triés par année et
prévoit des années futures, avec un intervalle de prédiction par niveau de
confiance. Les modèles restent volontairement simples : une série annuelle
publiée compte une ou deux dizaines de points.
"""

import warnings
from collections.abc import Callable, Sequence
from dataclasses import dataclass

import numpy as np
import pandas as pd
import statsmodels.api as sm
from scipy import stats
from statsmodels.tools.sm_exceptions import ConvergenceWarning, EstimationWarning, ValueWarning
from statsmodels.tsa.arima.model import ARIMA
from statsmodels.tsa.exponential_smoothing.ets import ETSModel


@dataclass(frozen=True)
class Prevision:
    """Valeurs prévues aux années demandées, et bornes par niveau (0,8 ; 0,95)."""

    centre: np.ndarray
    bornes: dict[float, tuple[np.ndarray, np.ndarray]]


# Ajuste sur (années, valeurs) et prévoit les années cibles, aux niveaux donnés.
Ajustement = Callable[[np.ndarray, np.ndarray, np.ndarray, Sequence[float]], Prevision]


@dataclass(frozen=True)
class Modele:
    nom: str
    libelle: str
    # Points nécessaires à un ajustement (et à l'estimation de sa variance).
    minimum: int
    # Le modèle suppose des années consécutives (pas de lacune).
    consecutif: bool
    ajuster: Ajustement


def _naif(annees: np.ndarray, valeurs: np.ndarray, cibles: np.ndarray, niveaux) -> Prevision:
    """Dernière valeur reconduite ; incertitude d'une marche aléatoire sans dérive.

    La variance d'un pas d'un an est estimée sur les différences observées,
    rapportées à leur écart en années (une lacune de deux ans compte double) :
    l'écart-type croît comme la racine de l'horizon.
    """
    ecarts = np.diff(annees)
    sigma = np.sqrt(np.mean(np.diff(valeurs) ** 2 / ecarts))
    horizon = cibles - annees[-1]
    centre = np.full(len(cibles), valeurs[-1], dtype=float)
    bornes = {}
    for niveau in niveaux:
        demi = stats.t.ppf(0.5 + niveau / 2, df=len(ecarts)) * sigma * np.sqrt(horizon)
        bornes[niveau] = (centre - demi, centre + demi)
    return Prevision(centre, bornes)


def _polynome(degre: int) -> Ajustement:
    """Moindres carrés sur un polynôme du temps ; intervalle de prédiction classique (loi t)."""

    def ajuster(annees, valeurs, cibles, niveaux) -> Prevision:
        # Années centrées : évite un conditionnement médiocre des puissances de 2020.
        origine = annees.mean()
        x = np.vander(annees - origine, degre + 1, increasing=True)
        resultat = sm.OLS(valeurs, x).fit()
        prediction = resultat.get_prediction(
            np.vander(cibles - origine, degre + 1, increasing=True)
        )
        bornes = {}
        for niveau in niveaux:
            intervalle = prediction.conf_int(obs=True, alpha=1 - niveau)
            bornes[niveau] = (intervalle[:, 0], intervalle[:, 1])
        return Prevision(np.asarray(prediction.predicted_mean), bornes)

    return ajuster


def _holt(annees, valeurs, cibles, niveaux) -> Prevision:
    """Lissage exponentiel de Holt (niveau et tendance additifs, erreur additive)."""
    serie = pd.Series(valeurs, dtype=float)
    resultat = ETSModel(serie, error="add", trend="add").fit(disp=False)
    pas = (cibles - annees[-1]).astype(int)
    prediction = resultat.get_prediction(start=len(serie), end=len(serie) + pas.max() - 1)
    bornes = {}
    for niveau in niveaux:
        cadre = prediction.summary_frame(alpha=1 - niveau)
        bornes[niveau] = (
            cadre["pi_lower"].to_numpy()[pas - 1],
            cadre["pi_upper"].to_numpy()[pas - 1],
        )
    return Prevision(prediction.predicted_mean.to_numpy()[pas - 1], bornes)


def _arima(annees, valeurs, cibles, niveaux) -> Prevision:
    """ARIMA(1,1,0) avec dérive : variations annuelles autocorrélées autour d'une pente."""
    resultat = ARIMA(valeurs.astype(float), order=(1, 1, 0), trend="t").fit()
    pas = (cibles - annees[-1]).astype(int)
    prediction = resultat.get_forecast(int(pas.max()))
    bornes = {}
    for niveau in niveaux:
        intervalle = prediction.conf_int(alpha=1 - niveau)
        bornes[niveau] = (intervalle[pas - 1, 0], intervalle[pas - 1, 1])
    return Prevision(np.asarray(prediction.predicted_mean)[pas - 1], bornes)


NAIF = "naif"

# Du plus simple au plus riche ; le premier est la baseline.
MODELES = (
    Modele(NAIF, "Dernière valeur reconduite", minimum=2, consecutif=False, ajuster=_naif),
    Modele("lineaire", "Régression linéaire sur le temps", 3, False, _polynome(1)),
    Modele("polynome2", "Polynôme de degré 2 du temps", 6, False, _polynome(2)),
    Modele("holt", "Lissage exponentiel de Holt", 8, True, _holt),
    Modele("arima", "ARIMA(1,1,0) avec dérive", 10, True, _arima),
)
PAR_NOM = {m.nom: m for m in MODELES}


def prevoir(
    modele: Modele, annees: np.ndarray, valeurs: np.ndarray, cibles: np.ndarray, niveaux
) -> Prevision:
    """Ajuste ``modele`` et prévoit les années ``cibles``.

    Les avertissements de statsmodels (convergence sur peu de points, index
    sans fréquence, paramètres de départ) sont tus : la qualité d'un modèle est jugée sur son
    backtest, pas sur ses diagnostics d'optimisation. Les quantités publiées
    sont positives : prévision et bornes sont ramenées à zéro au plus bas.
    """
    with warnings.catch_warnings():
        warnings.simplefilter("ignore", ConvergenceWarning)
        warnings.simplefilter("ignore", EstimationWarning)
        warnings.simplefilter("ignore", ValueWarning)
        warnings.simplefilter("ignore", RuntimeWarning)
        brute = modele.ajuster(annees, valeurs, cibles, niveaux)
    centre = np.clip(brute.centre, 0, None)
    bornes = {n: (np.clip(b, 0, None), np.clip(h, 0, None)) for n, (b, h) in brute.bornes.items()}
    if not np.all(np.isfinite(centre)) or not all(
        np.all(np.isfinite(b)) and np.all(np.isfinite(h)) for b, h in bornes.values()
    ):
        raise ValueError(f"{modele.nom} : prévision non finie")
    return Prevision(centre, bornes)
