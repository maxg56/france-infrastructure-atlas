import math

import numpy as np
import pandas as pd
import pytest
from sklearn.metrics import adjusted_rand_score

import typologie

# Trois profils connus, d'effectifs différents ; chaque département s'écarte
# un peu de son profil (écart déterministe, pas de tirage aléatoire).
PROFILS = {
    # nom : (effectif, superficie, éolien, solaire, gares, industrie, routes km, ports, aéroports)
    "eolien": (14, 6000, 40, 4, 6, 1, 60, 0, 0),
    "industriel": (12, 5000, 3, 5, 15, 12, 250, 1, 0),
    "urbain": (10, 800, 0, 1, 40, 2, 120, 0, 1),
}


def jeu() -> tuple[pd.DataFrame, pd.Series]:
    """Comptages par département, comme ``lire`` les renvoie, et le profil de chacun."""
    lignes, verite = [], {}
    numero = 1
    for nom, (effectif, superficie, *comptes) in PROFILS.items():
        for i in range(effectif):
            ecart = 1 + 0.06 * (i % 4) - 0.04 * (i % 3)
            code = f"{numero:02d}"
            numero += 1
            ligne = {"departement": code, "superficie_km2": superficie * (1 + 0.03 * (i % 5))}
            for colonne, valeur in zip(typologie.LUES[2:], comptes, strict=True):
                presence = colonne in ("ports", "aeroports")
                ligne[colonne] = float(valeur if presence else round(valeur * ecart))
            lignes.append(ligne)
            verite[code] = nom
    return pd.DataFrame(lignes), pd.Series(verite)


def calculer(donnees: pd.DataFrame) -> pd.DataFrame:
    return typologie.typologie(donnees, **typologie.PARAMETRES)


def espace(donnees: pd.DataFrame) -> pd.DataFrame:
    """Les variables où se mesurent les distances, comme dans ``typologie``."""
    standard = typologie.transformer(typologie.variables(donnees))
    return typologie.ponderer(standard, typologie.PARAMETRES["poids_presences"])


def test_retrouve_les_profils_du_jeu_et_les_nomme():
    donnees, verite = jeu()
    resultat = calculer(donnees).set_index("departement")

    assert list(calculer(donnees).columns) == list(typologie.COLONNES)
    assert resultat.index.is_unique and len(resultat) == len(donnees)
    assert resultat["groupe"].nunique() == 3
    assert adjusted_rand_score(verite[resultat.index], resultat["groupe"]) == 1

    libelles = resultat.groupby(verite[resultat.index])["groupe_libelle"].first()
    assert libelles["eolien"].startswith("Profil éolien")
    assert "industriel" in libelles["industriel"] and "portuaire" in libelles["industriel"]
    assert "ferroviaire" in libelles["urbain"] and "aéroportuaire" in libelles["urbain"]
    description = resultat.loc[verite[verite == "urbain"].index[0], "groupe_description"]
    assert description.startswith("Au-dessus de la moyenne nationale (écarts en écarts-types) : ")
    assert "densité de gares de voyageurs (+" in description


def test_les_groupes_sont_numerotes_par_effectif_decroissant():
    donnees, verite = jeu()
    resultat = calculer(donnees).set_index("departement")
    effectifs = resultat["groupe"].value_counts()
    assert effectifs.to_dict() == {"1": 14, "2": 12, "3": 10}
    assert set(verite[resultat.index[resultat["groupe"] == "1"]]) == {"eolien"}


def test_le_resultat_est_reproductible():
    donnees, _ = jeu()
    pd.testing.assert_frame_equal(calculer(donnees), calculer(donnees))


def test_le_decoupage_est_stable_d_une_graine_a_l_autre():
    donnees, _ = jeu()
    p = typologie.PARAMETRES
    rand = typologie.stabilite(espace(donnees), 3, p["graine"], n_init=p["n_init"], graines=10)
    assert len(rand) == 10
    assert rand.min() == 1


def test_la_silhouette_choisit_le_nombre_de_groupes_et_le_coude_est_mesure():
    donnees, _ = jeu()
    essais = typologie.choisir_k(espace(donnees), 3, 8, graine=0, n_init=10)
    assert essais["k"].tolist() == [3, 4, 5, 6, 7, 8]
    assert essais.loc[essais["silhouette"].idxmax(), "k"] == 3
    # L'inertie décroît avec k : le coude se lit sur cette courbe.
    assert essais["inertie"].is_monotonic_decreasing


def test_le_departement_le_plus_typique_est_le_plus_proche_du_centre():
    donnees, _ = jeu()
    resultat = calculer(donnees).set_index("departement")
    distances_de = espace(donnees)
    for _, membres in resultat.groupby("groupe"):
        assert sorted(membres["rang_typique"]) == list(range(1, len(membres) + 1))
        points = distances_de.loc[membres.index]
        distances = np.linalg.norm(points - points.mean(), axis=1)
        assert membres["rang_typique"].iloc[distances.argmin()] == 1
    assert resultat["silhouette"].between(-1, 1).all()


def test_hdbscan_retrouve_les_memes_groupes():
    donnees, verite = jeu()
    resultat = calculer(donnees).set_index("departement")
    classes = resultat["groupe_hdbscan"].dropna()
    assert len(classes) >= 0.8 * len(resultat)
    assert adjusted_rand_score(verite[classes.index], classes) == 1


def test_l_acp_ordonne_les_composantes_par_variance_expliquee():
    donnees, _ = jeu()
    resultat = typologie.acp(typologie.transformer(typologie.variables(donnees)))
    variance = resultat.variance_expliquee
    assert math.isclose(variance.sum(), 1)
    assert variance.is_monotonic_decreasing
    assert list(resultat.poids.index) == list(typologie.VARIABLES)
    assert resultat.coordonnees.shape == (len(donnees), len(variance))


