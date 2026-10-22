import numpy as np
import pandas as pd
import pytest

import regression

# Effets connus (échelle des logarithmes) : la capacité croît avec la
# superficie, décroît avec la densité de population ; les sites industriels
# n'y sont pour rien.
VRAIS = {"log_superficie": 1.2, "log_densite_population": -0.8, "log_industrie_densite": 0.0}
CONSTANTE = -3.0


def jeu(n: int = 80, graine: int = 7, bruit: float = 0.3) -> pd.DataFrame:
    """Données par département, comme ``lire`` les renvoie, tirées du modèle connu."""
    alea = np.random.default_rng(graine)
    superficie = np.exp(alea.normal(np.log(5500), 0.35, n))
    densite = np.exp(alea.normal(np.log(80), 0.9, n))
    industrie = alea.poisson(superficie / 1000 * 0.8)
    cible = (
        CONSTANTE
        + VRAIS["log_superficie"] * np.log(superficie)
        + VRAIS["log_densite_population"] * np.log(densite)
        + VRAIS["log_industrie_densite"] * np.log1p(industrie / superficie * 1000)
        + alea.normal(0, bruit, n)
    )
    return pd.DataFrame(
        {
            "departement": [f"{i + 1:02d}" for i in range(n)],
            "superficie_km2": superficie,
            "population": np.round(densite * superficie),
            "annee_population": "2021",
            "capacite_mw": np.expm1(cible).clip(min=0),
            "installations": np.round(np.expm1(cible).clip(min=0) / 12) + 1,
            "installations_sans_puissance": 0.0,
            "industrie": industrie.astype(float),
        }
    )


# Moins de répétitions de la validation croisée que le calcul de référence :
# les tests restent rapides, la méthode est la même.
PARAMETRES = {**regression.PARAMETRES, "repetitions": 2}


def calculer(donnees: pd.DataFrame) -> pd.DataFrame:
    return regression.regression(donnees, **PARAMETRES)


def ajuster(donnees: pd.DataFrame) -> regression.Regression:
    return regression.ajuster(donnees, **PARAMETRES)


def test_une_ligne_par_departement_dans_l_ordre_de_la_table():
    donnees = jeu()
    resultat = calculer(donnees)

    assert list(resultat.columns) == list(regression.COLONNES)
    assert resultat["departement"].is_unique and len(resultat) == len(donnees)
    assert resultat["influent"].dtype == bool
    assert (resultat["levier"].between(0, 1)).all() and (resultat["distance_cook"] >= 0).all()
    # Densités dérivées des données lues.
    premier = donnees.iloc[0]
    ligne = resultat.set_index("departement").loc[premier["departement"]]
    assert ligne["densite_population"] == pytest.approx(
        premier["population"] / premier["superficie_km2"]
    )
    assert ligne["industrie_densite"] == pytest.approx(
        premier["industrie"] / premier["superficie_km2"] * 1000
    )


def test_le_mco_retrouve_les_effets_du_jeu():
    r = ajuster(jeu())
    ecarts_types = r.preparees[list(regression.VARIABLES)].std(ddof=0)
    for variable, vrai in VRAIS.items():
        # Coefficient standardisé ramené à l'unité de la variable.
        estime = r.ajuste.params[variable] / ecarts_types[variable]
        assert estime == pytest.approx(vrai, abs=0.15), variable
    intervalles = r.ajuste.conf_int()
    assert (
        intervalles.loc["log_industrie_densite", 0]
        < 0
        < intervalles.loc["log_industrie_densite", 1]
    )
    assert r.ajuste.pvalues["log_superficie"] < 0.001
    assert r.ajuste.rsquared_adj > 0.8


def test_residus_et_predictions_se_recomposent():
    resultat = calculer(jeu())
    # Résidu et prédiction sur l'échelle log(1 + MW) redonnent l'observé.
    reconstruit = np.log1p(resultat["capacite_predite_mw"]) + resultat["residu"]
    assert np.allclose(reconstruit, np.log1p(resultat["capacite_mw"]), atol=1e-9)
    # Avec une constante, les résidus du MCO sont centrés.
    assert resultat["residu"].mean() == pytest.approx(0, abs=1e-9)
    for colonne in ("r2_ajuste", "r2_validation"):
        assert (resultat[colonne] == resultat[colonne].iloc[0]).all()


def test_un_departement_aberrant_est_signale_influent():
    donnees = jeu()
    # Un département à fort levier (très dense) dont la capacité contredit le modèle.
    donnees.loc[0, "population"] = donnees.loc[0, "superficie_km2"] * 5000
    donnees.loc[0, "capacite_mw"] = 5000.0
    resultat = calculer(donnees).set_index("departement")

    assert resultat.loc["01", "influent"]
    assert resultat["distance_cook"].idxmax() == "01"
    assert resultat["residu_studentise"].abs().idxmax() == "01"
    assert resultat.loc["01", "residu"] > 0
    # Sans aberration notable, la règle 4 / n ne retient que quelques départements.
    assert resultat["influent"].sum() <= len(resultat) * 0.15


