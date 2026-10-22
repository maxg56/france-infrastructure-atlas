import math

import numpy as np
import pandas as pd
import pytest

import regroupements

# Un degré de latitude sur la sphère de la distance du grand cercle, en mètres.
DEGRE_M = 2 * math.pi * regroupements.RAYON_TERRE_M / 360


def installation(
    id_, filiere, lon, lat, puissance=10.0, departement="80", nom="Somme", region="32"
):
    return {
        "id": id_,
        "filiere": filiere,
        "puissance_mw": puissance,
        "departement": departement,
        "departement_nom": nom,
        "region": region,
        "lon": lon,
        "lat": lat,
    }


def le_long_du_meridien(prefixe, filiere, n, ecart_m, lat0=50.0, lon=2.0, **attributs):
    """n installations alignées vers le nord, espacées de ``ecart_m``."""
    return [
        installation(f"{prefixe}-{i}", filiere, lon, lat0 + i * ecart_m / DEGRE_M, **attributs)
        for i in range(n)
    ]


def calculer(lignes, **parametres) -> pd.DataFrame:
    donnees = pd.DataFrame(lignes, columns=list(regroupements.LUES))
    return regroupements.regroupements(donnees, **(regroupements.PARAMETRES | parametres))


def test_le_rayon_est_en_metres_de_proche_en_proche():
    # Trois installations espacées de 4,9 km : un regroupement (chaînage) ;
    # espacées de 5,1 km : aucune n'a de voisine dans le rayon.
    proches = calculer(le_long_du_meridien("a", "eolien", 3, 4_900))
    assert len(proches) == 1 and proches.loc[0, "installations"] == 3
    # Le centre est l'installation du milieu ; la plus éloignée est à 4,9 km.
    assert proches.loc[0, "rayon_km"] == pytest.approx(4.9, rel=1e-6)
    assert calculer(le_long_du_meridien("b", "eolien", 3, 5_100)).empty


def test_le_rayon_ne_depend_pas_de_la_latitude():
    # 4,9 km d'est en ouest à 50° de latitude : 0,0685° de longitude, plus
    # que 4,9 km de latitude (0,0441°) ; même résultat que vers le nord.
    ecart = 4_900 / (DEGRE_M * math.cos(math.radians(50)))
    lignes = [installation(f"c-{i}", "eolien", 2.0 + i * ecart, 50.0) for i in range(3)]
    assert calculer(lignes).loc[0, "rayon_km"] == pytest.approx(4.9, rel=1e-3)
    lignes = [installation(f"d-{i}", "eolien", 2.0 + i * ecart * 1.05, 50.0) for i in range(3)]
    assert calculer(lignes).empty


def test_installations_d_une_meme_commune_et_bruit():
    lignes = [
        # Trois installations au centre d'une même commune (registre ODRE).
        *[installation(f"m-{i}", "eolien", 3.0, 49.5, puissance=12.0) for i in range(3)],
        # Deux seulement ailleurs : en dessous de l'effectif minimal.
        *[installation(f"n-{i}", "eolien", 4.0, 48.0) for i in range(2)],
        # Une isolée.
        installation("o", "eolien", 1.0, 47.0),
    ]
    resultat = calculer(lignes)
    assert len(resultat) == 1
    r = resultat.iloc[0]
    assert r["installations"] == 3 and r["puissance_mw"] == 36
    assert r["rayon_km"] == pytest.approx(0, abs=1e-9)
    assert r["geom"] == "SRID=4326;POINT(3.000000 49.500000)"


def test_les_filieres_ne_se_melangent_pas_et_sont_numerotees_par_puissance():
    lignes = [
        *le_long_du_meridien("e", "eolien", 3, 1_000, puissance=5.0),
        *le_long_du_meridien(
            "f",
            "eolien",
            4,
            1_000,
            lat0=45.0,
            puissance=20.0,
            nom="Drôme",
            departement="26",
            region="84",
        ),
        # Des panneaux au même endroit que le premier parc éolien.
        *le_long_du_meridien("s", "solaire", 3, 1_000, puissance=1.0),
    ]
    resultat = calculer(lignes).set_index("regroupement")
    assert list(resultat.columns) == list(regroupements.COLONNES[1:])
    assert list(resultat.index) == ["eolien-1", "eolien-2", "solaire-1"]
    assert resultat.loc["eolien-1", "libelle"] == "Regroupement éolien 1 · Drôme"
    assert (
        resultat.loc["eolien-1", "departement"] == "26"
        and resultat.loc["eolien-1", "region"] == "84"
    )
    assert resultat.loc["eolien-1", "puissance_mw"] == 80
    assert resultat.loc["eolien-2", "libelle"] == "Regroupement éolien 2 · Somme"
    assert resultat.loc["solaire-1", "libelle"] == "Regroupement solaire 1 · Somme"
    assert resultat["filiere"].tolist() == ["eolien", "eolien", "solaire"]


def test_le_centre_est_pondere_par_la_puissance():
    # 30 MW au sud, 10 MW au nord à 4 km : le centre est au quart du chemin.
    lignes = [
        installation("p-1", "eolien", 2.0, 50.0, puissance=30.0),
        installation("p-2", "eolien", 2.0, 50.0, puissance=30.0),
        installation("p-3", "eolien", 2.0, 50.0 + 4_000 / DEGRE_M, puissance=20.0),
    ]
    lon, lat = regroupements.centre(pd.DataFrame(lignes))
    assert lon == pytest.approx(2.0)
    assert (lat - 50.0) * DEGRE_M == pytest.approx(1_000, rel=1e-4)
    # Une puissance inconnue compte pour la moyenne des connues.
    lignes[2]["puissance_mw"] = np.nan
    _, lat = regroupements.centre(pd.DataFrame(lignes))
    assert (lat - 50.0) * DEGRE_M == pytest.approx(4_000 / 3, rel=1e-4)


def test_sans_puissance_connue():
    lignes = le_long_du_meridien("q", "solaire", 3, 2_000, puissance=np.nan)
    r = calculer(lignes).iloc[0]
    assert math.isnan(r["puissance_mw"]) and r["rayon_km"] == pytest.approx(2.0, rel=1e-6)


def test_le_departement_principal_est_celui_de_la_plus_grande_puissance():
    lignes = [
        installation("r-1", "eolien", 2.0, 50.0, puissance=10.0, departement="80", nom="Somme"),
        installation("r-2", "eolien", 2.0, 50.01, puissance=10.0, departement="80", nom="Somme"),
        installation(
            "r-3", "eolien", 2.0, 50.02, puissance=50.0, departement="62", nom="Pas-de-Calais"
        ),
    ]
    assert calculer(lignes).loc[0, "departement"] == "62"


def test_sans_installation_et_parametres_invalides():
    vide = calculer([])
    assert vide.empty and list(vide.columns) == list(regroupements.COLONNES)
    with pytest.raises(ValueError, match="rayon positif"):
        regroupements.etiquettes(np.array([1.0]), np.array([1.0]), 0, 3)


def test_le_resultat_est_reproductible():
    rng = np.random.default_rng(31)
    lignes = [
        installation(f"t-{i:03d}", "eolien", 2 + rng.random(), 50 + rng.random() * 0.5)
        for i in range(200)
    ]
    pd.testing.assert_frame_equal(calculer(lignes), calculer(list(reversed(lignes))))
