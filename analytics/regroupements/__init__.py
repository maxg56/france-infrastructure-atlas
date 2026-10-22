"""Regroupements spatiaux des installations éoliennes et solaires (DBSCAN).

Les installations de production éoliennes et solaires publiées (registre
ODRE, centrales Wikidata) sont regroupées, filière par filière, par DBSCAN
sur la distance du grand cercle en mètres : un regroupement réunit au moins
``min_installations`` installations dont chacune est à moins de
``rayon_m`` d'une autre du groupe, de proche en proche. Chaque regroupement
est résumé par son centre (pondéré par la puissance), son rayon, son nombre
d'installations, sa puissance et son département principal ; les
installations isolées (bruit) n'en font pas partie.

Limite principale : le registre ODRE place chaque installation au centre de
sa commune ; un regroupement réunit donc des communes voisines équipées, pas
les éoliennes ou panneaux eux-mêmes. Méthode et choix du rayon :
``methode.ipynb``.
"""

import numpy as np
import pandas as pd
import psycopg
from sklearn.cluster import DBSCAN

from socle import Analyse

VERSION = "1"

# Rayon moyen de la Terre (m), celui de la distance du grand cercle.
RAYON_TERRE_M = 6_371_008.8

FILIERES = {"eolien": "éolien", "solaire": "solaire"}

LUES = ("id", "filiere", "puissance_mw", "departement", "departement_nom", "region", "lon", "lat")

COLONNES = (
    "regroupement",
    "filiere",
    "libelle",
    "region",
    "departement",
    "installations",
    "puissance_mw",
    "rayon_km",
    "geom",
)

