"""Complétude des Infrastructures publiées, par source, couche et attribut.

Pour chaque source et couche, la part des objets qui renseignent chaque
attribut public, la sous-catégorie et le département, et un score de
complétude de la source : la moyenne de ces parts. Résultats dans
``analytics.analytics_qualite_completude``. Méthode : ``methode.ipynb``.
"""

import pandas as pd
import psycopg

from socle import Analyse

VERSION = "1"
CLES = ("dataset_id", "layer")
OBJETS = (*CLES, "subcategory", "departement", "attributs")
COLONNES = (*CLES, "attribut", "objets", "renseignes", "completude", "score_source")


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Les champs renseignés de chaque Infrastructure publiée.

    Le pipeline ne stocke pas un attribut absent (ni valeur nulle ni chaîne
    vide) : ses clés sont exactement les attributs renseignés.
    """
    with conn.cursor() as cur:
        cur.execute(
            """
            SELECT dataset_id, layer, subcategory IS NOT NULL, departement IS NOT NULL,
                   ARRAY(SELECT jsonb_object_keys(attributes) ORDER BY 1)
            FROM published_infrastructures
            """
        )
        return pd.DataFrame(cur.fetchall(), columns=list(OBJETS))


def mesurer(objets: pd.DataFrame) -> pd.DataFrame:
    """Part des objets de chaque source et couche qui renseignent chaque champ.

    Les champs évalués sont ceux qu'au moins un objet de la source et de la
    couche renseigne : un attribut que la source ne fournit jamais n'abaisse
    pas son score (il n'est pas mesurable sans la liste blanche de la source).
    """
    champs = pd.concat(
        [
            objets.loc[objets["subcategory"], list(CLES)].assign(attribut="subcategory"),
            objets.loc[objets["departement"], list(CLES)].assign(attribut="departement"),
            objets.loc[:, [*CLES, "attributs"]]
            .explode("attributs")
            .dropna(subset=["attributs"])
            .rename(columns={"attributs": "attribut"}),
        ],
        ignore_index=True,
    )
    effectifs = objets.groupby(list(CLES)).size().rename("objets")
    resultat = (
        champs.groupby([*CLES, "attribut"], sort=True)
        .size()
        .rename("renseignes")
        .reset_index()
        .join(effectifs, on=list(CLES))
    )
    resultat["completude"] = resultat["renseignes"] / resultat["objets"]
    resultat["score_source"] = resultat.groupby(list(CLES))["completude"].transform("mean")
    return resultat.loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="qualite_completude",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=mesurer,
)
