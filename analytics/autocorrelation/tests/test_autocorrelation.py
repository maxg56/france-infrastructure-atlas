import numpy as np
import pandas as pd
import pytest

import autocorrelation
from autocorrelation.tests.grilles import grille


def jeu(solaire: bool = True) -> pd.DataFrame:
    """36 départements de 1 000 km² sur une grille 6 x 6 : l'éolien au nord-ouest.

    La puissance éolienne décroît de 30 % par case d'éloignement du coin
    (0, 0) ; le
    solaire suit un motif sans structure spatiale (écart déterministe).
    """
    codes, voisins = grille(6, 6, reine=True)
    lignes = []
    for i, code in enumerate(codes):
        r, c = divmod(i, 6)
        lignes.append(
            {
                "departement": code,
                "superficie_km2": 1000.0,
                "voisins": voisins[code],
                "eolien_mw": 400 * 0.7 ** (r + c),
                "solaire_mw": float((i * 37) % 11 * 10) if solaire else np.nan,
            }
        )
    return pd.DataFrame(lignes, columns=list(autocorrelation.LUES))


def calculer(donnees: pd.DataFrame) -> pd.DataFrame:
    return autocorrelation.autocorrelation(donnees, **autocorrelation.PARAMETRES)


def test_zones_chaudes_et_froides_de_l_eolien():
    resultat = calculer(jeu()).set_index("departement")
    assert list(calculer(jeu()).columns) == list(autocorrelation.COLONNES)
    assert len(resultat) == 36 and resultat["voisins"].tolist()[:2] == [3, 5]
    # MW pour 1 000 km².
    assert resultat.loc["00", "eolien_densite"] == 400
    assert resultat.loc["35", "eolien_densite"] == pytest.approx(400 * 0.7**10)
    # Le coin nord-ouest est chaud, le sud-est froid.
    assert resultat.loc["00", "eolien_zone"] == "chaud"
    assert resultat.loc["35", "eolien_zone"] == "froid"
    assert set(resultat["eolien_zone"]) <= {"chaud", "froid", "non-significatif"}
    # Un indice global, répété sur chaque ligne, fortement positif.
    assert (resultat["eolien_moran_i"] == resultat["eolien_moran_i"].iloc[0]).all()
    assert resultat["eolien_moran_i"].iloc[0] > 0.5 and resultat["eolien_moran_p"].iloc[0] < 0.01


def test_sans_structure_spatiale_pas_de_zone_globale():
    resultat = calculer(jeu())
    assert resultat["solaire_moran_p"].iloc[0] > 0.05
    assert resultat["solaire_p"].between(0, 1, inclusive="right").all()


def test_une_filiere_sans_donnee_publiee_reste_vide():
    resultat = calculer(jeu(solaire=False))
    for suffixe in ("densite", "lisa", "p", "zone", "moran_i", "moran_p"):
        assert resultat[f"solaire_{suffixe}"].isna().all(), suffixe
    assert resultat["eolien_zone"].notna().all()


def test_reproductible():
    pd.testing.assert_frame_equal(calculer(jeu()), calculer(jeu()))


def test_densite_rapportee_a_la_superficie():
    donnees = jeu()
    donnees.loc[0, "superficie_km2"] = 4000.0
    assert calculer(donnees).loc[0, "eolien_densite"] == pytest.approx(100)
