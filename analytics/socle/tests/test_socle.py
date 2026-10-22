import math

import numpy as np
import pandas as pd
import pytest

import comptages
from socle.__main__ import main
from socle.base import lignes
from socle.registre import ANALYSES, charger


def test_les_lignes_suivent_l_ordre_de_la_table_et_les_manquants_deviennent_null():
    resultat = pd.DataFrame(
        {
            "valeur": pd.Series([1.5, np.nan], dtype="float64"),
            "nom": ["a", None],
            "effectif": pd.Series([3, pd.NA], dtype="Int64"),
            "date": pd.to_datetime(["2024-01-01", None]),
            "retenu": [True, False],
        }
    )
    sortie = lignes(resultat, ("nom", "effectif", "valeur", "retenu", "date"))

    assert sortie[0] == ("a", 3, 1.5, True, pd.Timestamp("2024-01-01"))
    assert sortie[1] == (None, None, None, False, None)
    for ligne in sortie:
        for valeur in ligne:
            # Des types Python ou datetime : jamais de scalaire numpy ni de NaN.
            assert not isinstance(valeur, np.generic)
            assert not (isinstance(valeur, float) and math.isnan(valeur))


@pytest.mark.parametrize(
    "colonnes",
    [("nom",), ("nom", "valeur", "autre"), ("nom", "nom")],
)
def test_un_resultat_qui_ne_correspond_pas_a_sa_table_est_refuse(colonnes):
    resultat = pd.DataFrame({"nom": ["a"], "valeur": [1]})
    with pytest.raises(ValueError, match="colonnes"):
        lignes(resultat, colonnes)


def test_chaque_analyse_du_registre_est_declaree_par_son_module():
    for nom in ANALYSES:
        analyse = charger(nom)
        assert analyse.nom == nom
        assert analyse.table == f"analytics_{nom}"
        assert analyse.version
    assert charger("comptages") is comptages.ANALYSE


def test_une_analyse_inconnue_est_refusee_sans_toucher_a_la_base(capsys):
    assert main(["inconnue"]) == 2
    assert "analyse inconnue : inconnue" in capsys.readouterr().err
    assert main([]) == 2
    assert "comptages" in capsys.readouterr().err