def test_densites_pour_1000_km2_et_presences():
    donnees = pd.DataFrame(
        {
            "departement": ["01", "02", "03"],
            "superficie_km2": [2000.0, 500.0, 0.0],
            "eolien": [10.0, 0.0, 1.0],
            "solaire": [0.0, 1.0, 1.0],
            "gares": [4.0, 2.0, 1.0],
            "industrie": [np.nan, np.nan, np.nan],
            "routes_km": [100.0, 0.0, 1.0],
            "ports": [2.0, 0.0, 1.0],
            "aeroports": [np.nan, np.nan, np.nan],
        }
    )
    brutes = typologie.variables(donnees)
    # Sans superficie, pas de densité : le département est écarté.
    assert brutes.index.tolist() == ["01", "02"]
    assert brutes.loc["01", "eolien_densite"] == 5
    assert brutes.loc["02", "gares_densite"] == 4
    assert brutes.loc["01", "routes_densite"] == 50
    assert brutes["port"].tolist() == [True, False]
    # Source absente : valeurs manquantes, pas des zéros.
    assert brutes["industrie_densite"].isna().all()
    assert brutes["aeroport"].isna().all()


def test_une_source_absente_retire_sa_variable_sans_bloquer_l_analyse():
    donnees, _ = jeu()
    donnees["industrie"] = np.nan
    resultat = calculer(donnees)
    assert resultat["industrie_densite"].isna().all()
    assert not resultat["groupe_description"].str.contains("sites industriels").any()
    assert not resultat["groupe_libelle"].str.contains("industriel").any()


def test_transformation_log_standardisation_et_valeurs_manquantes():
    brutes = pd.DataFrame(
        {
            "eolien_densite": [0.0, 1.0, 3.0, np.nan],
            "solaire_densite": [1.0, 1.0, 1.0, 1.0],
            "gares_densite": [np.nan] * 4,
            "industrie_densite": [0.0, 7.0, 1.0, 0.0],
            "routes_densite": [10.0, 20.0, 30.0, 40.0],
            "port": pd.array([True, False, None, True], dtype="boolean"),
            "aeroport": pd.array([False, False, True, True], dtype="boolean"),
        },
        index=["01", "02", "03", "04"],
    )
    standard = typologie.transformer(brutes)
    # Constante (solaire) ou absente (gares) : retirée.
    assert list(standard.columns) == [
        "eolien_densite",
        "industrie_densite",
        "routes_densite",
        "port",
        "aeroport",
    ]
    assert np.allclose(standard.mean(), 0) and np.allclose(standard.std(ddof=0), 1)
    # Valeur manquante : la médiane nationale de la variable transformée.
    log = np.log1p([0.0, 1.0, 3.0])
    attendu = (np.median(log) - np.mean([*log, np.median(log)])) / np.std([*log, np.median(log)])
    assert math.isclose(standard.loc["04", "eolien_densite"], attendu)
    assert math.isclose(standard.loc["03", "port"], standard.loc["01", "port"])


def test_les_presences_pesent_moins_dans_les_distances():
    donnees, _ = jeu()
    standard = typologie.transformer(typologie.variables(donnees))
    pondere = typologie.ponderer(standard, 0.5)
    assert np.allclose(pondere["port"], standard["port"] * 0.5)
    assert np.allclose(pondere["aeroport"], standard["aeroport"] * 0.5)
    densites = [c for c in standard if c not in ("port", "aeroport")]
    pd.testing.assert_frame_equal(pondere[densites], standard[densites])


def test_nommer_un_groupe_d_apres_son_centre():
    centres = pd.DataFrame(
        {
            "gares_densite": [1.24, -0.8, 0.1, 1.0],
            "port": [0.7, -0.9, 0.2, 0.6],
            "eolien_densite": [-0.6, -0.7, -0.1, 0.0],
            "aeroport": [0.0, 0.3, 0.0, 0.0],
        },
        index=["1", "2", "3", "4"],
    )
    noms = typologie.nommer(centres, seuil=0.5)
    assert noms.loc["1", "groupe_libelle"] == "Profil ferroviaire et portuaire (groupe 1)"
    assert noms.loc["4", "groupe_libelle"] == "Profil ferroviaire et portuaire (groupe 4)"
    assert noms.loc["1", "groupe_description"] == (
        "Au-dessus de la moyenne nationale (écarts en écarts-types) : "
        "densité de gares de voyageurs (+1,2), présence d'un port de commerce (+0,7). "
        "En dessous : densité d'installations éoliennes (-0,6)."
    )
    assert noms.loc["2", "groupe_libelle"] == "Peu d'infrastructures recensées"
    assert noms.loc["3", "groupe_libelle"] == "Profil proche de la moyenne"
    assert noms.loc["3", "groupe_description"] == (
        "Aucune variable ne s'écarte de plus de 0,5 écart-type de la moyenne nationale."
    )


def test_trop_peu_de_departements_ou_de_variables_est_une_erreur():
    donnees, _ = jeu()
    with pytest.raises(ValueError, match="il en faut au moins 3"):
        calculer(donnees.head(2))
    seule = donnees.assign(**{c: np.nan for c in typologie.LUES[3:]})
    with pytest.raises(ValueError, match="variable"):
        calculer(seule)


def test_peu_de_departements_reduit_le_nombre_de_groupes_essayes():
    assert list(typologie.bornes_k(5, 3, 8)) == [3, 4]
    assert list(typologie.bornes_k(3, 3, 8)) == [2]
    donnees, _ = jeu()
    resultat = calculer(donnees.iloc[[0, 1, 15, 16, 30, 31]])
    assert resultat["groupe"].nunique() in (3, 4, 5)