PARAMETRES = {
    # Distance de voisinage de DBSCAN (eps) : un peu plus que l'écart entre
    # les centres de deux communes voisines (voir le notebook).
    "rayon_m": 5_000,
    # Effectif minimal du voisinage d'une installation « cœur » (elle comprise).
    "min_installations": 3,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Installations éoliennes et solaires publiées, avec leur position et leur territoire."""
    with conn.cursor() as cur:
        cur.execute(
            """
            SELECT i.id, i.subcategory,
                CASE WHEN jsonb_typeof(i.attributes -> 'puissance_mw') = 'number'
                     THEN (i.attributes ->> 'puissance_mw')::float8 END,
                i.departement, d.nom, i.region,
                ST_X(ST_PointOnSurface(i.geom)), ST_Y(ST_PointOnSurface(i.geom))
            FROM published_infrastructures i
            LEFT JOIN departements_superficies d ON d.code = i.departement
            WHERE i.layer = 'production-installations'
              AND i.subcategory IN ('eolien', 'solaire')
            ORDER BY i.id
            """
        )
        donnees = pd.DataFrame(cur.fetchall(), columns=list(LUES))
    donnees[["puissance_mw", "lon", "lat"]] = donnees[["puissance_mw", "lon", "lat"]].astype(
        "float64"
    )
    return donnees


def unitaires(lon: np.ndarray, lat: np.ndarray) -> np.ndarray:
    """Positions en vecteurs unitaires (x, y, z) sur la sphère."""
    lon_r, lat_r = np.radians(lon), np.radians(lat)
    return np.column_stack(
        (np.cos(lat_r) * np.cos(lon_r), np.cos(lat_r) * np.sin(lon_r), np.sin(lat_r))
    )


def distance_m(lon1, lat1, lon2, lat2) -> np.ndarray:
    """Distance du grand cercle (haversine), en mètres."""
    lon1, lat1, lon2, lat2 = map(np.radians, (lon1, lat1, lon2, lat2))
    h = (
        np.sin((lat2 - lat1) / 2) ** 2
        + np.cos(lat1) * np.cos(lat2) * np.sin((lon2 - lon1) / 2) ** 2
    )
    return 2 * RAYON_TERRE_M * np.arcsin(np.sqrt(np.clip(h, 0, 1)))


def etiquettes(lon: np.ndarray, lat: np.ndarray, rayon_m: float, min_installations: int):
    """Étiquettes DBSCAN (-1 : bruit) sur la distance du grand cercle.

    La métrique haversine de scikit-learn travaille en radians sur la sphère
    unité : le rayon en mètres y devient un angle, ``rayon_m / RAYON_TERRE_M``.
    """
    if rayon_m <= 0 or min_installations < 2:
        raise ValueError("DBSCAN : il faut un rayon positif et au moins 2 installations")
    if len(lon) == 0:
        return np.array([], dtype=int)
    positions = np.radians(np.column_stack((lat, lon)))
    modele = DBSCAN(
        eps=rayon_m / RAYON_TERRE_M,
        min_samples=min_installations,
        metric="haversine",
        algorithm="ball_tree",
    )
    return modele.fit_predict(positions)


def centre(membres: pd.DataFrame) -> tuple[float, float]:
    """Centre d'un regroupement : moyenne des positions pondérée par la puissance.

    Calculée sur les vecteurs unitaires (exacte à toute échelle) ; une
    puissance inconnue compte pour la moyenne des puissances connues du
    regroupement, et toutes comptent autant quand aucune n'est connue.
    """
    poids = membres["puissance_mw"]
    poids = poids.fillna(poids.mean()) if poids.notna().any() else pd.Series(1.0, poids.index)
    if poids.sum() <= 0:
        poids = pd.Series(1.0, poids.index)
    vecteurs = unitaires(membres["lon"].to_numpy(), membres["lat"].to_numpy())
    x, y, z = (vecteurs * poids.to_numpy()[:, None]).sum(axis=0)
    return float(np.degrees(np.arctan2(y, x))), float(np.degrees(np.arctan2(z, np.hypot(x, y))))


def territoire(membres: pd.DataFrame) -> pd.Series:
    """Département (code, nom) et région de la plus grande puissance du regroupement.

    À puissance égale (ou inconnue), le département qui compte le plus
    d'installations, puis le premier code.
    """
    situes = membres.dropna(subset=["departement"])
    if situes.empty:
        return pd.Series({"departement": None, "departement_nom": None, "region": None})
    par_departement = (
        situes.assign(puissance=situes["puissance_mw"].fillna(0))
        .groupby("departement")
        .agg(
            puissance=("puissance", "sum"),
            installations=("id", "size"),
            departement_nom=("departement_nom", "first"),
            region=("region", "first"),
        )
        .sort_values(["puissance", "installations"], ascending=[False, False], kind="stable")
    )
    principal = par_departement.iloc[0]
    return pd.Series(
        {
            "departement": par_departement.index[0],
            "departement_nom": principal["departement_nom"],
            "region": principal["region"],
        }
    )


def regroupements(donnees: pd.DataFrame, *, rayon_m: float, min_installations: int) -> pd.DataFrame:
    """Une ligne par regroupement, filière par filière, numérotés par puissance décroissante."""
    lignes = []
    for filiere, libelle_filiere in FILIERES.items():
        installations = donnees[donnees["filiere"] == filiere].sort_values("id")
        groupes = etiquettes(
            installations["lon"].to_numpy(),
            installations["lat"].to_numpy(),
            rayon_m,
            min_installations,
        )
        resumes = []
        for groupe in sorted(set(groupes) - {-1}):
            membres = installations[groupes == groupe]
            lon, lat = centre(membres)
            lieu = territoire(membres)
            connue = membres["puissance_mw"].notna().any()
            resumes.append(
                {
                    "filiere": filiere,
                    "region": lieu["region"],
                    "departement": lieu["departement"],
                    "departement_nom": lieu["departement_nom"],
                    "installations": len(membres),
                    # Les puissances du registre ont au plus trois décimales (kW).
                    "puissance_mw": round(membres["puissance_mw"].sum(), 3) if connue else np.nan,
                    "rayon_km": float(
                        distance_m(lon, lat, membres["lon"], membres["lat"]).max() / 1000
                    ),
                    "lon": lon,
                    "lat": lat,
                    "premier": membres["id"].iloc[0],
                }
            )
        resumes.sort(
            key=lambda r: (-np.nan_to_num(r["puissance_mw"]), -r["installations"], r["premier"])
        )
        for numero, r in enumerate(resumes, start=1):
            lieu = f" · {r['departement_nom']}" if r["departement_nom"] else ""
            r["regroupement"] = f"{filiere}-{numero}"
            r["libelle"] = f"Regroupement {libelle_filiere} {numero}{lieu}"
            r["geom"] = f"SRID=4326;POINT({r['lon']:.6f} {r['lat']:.6f})"
            lignes.append(r)
    return pd.DataFrame(lignes, columns=list(COLONNES))


ANALYSE = Analyse(
    nom="regroupements",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=regroupements,
    parametres=PARAMETRES,
)
