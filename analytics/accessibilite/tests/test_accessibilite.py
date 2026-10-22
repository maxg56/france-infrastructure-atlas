import math

import numpy as np
import pandas as pd
import pytest

import accessibilite


def ligne(code: str, gare_m, aeroport_m, port_m, departement: str = "35") -> dict:
    """Une commune comme ``lire`` la renvoie (distances en mètres, None : couche absente)."""
    return {
        "code": code,
        "nom": f"Commune {code}",
        "departement": departement,
        "gare_nom": None if gare_m is None else f"Gare de {code}",
        "gare_distance_m": gare_m,
        "aeroport_nom": None if aeroport_m is None else "Aéroport",
        "aeroport_distance_m": aeroport_m,
        "port_nom": None if port_m is None else "Port",
        "port_distance_m": port_m,
    }


def calculer(lignes: list[dict]) -> pd.DataFrame:
    donnees = pd.DataFrame(lignes, columns=list(accessibilite.LUES))
    distances = [c for c in accessibilite.LUES if c.endswith("_distance_m")]
    donnees[distances] = donnees[distances].astype("float64")
    return accessibilite.accessibilite(donnees, **accessibilite.PARAMETRES)


def test_distances_en_km_et_score_aux_cas_connus():
    resultat = calculer(
        [
            # Tout à distance nulle : 100.
            ligne("00001", 0, 0, 0),
            # Gare à mi-distance de référence (10 km sur 20), aéroport et port
            # à 25 km sur 100 : (50 + 75 + 75) / 3.
            ligne("00002", 10_000, 25_000, 25_000),
            # Au-delà des références : 0, jamais négatif.
            ligne("00003", 45_000, 300_000, 150_000),
        ]
    ).set_index("commune")

    assert list(calculer([ligne("1", 0, 0, 0)]).columns) == list(accessibilite.COLONNES)
    assert resultat.loc["00002", "distance_gare_km"] == 10
    assert resultat.loc["00002", "distance_aeroport_km"] == 25
    assert resultat.loc["00002", "gare"] == "Gare de 00002"
    assert resultat.loc["00002", "nom"] == "Commune 00002 (35)"
    assert resultat["score"].tolist() == pytest.approx([100, 200 / 3, 0])
    assert resultat["equipements"].tolist() == [3, 3, 3]


def test_le_score_decroit_avec_la_distance():
    distances = np.linspace(0, 30_000, 31)
    resultat = calculer([ligne(f"{i:05d}", d, 50_000, 50_000) for i, d in enumerate(distances)])
    assert resultat["score"].is_monotonic_decreasing
    assert resultat["score"].between(0, 100).all()


def test_une_couche_absente_n_entre_pas_dans_le_score():
    # Aucun port publié : le score est la moyenne de la gare et de l'aéroport.
    resultat = calculer([ligne("00001", 10_000, 50_000, None), ligne("00002", 0, 0, None)])
    assert resultat["distance_port_km"].isna().all() and resultat["port"].isna().all()
    assert resultat["score"].tolist() == pytest.approx([50, 100])
    assert resultat["equipements"].tolist() == [2, 2]


def test_sans_aucun_equipement_le_score_est_nul():
    resultat = calculer([ligne("00001", None, None, None)])
    assert math.isnan(resultat.loc[0, "score"]) and resultat.loc[0, "equipements"] == 0


def test_une_distance_de_reference_doit_etre_positive():
    with pytest.raises(ValueError, match="doit être positive"):
        accessibilite.sous_score(pd.Series([1.0]), 0)
