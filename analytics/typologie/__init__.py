"""Typologie des départements : ACP et classification de leurs profils d'infrastructures.

Chaque département métropolitain est décrit par sept variables tirées des
données publiées (densités d'installations éoliennes et solaires, de gares,
de sites industriels et de routes nationales, présence d'un port et d'un
aéroport). Après transformation (log, standardisation), l'ACP résume les
profils et un k-means les regroupe ; HDBSCAN sert de comparaison. Chaque
groupe est nommé et décrit d'après son centre. Méthode : ``methode.ipynb``.
"""

from dataclasses import dataclass

import numpy as np
import pandas as pd
import psycopg
from sklearn.cluster import HDBSCAN, KMeans
from sklearn.decomposition import PCA
from sklearn.metrics import adjusted_rand_score, silhouette_samples, silhouette_score
from sklearn.preprocessing import StandardScaler

from socle import Analyse

VERSION = "1"


@dataclass(frozen=True)
class Variable:
    """Une variable de la classification."""

    # Ce que mesure la variable, dans une phrase (« densité de gares »).
    libelle: str
    # Qualificatif d'un groupe où la variable est forte (« ferroviaire »).
    profil: str
    # Comptage lu par ``lire`` ; la densité est rapportée à la superficie.
    comptage: str
    # Présence (au moins un objet) plutôt que densité.
    presence: bool = False


# Densités pour 1 000 km² (routes : km pour 1 000 km²), puis présences.
VARIABLES = {
    "eolien_densite": Variable("densité d'installations éoliennes", "éolien", "eolien"),
    "solaire_densite": Variable("densité d'installations solaires", "solaire", "solaire"),
    "gares_densite": Variable("densité de gares de voyageurs", "ferroviaire", "gares"),
    "industrie_densite": Variable("densité de grands sites industriels", "industriel", "industrie"),
    "routes_densite": Variable("densité de routes nationales", "routier", "routes_km"),
    "port": Variable("présence d'un port de commerce", "portuaire", "ports", presence=True),
    "aeroport": Variable("présence d'un aéroport", "aéroportuaire", "aeroports", presence=True),
}

LUES = ("departement", "superficie_km2", *(v.comptage for v in VARIABLES.values()))

COLONNES = (
    "departement",
    "groupe",
    "groupe_libelle",
    "groupe_description",
    "rang_typique",
    "silhouette",
    "groupe_hdbscan",
    "composante_1",
    "composante_2",
    "superficie_km2",
    *VARIABLES,
)

PARAMETRES = {
    # Graine de toutes les étapes aléatoires (initialisations du k-means).
    "graine": 2026,
    # Nombre de groupes essayés ; le retenu maximise la silhouette moyenne.
    "k_min": 3,
    "k_max": 8,
    # Initialisations du k-means : la meilleure (inertie minimale) est gardée.
    "n_init": 50,
    # Taille minimale d'un groupe HDBSCAN.
    "hdbscan_taille_min": 5,
    # Écart au centre national (en écarts-types) qui caractérise un groupe.
    "seuil_profil": 0.5,
    # Poids des présences (port, aéroport) dans les distances, après
    # standardisation : voir ``ponderer``.
    "poids_presences": 0.5,
}


