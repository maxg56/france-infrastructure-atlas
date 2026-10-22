"""Autocorrélation spatiale de la puissance éolienne et solaire par département.

Les départements proches ont-ils des profils proches ? Pour la puissance
installée par km² de chaque filière, l'indice de Moran global mesure la
ressemblance des départements contigus (contiguïté « reine », vue
``departements_voisins``) ; les indices locaux (LISA) situent les zones
« chaudes » (fort entouré de forts), « froides » (faible entouré de faibles)
et les départements atypiques, significatifs au seuil retenu par
permutations conditionnelles à graine fixée. Méthode : ``methode.ipynb``.
"""

import numpy as np
import pandas as pd
import psycopg

from autocorrelation.moran import matrice, moran_global, moran_local
from socle import Analyse

VERSION = "1"

# Filières étudiées : sous-catégorie de la couche des installations.
FILIERES = ("eolien", "solaire")

LUES = ("departement", "superficie_km2", "voisins", *(f"{f}_mw" for f in FILIERES))

COLONNES = (
    "departement",
    "voisins",
    *(
        f"{f}_{suffixe}"
        for f in FILIERES
        for suffixe in ("densite", "lisa", "p", "zone", "moran_i", "moran_p")
    ),
)

PARAMETRES = {
    # Graine des permutations (indice global et indices locaux).
    "graine": 2026,
    "permutations": 999,
    # Pseudo p-valeur au-dessous de laquelle un indice local est significatif.
    "seuil": 0.05,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Puissance installée par filière, superficie et voisins de chaque département.

    Une puissance vaut NULL pour tous les départements quand la couche des
    installations n'a aucune donnée publiée ; une installation sans
    puissance publiée compte pour 0.
    """
    with conn.cursor() as cur:
        cur.execute(
            """
            WITH publiee AS (
                SELECT EXISTS (SELECT 1 FROM published_infrastructures
                               WHERE layer = 'production-installations') AS oui
            ),
            puissances AS (
                SELECT departement,
                    sum((attributes ->> 'puissance_mw')::float8) FILTER (
                        WHERE subcategory = 'eolien'
                          AND jsonb_typeof(attributes -> 'puissance_mw') = 'number') AS eolien,
                    sum((attributes ->> 'puissance_mw')::float8) FILTER (
                        WHERE subcategory = 'solaire'
                          AND jsonb_typeof(attributes -> 'puissance_mw') = 'number') AS solaire
                FROM published_infrastructures
                WHERE layer = 'production-installations' AND departement IS NOT NULL
                GROUP BY departement
            ),
            voisinage AS (
                SELECT code, array_agg(voisin ORDER BY voisin) AS voisins
                FROM departements_voisins GROUP BY code
            )
            SELECT d.code, d.superficie_km2, coalesce(v.voisins, '{}'),
                CASE WHEN p.oui THEN coalesce(c.eolien, 0) END,
                CASE WHEN p.oui THEN coalesce(c.solaire, 0) END
            FROM departements_superficies d
            CROSS JOIN publiee p
            LEFT JOIN puissances c ON c.departement = d.code
            LEFT JOIN voisinage v ON v.code = d.code
            ORDER BY d.code
            """
        )
        donnees = pd.DataFrame(cur.fetchall(), columns=list(LUES))
    numeriques = ["superficie_km2", *(f"{f}_mw" for f in FILIERES)]
    donnees[numeriques] = donnees[numeriques].astype("float64")
    return donnees


def densites(donnees: pd.DataFrame) -> pd.DataFrame:
    """Puissance en MW pour 1 000 km², par département et filière."""
    connus = donnees[donnees["superficie_km2"] > 0].set_index("departement").sort_index()
    return pd.DataFrame(
        {f: connus[f"{f}_mw"] / connus["superficie_km2"] * 1000 for f in FILIERES},
        index=connus.index,
    )


def autocorrelation(
    donnees: pd.DataFrame, *, graine: int, permutations: int, seuil: float
) -> pd.DataFrame:
    """Indices de Moran global et locaux de chaque filière (une ligne par département).

    Les densités, très asymétriques (quelques départements concentrent
    l'éolien), passent en ``log(1 + x)`` : un département extrême ne fait pas
    à lui seul l'indice. Une filière sans donnée publiée ou constante a ses
    colonnes vides.
    """
    valeurs = densites(donnees)
    codes = list(valeurs.index)
    voisins = donnees.set_index("departement")["voisins"].to_dict()
    w = matrice(codes, {c: list(v) for c, v in voisins.items()})

    resultat = pd.DataFrame(index=valeurs.index)
    resultat["voisins"] = (w > 0).sum(axis=1)
    for f in FILIERES:
        x = np.log1p(valeurs[f].to_numpy())
        resultat[f"{f}_densite"] = valeurs[f]
        if np.isnan(x).any() or np.ptp(x) == 0:
            for suffixe in ("lisa", "p", "zone", "moran_i", "moran_p"):
                resultat[f"{f}_{suffixe}"] = np.nan if suffixe != "zone" else None
            continue
        globale = moran_global(x, w, permutations, graine)
        locale = moran_local(x, w, permutations, graine, seuil)
        resultat[f"{f}_lisa"] = locale.i
        resultat[f"{f}_p"] = locale.p
        resultat[f"{f}_zone"] = locale.zones
        resultat[f"{f}_moran_i"] = globale.i
        resultat[f"{f}_moran_p"] = globale.p_permutations
    return resultat.reset_index().loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="autocorrelation",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=autocorrelation,
    parametres=PARAMETRES,
)
