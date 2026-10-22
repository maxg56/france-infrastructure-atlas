"""Accessibilité des communes : distance aux gares, aéroports et ports les plus proches.

Pour chaque commune (arrondissements municipaux compris), la vue
``communes_accessibilite`` donne la gare de voyageurs, l'aéroport et le port
de commerce publiés les plus proches de son centre, trouvés par plus proches
voisins indexés (opérateur ``<->`` de PostGIS) et mesurés sur l'ellipsoïde.
L'analyse en tire un score de 0 à 100 : chaque équipement compte pour 100 à
distance nulle et pour 0 au-delà de sa distance de référence, linéairement
entre les deux ; le score est la moyenne des équipements connus.

Ce sont des distances à vol d'oiseau depuis le centre de la commune, pas des
temps de trajet : ni le réseau routier, ni les dessertes, ni la taille des
équipements n'entrent dans le calcul. Méthode : ``methode.ipynb``.
"""

from dataclasses import dataclass

import numpy as np
import pandas as pd
import psycopg

from socle import Analyse

VERSION = "1"


@dataclass(frozen=True)
class Equipement:
    """Un type d'équipement de transport."""

    # Préfixe des colonnes de la vue communes_accessibilite.
    vue: str
    # Colonnes du résultat : distance (km) et nom de l'équipement.
    distance: str
    nom: str
    # Paramètre de la distance de référence.
    reference: str


EQUIPEMENTS = (
    Equipement("gare", "distance_gare_km", "gare", "gare_reference_km"),
    Equipement("aeroport", "distance_aeroport_km", "aeroport", "aeroport_reference_km"),
    Equipement("port", "distance_port_km", "port", "port_reference_km"),
)

LUES = (
    "code",
    "nom",
    "departement",
    *(f"{e.vue}_{suffixe}" for e in EQUIPEMENTS for suffixe in ("nom", "distance_m")),
)

COLONNES = (
    "commune",
    "nom",
    "distance_gare_km",
    "gare",
    "distance_aeroport_km",
    "aeroport",
    "distance_port_km",
    "port",
    "score",
    "equipements",
)

PARAMETRES = {
    # Distances (km) au-delà desquelles un équipement ne compte plus dans le
    # score : rabattement vers une gare, zone de chalandise d'un aéroport ou
    # d'un port (voir le notebook).
    "gare_reference_km": 20.0,
    "aeroport_reference_km": 100.0,
    "port_reference_km": 100.0,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Équipements les plus proches de chaque commune, distances en mètres.

    La compilation JIT de PostgreSQL coûte plus qu'elle ne rapporte sur cette
    requête (une boucle de parcours d'index, voir le notebook) : elle est
    désactivée le temps de la transaction.
    """
    colonnes = ", ".join(LUES)
    with conn.cursor() as cur:
        cur.execute("SET LOCAL jit = off")
        cur.execute(f"SELECT {colonnes} FROM communes_accessibilite ORDER BY code")
        donnees = pd.DataFrame(cur.fetchall(), columns=list(LUES))
    distances = [f"{e.vue}_distance_m" for e in EQUIPEMENTS]
    donnees[distances] = donnees[distances].astype("float64")
    return donnees


def sous_score(distance_km: pd.Series, reference_km: float) -> pd.Series:
    """100 à distance nulle, 0 à partir de la distance de référence, linéaire entre les deux."""
    if reference_km <= 0:
        raise ValueError(f"distance de référence {reference_km} km : elle doit être positive")
    return (100 * (1 - distance_km / reference_km)).clip(lower=0)


def accessibilite(donnees: pd.DataFrame, **references_km: float) -> pd.DataFrame:
    """Distances (km), équipements et score de chaque commune (une ligne par commune).

    Une distance manquante (couche sans donnée publiée) n'entre pas dans le
    score : il est la moyenne des sous-scores des équipements connus, NULL
    sans aucun. Comme une couche absente l'est pour toutes les communes, les
    scores restent comparables entre eux.
    """
    resultat = pd.DataFrame(
        {
            "commune": donnees["code"],
            "nom": donnees["nom"] + " (" + donnees["departement"] + ")",
        }
    )
    sous_scores = pd.DataFrame(index=donnees.index)
    for e in EQUIPEMENTS:
        distance_km = donnees[f"{e.vue}_distance_m"] / 1000
        resultat[e.distance] = distance_km
        resultat[e.nom] = donnees[f"{e.vue}_nom"]
        sous_scores[e.vue] = sous_score(distance_km, references_km[e.reference])
    resultat["score"] = sous_scores.mean(axis=1, skipna=True)
    resultat["equipements"] = sous_scores.notna().sum(axis=1).astype(np.int64)
    return resultat.loc[:, list(COLONNES)].reset_index(drop=True)


ANALYSE = Analyse(
    nom="accessibilite",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=accessibilite,
    parametres=PARAMETRES,
)
