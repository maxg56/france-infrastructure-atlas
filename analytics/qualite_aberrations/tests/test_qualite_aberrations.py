import numpy as np
import pandas as pd
import pytest

import qualite_aberrations as qa

GRAINE = 20261022


def valeurs(x, subcategory="solaire", attribut="puissance_mw", prefixe="s") -> pd.DataFrame:
    x = np.asarray(x, dtype=float)
    return pd.DataFrame(
        {
            "dataset_id": "registre",
            "layer": "production-installations",
            "subcategory": subcategory,
            "attribut": attribut,
            "infrastructure_id": [f"registre:{prefixe}{i}" for i in range(len(x))],
            "nom": [f"Installation {prefixe}{i}" for i in range(len(x))],
            "valeur": x,
        }
    )


def puissances(n=300, mediane=5.0, subcategory="solaire", prefixe="s") -> pd.DataFrame:
    """Puissances log-normales (un ordre de grandeur de dispersion)."""
    rng = np.random.default_rng(GRAINE)
    return valeurs(mediane * 10 ** rng.normal(0, 0.3, n), subcategory, prefixe=prefixe)


def test_le_resultat_a_les_colonnes_de_sa_table():
    resultat = qa.detecter(puissances())
    assert list(resultat.columns) == list(qa.COLONNES)


def test_une_erreur_d_unite_est_detectee_par_les_deux_methodes():
    jeu = puissances()
    jeu.loc[10, "valeur"] *= 1000  # kW saisis comme des MW
    jeu.loc[20, "valeur"] /= 1000
    resultat = qa.detecter(jeu).set_index("infrastructure_id")
    for erreur in ("registre:s10", "registre:s20"):
        assert resultat.loc[erreur, "aberrant_iqr"]
        assert resultat.loc[erreur, "aberrant_if"]
        assert resultat.loc[erreur, "echelle"] == "log"
    # Les bornes de Tukey à 3 IQR ne retiennent que les erreurs injectées.
    assert set(resultat.index[resultat["aberrant_iqr"]]) == {"registre:s10", "registre:s20"}
    assert (resultat["effectif"] == 300).all()


def test_les_bornes_sont_dans_l_unite_de_l_attribut():
    jeu = puissances()
    jeu.loc[0, "valeur"] = 5e4
    ligne = qa.detecter(jeu).set_index("infrastructure_id").loc["registre:s0"]
    log = np.log10(jeu["valeur"])
    q1, q3 = np.percentile(log, [25, 75])
    assert ligne["borne_basse"] == pytest.approx(10 ** (q1 - 3 * (q3 - q1)))
    assert ligne["borne_haute"] == pytest.approx(10 ** (q3 + 3 * (q3 - q1)))
    assert ligne["borne_basse"] < 5 < ligne["borne_haute"] < 5e4


def test_chaque_sous_categorie_est_comparee_a_elle_meme():
    # Des centrales nucléaires mille fois plus puissantes que les installations
    # solaires : normales dans leur sous-catégorie.
    jeu = pd.concat(
        [puissances(), puissances(n=40, mediane=5000, subcategory="nucleaire", prefixe="n")],
        ignore_index=True,
    )
    resultat = qa.detecter(jeu)
    assert not resultat["aberrant_iqr"].any()
    assert set(resultat["effectif"]) <= {300, 40}


def test_un_petit_groupe_ou_un_groupe_degenere_n_est_pas_evalue():
    petit = puissances(n=19, prefixe="p")
    petit.loc[0, "valeur"] = 1e6
    groupes = valeurs([1] * 30 + [2, 3, 40], attribut="nb_groupes", prefixe="g")
    assert qa.detecter(pd.concat([petit, groupes], ignore_index=True)).empty


def test_une_grandeur_avec_des_valeurs_nulles_reste_lineaire():
    rng = np.random.default_rng(GRAINE)
    x = np.concatenate([[0.0], rng.normal(100, 10, 99), [400.0]])
    resultat = qa.detecter(valeurs(x, attribut="altitude_m")).set_index("infrastructure_id")
    assert (resultat["echelle"] == "lineaire").all()
    assert resultat.loc["registre:s100", "aberrant_iqr"]
    assert resultat.loc["registre:s0", "aberrant_iqr"]


def test_le_calcul_est_reproductible():
    jeu = puissances()
    jeu.loc[10, "valeur"] *= 1000
    pd.testing.assert_frame_equal(qa.detecter(jeu), qa.detecter(jeu))


def test_sans_valeur_numerique_le_resultat_est_vide():
    resultat = qa.detecter(pd.DataFrame(columns=list(qa.VALEURS)))
    assert resultat.empty
    assert list(resultat.columns) == list(qa.COLONNES)