def lire(conn: psycopg.Connection) -> pd.DataFrame:
    """Comptages publiés par département, avec sa superficie.

    Un comptage vaut NULL pour tous les départements quand la couche qui le
    fournit n'a aucune donnée publiée : une source absente n'est pas une
    absence d'infrastructures. Un objet sans département n'est pas compté.
    """
    with conn.cursor() as cur:
        cur.execute(
            """
            WITH publiees AS (
                SELECT array_agg(DISTINCT layer) AS couches FROM published_infrastructures
            ),
            comptes AS (
                SELECT departement,
                    count(*) FILTER (WHERE layer = 'production-installations'
                                       AND subcategory = 'eolien') AS eolien,
                    count(*) FILTER (WHERE layer = 'production-installations'
                                       AND subcategory = 'solaire') AS solaire,
                    count(*) FILTER (WHERE layer = 'rail-gares') AS gares,
                    count(*) FILTER (WHERE layer = 'industrie-sites') AS industrie,
                    sum(ST_Length(geom::geography)) FILTER (WHERE layer = 'routes-nationales')
                        / 1000 AS routes_km,
                    count(*) FILTER (WHERE layer = 'ports') AS ports,
                    count(*) FILTER (WHERE layer = 'aeroports') AS aeroports
                FROM published_infrastructures
                WHERE departement IS NOT NULL
                GROUP BY departement
            )
            SELECT d.code, d.superficie_km2,
                CASE WHEN 'production-installations' = ANY (p.couches)
                     THEN coalesce(c.eolien, 0) END,
                CASE WHEN 'production-installations' = ANY (p.couches)
                     THEN coalesce(c.solaire, 0) END,
                CASE WHEN 'rail-gares' = ANY (p.couches) THEN coalesce(c.gares, 0) END,
                CASE WHEN 'industrie-sites' = ANY (p.couches) THEN coalesce(c.industrie, 0) END,
                CASE WHEN 'routes-nationales' = ANY (p.couches)
                     THEN coalesce(c.routes_km, 0) END,
                CASE WHEN 'ports' = ANY (p.couches) THEN coalesce(c.ports, 0) END,
                CASE WHEN 'aeroports' = ANY (p.couches) THEN coalesce(c.aeroports, 0) END
            FROM departements_superficies d
            CROSS JOIN publiees p
            LEFT JOIN comptes c ON c.departement = d.code
            ORDER BY d.code
            """
        )
        donnees = pd.DataFrame(cur.fetchall(), columns=list(LUES))
    # NULL arrive en None : des colonnes numériques, avec NaN.
    numeriques = list(LUES[1:])
    donnees[numeriques] = donnees[numeriques].astype("float64")
    return donnees


def variables(donnees: pd.DataFrame) -> pd.DataFrame:
    """Les variables brutes, indexées par département.

    Densités pour 1 000 km² ; présences en booléens (NA quand la source est
    absente). Un département sans superficie connue est écarté.
    """
    connus = donnees[donnees["superficie_km2"] > 0].set_index("departement").sort_index()
    sortie = pd.DataFrame(index=connus.index)
    for nom, v in VARIABLES.items():
        comptage = connus[v.comptage]
        if v.presence:
            sortie[nom] = (comptage > 0).astype("boolean").mask(comptage.isna())
        else:
            sortie[nom] = comptage / connus["superficie_km2"] * 1000
    return sortie


def transformer(brutes: pd.DataFrame) -> pd.DataFrame:
    """Variables transformées et standardisées, prêtes pour l'ACP et le k-means.

    Les densités, très asymétriques (quelques départements urbains concentrent
    les gares), passent en ``log(1 + x)`` ; les présences valent 0 ou 1. Une
    variable sans aucune valeur (source non publiée) ou constante n'apporte
    rien et est retirée ; une valeur manquante isolée est remplacée par la
    médiane nationale. Chaque variable est enfin centrée et réduite, pour
    peser autant que les autres.
    """
    numeriques = pd.DataFrame(index=brutes.index)
    for nom, v in VARIABLES.items():
        colonne = brutes[nom].astype("float64")
        numeriques[nom] = colonne if v.presence else np.log1p(colonne)
    # Écart-type nul ou indéfini : variable constante ou sans valeur.
    retenues = [c for c in numeriques if numeriques[c].std() > 0]
    retenues_df = numeriques[retenues]
    completes = retenues_df.fillna(retenues_df.median())
    if completes.shape[1] < 2:
        raise ValueError(
            f"typologie : {completes.shape[1]} variable(s) exploitable(s), il en faut 2"
        )
    standard = StandardScaler().fit_transform(completes)
    return pd.DataFrame(standard, index=completes.index, columns=completes.columns)


def ponderer(standard: pd.DataFrame, poids_presences: float) -> pd.DataFrame:
    """Les variables standardisées, présences pondérées, pour les distances.

    Une présence ne vaut qu'un bit d'information, mais standardisée elle ne
    prend que deux valeurs éloignées (jusqu'à +1,8 pour un port présent dans
    un quart des départements) : à poids égal, le k-means scinde chaque profil
    selon la présence d'un port ou d'un aéroport plutôt que selon les
    densités. Un poids inférieur à 1 réduit cet effet sans ignorer les
    présences. L'ACP, le k-means, HDBSCAN, la silhouette et le rang typique
    utilisent ces valeurs ; les profils et les descriptions des groupes,
    les écarts standardisés non pondérés, plus lisibles.
    """
    presences = [c for c in standard if VARIABLES[c].presence]
    pondere = standard.copy()
    pondere[presences] *= poids_presences
    return pondere


