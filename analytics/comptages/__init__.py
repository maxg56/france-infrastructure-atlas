"""Analyse « hello world » : nombre d'Infrastructures publiées par couche et par département.

Elle sert de modèle aux autres analyses : lecture des données publiées,
calcul pur testé sur un jeu figé, écriture dans
``analytics.analytics_comptages``. Méthode : ``methode.ipynb``.
"""

import pandas as pd
import psycopg

from socle import Analyse

VERSION = "1"
CLES = ("layer", "region", "departement")
COLONNES = (*CLES, "count")


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Couche et territoire de chaque Infrastructure publiée."""
    with conn.cursor() as cur:
        cur.execute("SELECT layer, region, departement FROM published_infrastructures")
        return pd.DataFrame(cur.fetchall(), columns=list(CLES))


def compter(infrastructures: pd.DataFrame) -> pd.DataFrame:
    """Nombre d'objets par couche, région et département.

    Un objet sans territoire (hors France métropolitaine) est compté à part,
    avec une région et un département manquants, jamais écarté.
    """
    return (
        infrastructures.groupby(list(CLES), dropna=False, sort=True)
        .size()
        .reset_index(name="count")
    )


ANALYSE = Analyse(
    nom="comptages",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=compter,
)