def test_vif_proche_de_1_sans_colinearite_et_eleve_sinon():
    r = ajuster(jeu())
    assert (r.vif < 1.5).all()

    colineaire = jeu()
    # La densité industrielle suit la densité de population : colinéarité forte.
    colineaire["industrie"] = np.round(
        colineaire["population"] / colineaire["superficie_km2"] * colineaire["superficie_km2"] / 400
    )
    facteurs = regression.vif(regression.preparer(colineaire))
    assert facteurs["log_industrie_densite"] > 5 and facteurs["log_densite_population"] > 5


def test_validation_croisee_le_modele_bat_la_moyenne():
    r = ajuster(jeu())
    scores = r.scores
    assert list(scores.index) == ["moyenne", "mco", "ridge", "lasso"]
    assert scores.loc["moyenne", "r2_cv"] < 0.05
    for modele in ("mco", "ridge", "lasso"):
        assert scores.loc[modele, "r2_cv"] > 0.75
        assert scores.loc[modele, "rmse_cv"] < scores.loc["moyenne", "rmse_cv"] / 2
    # Validation hors échantillon un peu moins bonne que l'ajustement.
    assert scores.loc["mco", "r2_cv"] < r.ajuste.rsquared


def test_ridge_et_lasso_retrecissent_les_coefficients():
    coefs = ajuster(jeu()).coefficients
    variables = list(regression.VARIABLES)
    for modele in ("ridge", "lasso"):
        assert coefs.loc[modele, "alpha"] > 0
        assert (
            np.abs(coefs.loc[modele, variables]).sum()
            <= np.abs(coefs.loc["mco", variables]).sum() + 1e-9
        )
    # Le Lasso ramène l'effet nul (sites industriels) à zéro ou presque.
    assert abs(coefs.loc["lasso", "log_industrie_densite"]) < 0.05
    assert np.isnan(coefs.loc["mco", "alpha"])


def test_resume_des_modeles_identique_sur_chaque_ligne():
    resultat = calculer(jeu())
    resumes = [j.obj for j in resultat["modeles"]]
    assert all(r == resumes[0] for r in resumes)
    par_modele = {m["modele"]: m for m in resumes[0]}
    assert list(par_modele) == ["moyenne", "mco", "ridge", "lasso"]
    mco = par_modele["mco"]
    assert set(mco["coefficients"]) == set(regression.VARIABLES)
    assert set(mco["vif"]) == set(mco["p_valeurs"]) == set(regression.VARIABLES)
    bas, haut = mco["intervalles95"]["log_superficie"]
    assert bas < mco["coefficients"]["log_superficie"] < haut
    assert set(mco["diagnostics"]) >= {"r2", "r2_ajuste", "breusch_pagan_p", "jarque_bera_p"}
    assert mco["r2_cv"] == pytest.approx(resultat["r2_validation"].iloc[0], rel=1e-5)
    assert "coefficients" not in par_modele["moyenne"]
    assert par_modele["ridge"]["alpha"] > 0


def test_reproductible():
    donnees = jeu()
    a, b = calculer(donnees), calculer(donnees)
    pd.testing.assert_frame_equal(a.drop(columns="modeles"), b.drop(columns="modeles"))
    assert [j.obj for j in a["modeles"]] == [j.obj for j in b["modeles"]]


def test_heteroscedasticite_detectee():
    donnees = jeu(bruit=0.05)
    alea = np.random.default_rng(3)
    # Bruit proportionnel à la superficie : variance des résidus non constante.
    echelle = (donnees["superficie_km2"] / donnees["superficie_km2"].median()) ** 4
    donnees["capacite_mw"] = np.expm1(
        np.log1p(donnees["capacite_mw"]) + alea.normal(0, 0.4, len(donnees)) * echelle
    ).clip(lower=0)
    d = regression.diagnostics(ajuster(donnees).ajuste)
    assert d["breusch_pagan_p"] < 0.05
    assert regression.diagnostics(ajuster(jeu()).ajuste)["breusch_pagan_p"] > 0.05


def test_departement_sans_population_ecarte():
    donnees = jeu()
    donnees.loc[3, "population"] = np.nan
    donnees.loc[4, "superficie_km2"] = np.nan
    resultat = calculer(donnees)
    assert len(resultat) == len(donnees) - 2
    assert not resultat["departement"].isin(["04", "05"]).any()


def test_zero_capacite_garde_le_departement():
    donnees = jeu()
    donnees.loc[2, ["capacite_mw", "installations"]] = 0.0
    ligne = calculer(donnees).set_index("departement").loc["03"]
    assert ligne["capacite_mw"] == 0 and ligne["capacite_predite_mw"] >= 0


@pytest.mark.parametrize(
    ("colonne", "message"),
    [
        ("capacite_mw", "installations de production"),
        ("industrie", "sites industriels"),
        ("population", "population INSEE"),
    ],
)
def test_source_absente_refusee(colonne, message):
    donnees = jeu()
    donnees[colonne] = np.nan
    with pytest.raises(ValueError, match=message):
        calculer(donnees)


def test_trop_peu_de_departements():
    with pytest.raises(ValueError, match="il en faut 10"):
        calculer(jeu(n=9))


def test_variable_constante_refusee():
    donnees = jeu()
    donnees["industrie"] = 0.0
    with pytest.raises(ValueError, match="constante"):
        calculer(donnees)