@dataclass(frozen=True)
class Acp:
    """Résultat de l'ACP des variables standardisées."""

    # Part de la variance expliquée par chaque composante.
    variance_expliquee: pd.Series
    # Poids (loadings) des variables dans chaque composante.
    poids: pd.DataFrame
    # Coordonnées des départements sur les composantes.
    coordonnees: pd.DataFrame


def acp(standard: pd.DataFrame) -> Acp:
    """ACP de toutes les composantes ; le signe de chacune est fixé par le calcul."""
    modele = PCA(svd_solver="full").fit(standard)
    noms = [f"composante_{i + 1}" for i in range(modele.n_components_)]
    return Acp(
        variance_expliquee=pd.Series(modele.explained_variance_ratio_, index=noms),
        poids=pd.DataFrame(modele.components_.T, index=standard.columns, columns=noms),
        coordonnees=pd.DataFrame(modele.transform(standard), index=standard.index, columns=noms),
    )


def bornes_k(n: int, k_min: int, k_max: int) -> range:
    """Nombres de groupes essayés : la silhouette exige 2 ≤ k ≤ n - 1."""
    haut = min(k_max, n - 1)
    if haut < 2:
        raise ValueError(f"typologie : {n} département(s), il en faut au moins 3")
    return range(min(k_min, haut), haut + 1)


def kmeans(standard: pd.DataFrame, k: int, graine: int, n_init: int) -> np.ndarray:
    """Étiquettes du k-means (de 0 à k - 1) ; la graine fixe les initialisations."""
    return KMeans(n_clusters=k, n_init=n_init, random_state=graine).fit_predict(standard)


def choisir_k(
    standard: pd.DataFrame, k_min: int, k_max: int, graine: int, n_init: int
) -> pd.DataFrame:
    """Inertie (méthode du coude) et silhouette moyenne pour chaque k essayé."""
    lignes = []
    for k in bornes_k(len(standard), k_min, k_max):
        modele = KMeans(n_clusters=k, n_init=n_init, random_state=graine).fit(standard)
        lignes.append(
            {
                "k": k,
                "inertie": modele.inertia_,
                "silhouette": silhouette_score(standard, modele.labels_),
            }
        )
    return pd.DataFrame(lignes)


def stabilite(
    standard: pd.DataFrame, k: int, graine: int, n_init: int, graines: int = 20
) -> pd.Series:
    """Indice de Rand ajusté entre le découpage de référence et celui d'autres graines.

    1 : découpage identique (à la numérotation près) ; 0 : pas plus proche
    qu'un découpage au hasard.
    """
    reference = kmeans(standard, k, graine, n_init)
    autres = range(graine + 1, graine + 1 + graines)
    return pd.Series(
        [adjusted_rand_score(reference, kmeans(standard, k, g, n_init)) for g in autres],
        index=pd.Index(autres, name="graine"),
        name="rand_ajuste",
    )


def hdbscan(standard: pd.DataFrame, taille_min: int) -> pd.Series:
    """Groupes HDBSCAN ('1', '2'…), ou NA pour un département isolé (bruit).

    HDBSCAN ne demande pas de nombre de groupes et laisse de côté les
    départements atypiques : il sert à vérifier que le découpage du k-means
    n'est pas un artefact de la méthode.
    """
    etiquettes = HDBSCAN(min_cluster_size=min(taille_min, len(standard)), copy=True).fit_predict(
        standard
    )
    return pd.Series(
        [str(e + 1) if e >= 0 else pd.NA for e in etiquettes], index=standard.index, dtype="string"
    )


def _ecart(z: float) -> str:
    """Un écart en écarts-types, à la française : « +1,2 », « -0,6 »."""
    return f"{z:+.1f}".replace(".", ",")


