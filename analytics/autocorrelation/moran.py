"""Indice de Moran global et local (LISA), avec numpy seulement.

Formules de Cliff et Ord (1981) pour l'indice global et son espérance et sa
variance sous l'hypothèse de randomisation ; indices locaux d'Anselin (1995)
et leurs pseudo p-valeurs par permutations conditionnelles. Les conventions
(p-valeurs repliées du côté de la valeur observée, quadrants) sont celles de
la bibliothèque de référence esda (PySAL), contre laquelle les tests vérifient
les valeurs.
"""

from dataclasses import dataclass

import numpy as np
from scipy.stats import norm


def matrice(codes: list[str], voisins: dict[str, list[str]]) -> np.ndarray:
    """Matrice de voisinage standardisée en ligne (chaque ligne somme à 1).

    ``voisins`` donne les voisins de chaque code ; un voisin hors de
    ``codes`` est ignoré. Une unité sans voisin (île) a une ligne nulle.
    """
    index = {c: i for i, c in enumerate(codes)}
    w = np.zeros((len(codes), len(codes)))
    for code, liste in voisins.items():
        if code in index:
            for v in liste:
                if v in index and v != code:
                    w[index[code], index[v]] = 1.0
    sommes = w.sum(axis=1, keepdims=True)
    return np.divide(w, sommes, out=np.zeros_like(w), where=sommes > 0)


def _p_permutations(observe: np.ndarray, simules: np.ndarray) -> np.ndarray:
    """Pseudo p-valeur : part des permutations au moins aussi extrêmes, du côté observé.

    ``simules`` a les permutations en dernière dimension ; (plus + 1) /
    (permutations + 1), jamais nulle.
    """
    permutations = simules.shape[-1]
    plus = (simules >= observe[..., None]).sum(axis=-1)
    plus = np.minimum(plus, permutations - plus)
    return (plus + 1) / (permutations + 1)


@dataclass(frozen=True)
class MoranGlobal:
    i: float
    esperance: float
    variance: float
    z: float
    # p-valeur bilatérale de la loi normale (randomisation).
    p_normale: float
    # Pseudo p-valeur des permutations.
    p_permutations: float


def moran_global(x: np.ndarray, w: np.ndarray, permutations: int, graine: int) -> MoranGlobal:
    """Indice de Moran global de ``x`` pour la matrice ``w``."""
    n = len(x)
    if n < 4:
        raise ValueError(f"Moran : {n} unités, il en faut au moins 4")
    z = x - x.mean()
    if not np.any(z):
        raise ValueError("Moran : variable constante")
    s0 = w.sum()
    i = n / s0 * (z @ w @ z) / (z @ z)

    s1 = 0.5 * ((w + w.T) ** 2).sum()
    s2 = ((w.sum(axis=1) + w.sum(axis=0)) ** 2).sum()
    k = (z**4).mean() / ((z**2).mean() ** 2)
    esperance = -1 / (n - 1)
    moment2 = (
        n * ((n**2 - 3 * n + 3) * s1 - n * s2 + 3 * s0**2)
        - k * ((n**2 - n) * s1 - 2 * n * s2 + 6 * s0**2)
    ) / ((n - 1) * (n - 2) * (n - 3) * s0**2)
    variance = moment2 - esperance**2
    z_score = (i - esperance) / np.sqrt(variance)

    rng = np.random.default_rng(graine)
    permutes = np.array([rng.permutation(z) for _ in range(permutations)])
    simules = n / s0 * np.einsum("pi,ij,pj->p", permutes, w, permutes) / (z @ z)
    return MoranGlobal(
        i=float(i),
        esperance=esperance,
        variance=float(variance),
        z=float(z_score),
        p_normale=float(2 * norm.sf(abs(z_score))),
        p_permutations=float(_p_permutations(np.array(i), simules)),
    )


# Quadrant d'une unité : sa valeur et celle de ses voisins, au-dessus (haut)
# ou en dessous (bas) de la moyenne.
QUADRANTS = {(True, True): "chaud", (False, False): "froid", (True, False): "haut-bas"}
QUADRANTS[(False, True)] = "bas-haut"
NON_SIGNIFICATIF = "non-significatif"


@dataclass(frozen=True)
class MoranLocal:
    # Indices locaux, décalages spatiaux (moyenne des voisins, centrés) et
    # pseudo p-valeurs (NaN sans voisin).
    i: np.ndarray
    decalage: np.ndarray
    p: np.ndarray
    # Zone de chaque unité au seuil donné : chaud, froid, haut-bas, bas-haut
    # ou non-significatif.
    zones: list[str]


def moran_local(
    x: np.ndarray, w: np.ndarray, permutations: int, graine: int, seuil: float
) -> MoranLocal:
    """Indices locaux de Moran (LISA) et leurs zones au seuil ``seuil``.

    Permutations conditionnelles : la valeur de l'unité est fixée, celles de
    ses voisins sont tirées sans remise parmi les autres unités.
    """
    n = len(x)
    z = x - x.mean()
    # Variance en n - 1, comme esda : la somme des indices locaux vaut alors
    # (n - 1) fois l'indice global.
    m2 = (z**2).sum() / (n - 1)
    if m2 == 0:
        raise ValueError("Moran local : variable constante")
    decalage = w @ z
    indices = z * decalage / m2

    rng = np.random.default_rng(graine)
    p = np.full(n, np.nan)
    for u in range(n):
        poids = w[u][w[u] > 0]
        if len(poids) == 0:
            continue
        autres = np.delete(z, u)
        # Chaque permutation : les premières valeurs d'un ordre aléatoire des autres unités.
        ordres = rng.random((permutations, n - 1)).argsort(axis=1)[:, : len(poids)]
        simules = z[u] * (autres[ordres] @ poids) / m2
        p[u] = _p_permutations(np.array(indices[u]), simules)

    zones = [
        QUADRANTS[(bool(z[u] > 0), bool(decalage[u] > 0))]
        if not np.isnan(p[u]) and p[u] <= seuil
        else NON_SIGNIFICATIF
        for u in range(n)
    ]
    return MoranLocal(i=indices, decalage=decalage, p=p, zones=zones)
