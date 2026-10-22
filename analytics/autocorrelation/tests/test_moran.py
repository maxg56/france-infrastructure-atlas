import numpy as np
import pytest

from autocorrelation.moran import matrice, moran_global, moran_local
from autocorrelation.tests.grilles import grille

# Un gradient bruité sur une grille 4 x 4, contiguïté reine.
Y = np.array([1.2, 2.5, 3.1, 4.8, 2.2, 3.9, 4.1, 5.5, 3.3, 4.7, 6.2, 6.8, 4.4, 5.9, 7.3, 8.1])
W = matrice(*grille(4, 4, reine=True))

# Valeurs de référence calculées par esda 2.10 (PySAL) avec libpysal 4.15 :
# esda.Moran(Y, lat2W(4, 4, rook=False) standardisée en ligne) et
# esda.Moran_Local, mêmes données.
REFERENCE_GLOBALE = {
    "i": 0.6038113117587461,
    "esperance": -0.06666666666666667,
    "variance": 0.01711956468283496,
    "z": 5.124342620808293,
    "p_normale": 2.985776181062451e-07,
}
REFERENCE_LOCALE = [
    1.6151327552297512, 0.9830927051671734, 0.1901819238333632, -0.018382352941176454,
    0.9788016270337924, 0.23575786697657794, -0.008800062578222786, 0.08800062578222778,
    0.1439187377078491, 0.0007542910781333837, 0.4910434918648311, 0.9420592705167172,
    -0.0005028607187555875, 0.18977963525835875, 1.2303660826032543, 1.995965939567316,
]  # fmt: skip
# Pseudo p-valeurs d'esda avec 99 999 permutations (graine numpy 1) : les
# tirages diffèrent, les valeurs doivent concorder à l'erreur de Monte-Carlo près.
REFERENCE_P_LOCALES = [
    0.0085, 0.0012, 0.2184, 0.3632, 0.0052, 0.0024, 0.477, 0.2833,
    0.2585, 0.4625, 0.0015, 0.0044, 0.4938, 0.19, 0.0007, 0.0022,
]  # fmt: skip


def test_matrice_standardisee_en_ligne():
    codes, voisins = grille(3, 3, reine=True)
    w = matrice(codes, voisins | {"99": ["00"], "00": [*voisins["00"], "hors", "00"]})
    assert w.shape == (9, 9)
    assert np.allclose(w.sum(axis=1), 1)
    # Un coin a 3 voisins, le centre 8.
    assert np.count_nonzero(w[0]) == 3 and w[0, 1] == pytest.approx(1 / 3)
    assert np.count_nonzero(w[4]) == 8
    # Une unité sans voisin a une ligne nulle.
    assert not matrice(["a", "b"], {"a": []}).any()


def test_indice_global_conforme_a_la_reference():
    m = moran_global(Y, W, permutations=999, graine=1)
    for nom, attendu in REFERENCE_GLOBALE.items():
        assert getattr(m, nom) == pytest.approx(attendu, rel=1e-12), nom
    # Autocorrélation forte : aucune des 999 permutations ne l'atteint.
    assert m.p_permutations == pytest.approx(1 / 1000)


def test_damier_et_hasard():
    # Damier en contiguïté tour : chaque case est entourée de l'autre couleur.
    codes, voisins = grille(4, 4, reine=False)
    damier = np.array([(i // 4 + i % 4) % 2 for i in range(16)], dtype=float)
    m = moran_global(damier, matrice(codes, voisins), permutations=99, graine=1)
    assert m.i == pytest.approx(-1)
    # Sans structure spatiale, l'indice reste proche de son espérance.
    rng = np.random.default_rng(7)
    codes, voisins = grille(10, 10, reine=True)
    m = moran_global(rng.normal(size=100), matrice(codes, voisins), permutations=999, graine=1)
    assert abs(m.z) < 2 and m.p_permutations > 0.05


def test_indices_locaux_conformes_a_la_reference():
    m = moran_local(Y, W, permutations=99_999, graine=1, seuil=0.05)
    assert m.i == pytest.approx(REFERENCE_LOCALE, rel=1e-12)
    # Erreur de Monte-Carlo : écart-type de p ≤ √(p(1-p)/N) < 0,002.
    assert m.p == pytest.approx(REFERENCE_P_LOCALES, abs=0.006)
    # Standardisation en ligne : la somme des indices locaux vaut (n - 1) fois l'indice global.
    assert m.i.sum() / (len(Y) - 1) == pytest.approx(REFERENCE_GLOBALE["i"])


def test_zones_chaudes_et_froides():
    m = moran_local(Y, W, permutations=9_999, graine=1, seuil=0.05)
    # Coin bas (faibles valeurs) : froid ; coin haut : chaud ; milieu : non significatif.
    assert m.zones[0] == "froid" and m.zones[1] == "froid"
    assert m.zones[15] == "chaud" and m.zones[14] == "chaud"
    assert m.zones[6] == "non-significatif"
    # Un point haut entouré des valeurs les plus faibles, puis l'inverse.
    codes, voisins = grille(5, 5, reine=True)
    autour = [6, 7, 8, 11, 13, 16, 17, 18]
    x = np.full(25, 5.0)
    x[autour], x[12] = 0.0, 10.0
    m = moran_local(x, matrice(codes, voisins), permutations=9_999, graine=1, seuil=0.05)
    assert m.zones[12] == "haut-bas"
    m = moran_local(-x, matrice(codes, voisins), permutations=9_999, graine=1, seuil=0.05)
    assert m.zones[12] == "bas-haut"


def test_reproductible_et_unite_isolee():
    a = moran_local(Y, W, permutations=499, graine=3, seuil=0.05)
    b = moran_local(Y, W, permutations=499, graine=3, seuil=0.05)
    assert np.array_equal(a.p, b.p)
    assert moran_global(Y, W, 499, 3) == moran_global(Y, W, 499, 3)
    codes, voisins = grille(4, 4, reine=True)
    voisins["15"] = []
    voisins = {c: [v for v in vs if v != "15"] for c, vs in voisins.items()}
    m = moran_local(Y, matrice(codes, voisins), permutations=99, graine=1, seuil=0.05)
    assert np.isnan(m.p[15]) and m.i[15] == 0 and m.zones[15] == "non-significatif"


def test_variable_constante_ou_trop_peu_d_unites():
    with pytest.raises(ValueError, match="constante"):
        moran_global(np.ones(16), W, 9, 1)
    with pytest.raises(ValueError, match="constante"):
        moran_local(np.ones(16), W, 9, 1, 0.05)
    with pytest.raises(ValueError, match="au moins 4"):
        moran_global(np.arange(3.0), np.eye(3), 9, 1)
