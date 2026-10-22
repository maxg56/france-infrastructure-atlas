from pathlib import Path

import pandas as pd

import comptages

DONNEES = Path(__file__).parent / "donnees"


def lire_jeu() -> pd.DataFrame:
    # Les codes INSEE sont du texte : « 01 » ou « 2A » ne sont pas des nombres.
    return pd.read_csv(DONNEES / "infrastructures.csv", dtype=str)


def test_compte_chaque_couche_par_departement():
    resultat = comptages.compter(lire_jeu())

    assert list(resultat.columns) == list(comptages.COLONNES)
    lignes = {
        (r.layer, r.region, r.departement): r.count
        for r in resultat.fillna("hors territoire").itertuples()
    }
    assert lignes == {
        ("gares", "84", "69"): 1,
        ("gares", "hors territoire", "hors territoire"): 2,
        ("ports", "53", "29"): 1,
        ("production", "11", "75"): 1,
        ("production", "84", "38"): 1,
        ("production", "84", "69"): 2,
    }


def test_aucun_objet_n_est_perdu():
    jeu = lire_jeu()
    assert comptages.compter(jeu)["count"].sum() == len(jeu)


def test_sans_donnees_publiees_le_resultat_est_vide():
    vide = pd.DataFrame(columns=list(comptages.CLES), dtype=str)
    resultat = comptages.compter(vide)
    assert resultat.empty
    assert list(resultat.columns) == list(comptages.COLONNES)
