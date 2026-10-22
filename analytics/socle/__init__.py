"""Socle commun des analyses de l'atlas.

Une analyse lit les données publiées (rôle en lecture seule), calcule un
tableau de résultats et l'écrit dans sa table ``analytics.analytics_<nom>``,
avec les métadonnées de l'exécution dans ``analytics.analytics_runs``.
L'API sert le dernier calcul sur ``GET /api/v1/analytics/<nom>``.
"""

from socle.analyse import Analyse
from socle.base import connexion, executer

__all__ = ["Analyse", "connexion", "executer"]
