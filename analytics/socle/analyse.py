"""Déclaration d'une analyse."""

from collections.abc import Callable, Mapping
from dataclasses import dataclass, field
from typing import Any

import pandas as pd
import psycopg


@dataclass(frozen=True)
class Analyse:
    """Ce que le socle doit savoir d'une analyse pour l'exécuter.

    ``lire`` interroge la base (vues ``published_*`` et ``communes``
    seulement) ; ``calculer`` est une fonction pure, testée sur des jeux
    figés, qui reçoit les données lues et les ``parametres``.
    """

    # Identifiant : table analytics.analytics_<nom>, route /api/v1/analytics/<nom>.
    nom: str
    # Version de la méthode : à incrémenter quand le calcul change.
    version: str
    # Colonnes de la table de résultats, hors run_id, dans l'ordre de la table.
    colonnes: tuple[str, ...]
    lire: Callable[[psycopg.Connection], pd.DataFrame]
    calculer: Callable[..., pd.DataFrame]
    parametres: Mapping[str, Any] = field(default_factory=dict)

    @property
    def table(self) -> str:
        return f"analytics_{self.nom}"
