import pandas as pd
import pytest

import qualite_completude as qc


def objets(lignes) -> pd.DataFrame:
    return pd.DataFrame(lignes, columns=list(qc.OBJETS))


JEU = objets(
    [
        ("registre", "production", True, True, ["puissance_mw", "statut"]),
        ("registre", "production", True, True, ["puissance_mw"]),
        ("registre", "production", True, False, []),
        ("registre", "production", True, True, ["puissance_mw", "statut", "exploitant"]),
        ("gares", "rail-gares", False, True, ["code_uic"]),
        ("gares", "rail-gares", False, True, ["code_uic", "trigramme"]),
    ]
)


def test_part_des_objets_qui_renseignent_chaque_champ():
    resultat = qc.mesurer(JEU)
    assert list(resultat.columns) == list(qc.COLONNES)
    parts = {(r.dataset_id, r.attribut): (r.renseignes, r.objets) for r in resultat.itertuples()}
    assert parts == {
        ("gares", "code_uic"): (2, 2),
        ("gares", "departement"): (2, 2),
        ("gares", "trigramme"): (1, 2),
        ("registre", "departement"): (3, 4),
        ("registre", "exploitant"): (1, 4),
        ("registre", "puissance_mw"): (3, 4),
        ("registre", "statut"): (2, 4),
        ("registre", "subcategory"): (4, 4),
    }


def test_le_score_d_une_source_est_la_moyenne_de_ses_champs():
    scores = qc.mesurer(JEU).groupby("dataset_id")["score_source"].unique()
    assert list(scores["registre"]) == [pytest.approx((3 / 4 + 1 / 4 + 3 / 4 + 2 / 4 + 1) / 5)]
    # La sous-catégorie, jamais fournie pour les gares, n'est pas évaluée.
    assert list(scores["gares"]) == [pytest.approx((1 + 1 + 1 / 2) / 3)]


def test_chaque_couche_d_une_source_est_mesuree_a_part():
    jeu = objets(
        [
            ("wikidata", "ports", True, True, ["locode"]),
            ("wikidata", "aeroports", True, True, []),
        ]
    )
    resultat = qc.mesurer(jeu)
    assert set(zip(resultat["layer"], resultat["attribut"], strict=True)) == {
        ("aeroports", "departement"),
        ("aeroports", "subcategory"),
        ("ports", "departement"),
        ("ports", "locode"),
        ("ports", "subcategory"),
    }
    assert (resultat["objets"] == 1).all()


def test_sans_objet_publie_le_resultat_est_vide():
    resultat = qc.mesurer(pd.DataFrame(columns=list(qc.OBJETS)))
    assert resultat.empty
    assert list(resultat.columns) == list(qc.COLONNES)