def nommer(centres: pd.DataFrame, seuil: float) -> pd.DataFrame:
    """Libellé et description de chaque groupe d'après son centre standardisé.

    Un groupe est caractérisé par les variables dont la moyenne s'écarte d'au
    moins ``seuil`` écart-type de la moyenne nationale : son libellé cite les
    deux plus fortes, sa description toutes, en plus et en moins. Deux groupes
    au même libellé sont distingués par leur numéro.
    """
    lignes = []
    for groupe, centre in centres.iterrows():
        forts = centre[centre >= seuil].sort_values(ascending=False)
        faibles = centre[centre <= -seuil].sort_values()
        if not forts.empty:
            libelle = "Profil " + " et ".join(VARIABLES[v].profil for v in forts.index[:2])
        elif len(faibles) * 2 >= len(centre):
            libelle = "Peu d'infrastructures recensées"
        else:
            libelle = "Profil proche de la moyenne"
        phrases = [
            f"{titre} : "
            + ", ".join(f"{VARIABLES[v].libelle} ({_ecart(z)})" for v, z in ecarts.items())
            for titre, ecarts in (
                ("Au-dessus de la moyenne nationale (écarts en écarts-types)", forts),
                ("En dessous", faibles),
            )
            if not ecarts.empty
        ]
        if phrases:
            description = ". ".join(phrases) + "."
        else:
            description = (
                f"Aucune variable ne s'écarte de plus de {_ecart(seuil)[1:]} écart-type "
                "de la moyenne nationale."
            )
        lignes.append(
            {"groupe": groupe, "groupe_libelle": libelle, "groupe_description": description}
        )
    noms = pd.DataFrame(lignes).set_index("groupe")
    doublons = noms["groupe_libelle"].duplicated(keep=False)
    noms.loc[doublons, "groupe_libelle"] += " (groupe " + noms.index[doublons] + ")"
    return noms


def typologie(
    donnees: pd.DataFrame,
    *,
    graine: int,
    k_min: int,
    k_max: int,
    n_init: int,
    hdbscan_taille_min: int,
    seuil_profil: float,
    poids_presences: float,
) -> pd.DataFrame:
    """Groupe, description et position de chaque département (une ligne par département)."""
    brutes = variables(donnees)
    standard = transformer(brutes)
    espace = ponderer(standard, poids_presences)
    composantes = acp(espace).coordonnees
    essais = choisir_k(espace, k_min, k_max, graine, n_init)
    k = int(essais.loc[essais["silhouette"].idxmax(), "k"])
    etiquettes = pd.Series(kmeans(espace, k, graine, n_init), index=espace.index)

    # Numérotation stable : groupes par effectif décroissant, puis par
    # position sur la première composante.
    ordre = (
        pd.DataFrame(
            {
                "effectif": etiquettes.map(etiquettes.value_counts()),
                "position": composantes["composante_1"],
                "etiquette": etiquettes,
            }
        )
        .groupby("etiquette")
        .agg(effectif=("effectif", "first"), position=("position", "mean"))
        .sort_values(["effectif", "position"], ascending=[False, False])
    )
    numeros = {e: str(i + 1) for i, e in enumerate(ordre.index)}
    groupes = etiquettes.map(numeros)

    centres = espace.groupby(groupes).mean()
    distances = np.linalg.norm(espace.to_numpy() - centres.loc[groupes].to_numpy(), axis=1)
    rangs = pd.Series(distances, index=espace.index).groupby(groupes).rank(method="first")

    noms = nommer(standard.groupby(groupes).mean(), seuil_profil).loc[groupes]
    resultat = brutes.copy()
    resultat["groupe"] = groupes
    resultat["groupe_libelle"] = noms["groupe_libelle"].to_numpy()
    resultat["groupe_description"] = noms["groupe_description"].to_numpy()
    resultat["rang_typique"] = rangs.astype(int)
    resultat["silhouette"] = silhouette_samples(espace, groupes)
    resultat["groupe_hdbscan"] = hdbscan(espace, hdbscan_taille_min)
    resultat["composante_1"] = composantes["composante_1"]
    resultat["composante_2"] = composantes["composante_2"]
    resultat["superficie_km2"] = donnees.set_index("departement")["superficie_km2"]
    return resultat.reset_index().loc[:, list(COLONNES)]


ANALYSE = Analyse(
    nom="typologie",
    version=VERSION,
    colonnes=COLONNES,
    lire=lire,
    calculer=typologie,
    parametres=PARAMETRES,
)
