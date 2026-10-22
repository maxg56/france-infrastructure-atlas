"""Analyses disponibles en ligne de commande."""

import importlib

from socle.analyse import Analyse

# Chaque nom est un module de analytics/ qui expose ANALYSE.
ANALYSES = (
    "comptages",
    "previsions",
    "qualite_imports",
    "qualite_aberrations",
    "qualite_completude",
    "typologie",
    "accessibilite",
    "regroupements",
    "autocorrelation",
    "regression",
)


def charger(nom: str) -> Analyse:
    """L'analyse déclarée par le module ``nom`` ; KeyError si elle est inconnue."""
    if nom not in ANALYSES:
        raise KeyError(nom)
    analyse = importlib.import_module(nom).ANALYSE
    if analyse.nom != nom:
        raise ValueError(f"le module {nom} déclare l'analyse {analyse.nom}")
    return analyse
