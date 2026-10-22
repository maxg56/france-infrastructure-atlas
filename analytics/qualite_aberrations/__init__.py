"""Valeurs aberrantes des attributs numériques des Infrastructures publiées.

Chaque valeur numérique (puissance installée, longueur, vitesse…) est comparée
aux valeurs du même attribut des objets de la même source, couche et
sous-catégorie : une centrale nucléaire aux centrales nucléaires. Deux
méthodes : l'écart interquartile (IQR, règle de Tukey), retenue pour les
alertes, et l'Isolation Forest (graine fixée), en comparaison. Résultats dans
``analytics.analytics_qualite_aberrations``. Méthode : ``methode.ipynb``.
"""

import numpy as np
import pandas as pd
import psycopg
from sklearn.ensemble import IsolationForest

from socle import Analyse

VERSION = "1"
GROUPE = ("dataset_id", "layer", "subcategory", "attribut")
VALEURS = (*GROUPE, "infrastructure_id", "nom", "valeur")
COLONNES = (
    *GROUPE,
    "infrastructure_id",
    "nom",
    "valeur",
    "echelle",
    "borne_basse",
    "borne_haute",
    "aberrant_iqr",
    "score_if",
    "aberrant_if",
    "effectif",
)

PARAMETRES = {
    # Bornes de Tukey « très éloignées » : Q1 - k IQR, Q3 + k IQR.
    "k": 3.0,
    # En dessous, les quartiles d'un groupe sont trop instables.
    "minimum": 20,
    # Isolation Forest : nombre d'arbres, graine et seuil du score d'anomalie.
    "arbres": 200,
    "graine": 0,
    "seuil_if": 0.75,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Chaque attribut numérique de chaque Infrastructure publiée."""
    with conn.cursor() as cur:
        cur.execute(
            """
            SELECT i.dataset_id, i.layer, coalesce(i.subcategory, ''), a.key,
                   i.id, i.name, (a.value #>> '{}')::double precision
            FROM published_infrastructures i
            CROSS JOIN LATERAL jsonb_each(i.attributes) a
            WHERE jsonb_typeof(a.value) = 'number'
            """
        )
        return pd.DataFrame(cur.fetchall(), columns=list(VALEURS))


def bornes_iqr(valeurs: np.ndarray, k: float) -> tuple[float, float]:
    """Bornes de Tukey : Q1 - k IQR et Q3 + k IQR."""
    q1, q3 = np.percentile(valeurs, [25, 75])
    return q1 - k * (q3 - q1), q3 + k * (q3 - q1)


def groupe(
    valeurs: pd.DataFrame, k: float, arbres: int, graine: int, seuil_if: float
) -> pd.DataFrame:
    """Les valeurs d'un groupe, avec le verdict des deux méthodes.

    Les grandeurs strictement positives (puissances, longueurs) s'étalent sur
    plusieurs ordres de grandeur : les méthodes portent alors sur leur
    logarithme, si bien qu'une valeur mille fois trop grande (kW pris pour des
    MW) est aussi éloignée qu'une valeur mille fois trop petite.
    """
    x = valeurs["valeur"].to_numpy(dtype=float)
    log = bool((x > 0).all())
    t = np.log10(x) if log else x
    basse, haute = bornes_iqr(t, k)
    foret = IsolationForest(n_estimators=arbres, random_state=graine).fit(t.reshape(-1, 1))
    # score_samples est l'opposé du score d'anomalie de l'article original (0 à 1).
    score = -foret.score_samples(t.reshape(-1, 1))
    return valeurs.assign(
        echelle="log" if log else "lineaire",
        borne_basse=10**basse if log else basse,
        borne_haute=10**haute if log else haute,
        aberrant_iqr=(t < basse) | (t > haute),
        score_if=score,
        aberrant_if=score > seuil_if,
        effectif=len(x),
    )


def detecter(
    valeurs: pd.DataFrame,
    k: float = PARAMETRES["k"],
    minimum: int = PARAMETRES["minimum"],
    arbres: int = PARAMETRES["arbres"],
    graine: int = PARAMETRES["graine"],
    seuil_if: float = PARAMETRES["seuil_if"],
) -> pd.DataFrame:
    """Valeurs signalées par au moins une méthode, groupe par groupe.

    Un groupe de moins de ``minimum`` valeurs, ou dont plus de la moitié des
    valeurs sont égales (écart interquartile nul : nombre de groupes d'une
    centrale…), n'est pas évalué : toute valeur différente de la médiane y
    serait aberrante.
    """
    resultats = []
    for _, valeurs_groupe in valeurs.groupby(list(GROUPE), sort=True):
        x = valeurs_groupe["valeur"].to_numpy(dtype=float)
        if len(x) < minimum or np.subtract(*np.percentile(x, [75, 25])) == 0:
            continue
        evalue = groupe(valeurs_groupe, k, arbres, graine, seuil_if)
        resultats.append(evalue[evalue["aberrant_iqr"] | evalue["aberrant_if"]])
    if not resultats:
        return pd.DataFrame(columns=list(COLONNES))
    return pd.concat(resultats, ignore_index=True).loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="qualite_aberrations",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=detecter,
    parametres=PARAMETRES,
)
