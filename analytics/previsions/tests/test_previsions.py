import numpy as np
import pandas as pd
import pytest

import previsions
from previsions.modeles import PAR_NOM, prevoir

ANNEES = np.arange(2008, 2025)


def serie(valeurs, annees=ANNEES) -> pd.Series:
    return pd.Series(np.asarray(valeurs, dtype=float), index=pd.Index(annees, name="annee"))


def points(*series: tuple[str, str, str, pd.Series]) -> pd.DataFrame:
    """Points publiés au format de published_series_points."""
    return pd.DataFrame(
        [
            (nom, territoire, str(annee), cle, valeur)
            for nom, territoire, cle, valeurs in series
            for annee, valeur in valeurs.items()
        ],
        columns=list(previsions.ENTREE),
    )


def prevoir_une(valeurs: pd.Series, **parametres) -> dict:
    parametres = {
        "horizon": previsions.HORIZON,
        "plis_minimum": previsions.PLIS_MINIMUM,
        "gain_minimal": previsions.GAIN_MINIMAL,
    } | parametres
    return previsions.prevoir_serie(valeurs, **parametres)


def test_une_tendance_lineaire_bruitee_est_prevue_et_sa_pente_retrouvee():
    rng = np.random.default_rng(29)
    vraie = lambda a: 1000 + 40 * (a - 2008)  # noqa: E731
    ligne = prevoir_une(serie(vraie(ANNEES) + rng.normal(0, 8, len(ANNEES))))

    assert ligne["statut"] == previsions.PREVISION
    assert ligne["modele"] != "naif"
    assert ligne["points"] == 17
    assert (ligne["premiere_annee"], ligne["derniere_annee"]) == (2008, 2024)
    # La baseline accuse un an de pente à chaque pli ; le modèle retenu, le bruit seul.
    assert ligne["mae_baseline"] == pytest.approx(40, rel=0.3)
    assert ligne["mae"] < 0.5 * ligne["mae_baseline"]
    assert [p["annee"] for p in ligne["projection"]] == [2025, 2026, 2027]
    for p in ligne["projection"]:
        assert p["bas95"] <= p["bas80"] <= p["valeur"] <= p["haut80"] <= p["haut95"]
        assert p["bas95"] <= vraie(p["annee"]) <= p["haut95"]
        assert p["valeur"] == pytest.approx(vraie(p["annee"]), abs=25)


def test_une_tendance_exacte_est_prolongee_par_le_modele_le_plus_simple():
    ligne = prevoir_une(serie(500 + 10 * (ANNEES - 2008)))

    assert ligne["statut"] == previsions.PREVISION
    # Linéaire, polynôme et Holt ont tous une erreur nulle : le plus simple l'emporte.
    assert ligne["modele"] == "lineaire"
    assert ligne["mae"] == 0
    assert [p["valeur"] for p in ligne["projection"]] == [670, 680, 690]


def test_une_serie_constante_garde_la_baseline():
    ligne = prevoir_une(serie(np.full(len(ANNEES), 1234.0)))

    assert ligne["statut"] == previsions.REPLI
    assert ligne["modele"] == "naif"
    assert ligne["mae"] == ligne["mae_baseline"] == 0
    assert [p["valeur"] for p in ligne["projection"]] == [1234.0] * 3


def test_un_modele_qui_ne_bat_pas_nettement_la_baseline_n_est_pas_retenu():
    rng = np.random.default_rng(3)
    valeurs = serie(1000 + 40 * (ANNEES - 2008) + rng.normal(0, 8, len(ANNEES)))

    assert prevoir_une(valeurs)["statut"] == previsions.PREVISION
    # Le gain exigé est impossible : la baseline reste.
    ligne = prevoir_une(valeurs, gain_minimal=1)
    assert ligne["statut"] == previsions.REPLI
    assert ligne["modele"] == "naif"
    assert ligne["mae"] == ligne["mae_baseline"]


@pytest.mark.parametrize(
    ("maes", "retenu"),
    [
        # Moins de 10 % de mieux que la baseline : pas de prévision.
        ({"naif": 100, "lineaire": 95}, "naif"),
        ({"naif": 100, "lineaire": 50}, "lineaire"),
        # Holt fait un peu mieux que la droite, pas assez pour la préférer.
        ({"naif": 100, "lineaire": 50, "holt": 47}, "lineaire"),
        ({"naif": 100, "lineaire": 50, "holt": 40}, "holt"),
        # Un modèle écarté (échec d'ajustement) n'est pas candidat.
        ({"naif": 100, "polynome2": 30}, "polynome2"),
    ],
)
def test_la_selection_prefere_la_baseline_puis_le_modele_le_plus_simple(maes, retenu):
    resultats = {nom: {"mae": mae} for nom, mae in maes.items()}
    assert previsions.selectionner(resultats, gain_minimal=0.1) == retenu


def test_une_serie_trop_courte_n_a_pas_de_prevision():
    ligne = prevoir_une(serie([1, 2, 3, 4], annees=np.arange(2021, 2025)))

    assert ligne["statut"] == previsions.INSUFFISANT
    assert ligne["modele"] is None
    assert ligne["plis"] == 0
    assert ligne["mae"] is None
    assert ligne["modeles"] == []
    assert ligne["projection"] == []
    assert ligne["points"] == 4


@pytest.mark.parametrize(
    ("annees", "attendus"),
    [
        # 6 points : 3 plis pour la baseline et la droite seulement.
        (np.arange(2019, 2025), ["naif", "lineaire"]),
        (np.arange(2016, 2025), ["naif", "lineaire", "polynome2"]),
        (np.arange(2013, 2025), ["naif", "lineaire", "polynome2", "holt"]),
        (np.arange(2011, 2025), ["naif", "lineaire", "polynome2", "holt", "arima"]),
        # Une année manquante : Holt et ARIMA supposent des années consécutives.
        (np.delete(np.arange(2008, 2025), 5), ["naif", "lineaire", "polynome2"]),
    ],
)
def test_les_modeles_candidats_dependent_du_nombre_de_points(annees, attendus):
    assert [m.nom for m in previsions.candidats(annees, plis_minimum=3)] == attendus


def test_les_modeles_sont_juges_sur_les_memes_plis():
    rng = np.random.default_rng(5)
    ligne = prevoir_une(serie(200 + 5 * (ANNEES - 2008) + rng.normal(0, 3, len(ANNEES))))

    # ARIMA demande 10 points : les 7 dernières années sont prévues par chacun.
    assert ligne["plis"] == 7
    assert [m["modele"] for m in ligne["modeles"]] == [
        "naif",
        "lineaire",
        "polynome2",
        "holt",
        "arima",
    ]
    for m in ligne["modeles"]:
        assert set(m) == {"modele", "mae", "rmse", "mape", "couverture80", "couverture95"}
        assert m["rmse"] >= m["mae"]


def test_le_walk_forward_ne_voit_jamais_l_annee_qu_il_prevoit():
    # Droite exacte, puis un choc la dernière année : seul le dernier pli se trompe,
    # de la hauteur du choc ; un modèle qui aurait vu l'année prévue l'aurait suivi.
    valeurs = 100 + 2.0 * (ANNEES - 2008)
    valeurs[-1] += 70
    modele = PAR_NOM["lineaire"]
    plis, resultats = previsions.backtester([modele], ANNEES, valeurs)

    assert plis == len(ANNEES) - modele.minimum
    assert resultats["lineaire"]["mae"] == pytest.approx(70 / plis)


def test_les_trous_ne_sont_pas_combles_et_comptent_dans_l_horizon():
    annees = np.array([2015, 2016, 2017, 2019, 2020, 2021, 2022, 2023])
    ligne = prevoir_une(serie(10 + 3 * (annees - 2015), annees=annees))

    assert ligne["points"] == 8
    assert [m["modele"] for m in ligne["modeles"]] == ["naif", "lineaire"]
    # La pente est par année, lacune comprise.
    assert [p["valeur"] for p in ligne["projection"]] == [37, 40, 43]


def test_les_metriques_du_backtest():
    reel = np.array([100.0, 200.0, 400.0])
    prevu = np.array([110.0, 180.0, 400.0])
    bornes = {0.8: (np.array([105, 150, 390]), np.array([115, 250, 410]))}
    s = previsions.scores(reel, prevu, bornes)

    assert s["mae"] == pytest.approx(10)
    assert s["rmse"] == pytest.approx(np.sqrt((100 + 400) / 3))
    assert s["mape"] == pytest.approx((0.1 + 0.1 + 0) / 3)
    assert s["couverture80"] == pytest.approx(2 / 3)
    # Une valeur réelle nulle rend la MAPE indéfinie : elle est absente, pas infinie.
    assert previsions.scores(np.array([0.0, 1.0]), np.array([1.0, 1.0]), {})["mape"] is None


@pytest.mark.parametrize(
    ("nom", "generer"),
    [
        ("naif", lambda rng, a: 500 + np.cumsum(rng.normal(0, 5, len(a)))),
        ("lineaire", lambda rng, a: 100 + 3 * (a - a[0]) + rng.normal(0, 5, len(a))),
    ],
)
def test_les_intervalles_couvrent_la_proportion_annoncee(nom, generer):
    # Sur des séries conformes à leur hypothèse, la valeur suivante tombe dans
    # l'intervalle à 80 % et à 95 % dans la proportion attendue.
    rng = np.random.default_rng(11)
    annees = np.arange(2010, 2023)
    dedans = {0.8: 0, 0.95: 0}
    essais = 400
    for _ in range(essais):
        y = generer(rng, annees)
        p = prevoir(PAR_NOM[nom], annees[:-1], y[:-1], annees[-1:], previsions.NIVEAUX)
        for niveau in dedans:
            bas, haut = p.bornes[niveau]
            dedans[niveau] += bool(bas[0] <= y[-1] <= haut[0])
    assert dedans[0.8] / essais == pytest.approx(0.8, abs=0.05)
    assert dedans[0.95] / essais == pytest.approx(0.95, abs=0.03)


def test_une_quantite_ne_devient_jamais_negative():
    ligne = prevoir_une(serie(np.maximum(0, 160 - 10 * (ANNEES - 2008))))

    assert all(v >= 0 for p in ligne["projection"] for k, v in p.items() if k != "annee")


def test_le_total_et_chaque_filiere_sont_prevus_par_territoire():
    solaire = serie(10 * (ANNEES - 2007))
    eolien = serie(np.full(len(ANNEES), 50.0))
    jeu = points(
        ("production-electrique", "84", "solaire", solaire),
        ("production-electrique", "84", "eolien", eolien),
        ("consommation-electrique", "", "", serie(np.full(len(ANNEES), 7.0))),
    )
    # Une période non annuelle n'est pas une année de la série.
    jeu.loc[len(jeu)] = ("consommation-electrique", "", "2024-06", "", 1.0)
    resultat = previsions.prevoir_series(jeu)

    assert list(resultat.columns) == list(previsions.COLONNES)
    cles = list(resultat[["serie", "territoire", "cle"]].itertuples(index=False, name=None))
    assert cles == [
        ("consommation-electrique", "", ""),
        ("production-electrique", "84", ""),
        ("production-electrique", "84", "eolien"),
        ("production-electrique", "84", "solaire"),
    ]
    lignes = resultat[resultat["serie"] == "production-electrique"].set_index("cle")
    # Total = somme des filières, comme la courbe du dashboard.
    assert lignes.loc["", "projection"][0]["valeur"] == 230
    assert lignes.loc["solaire", "projection"][0]["valeur"] == 180
    assert lignes.loc["eolien", "statut"] == previsions.REPLI
    assert (resultat["points"] == 17).all()


def test_le_resultat_correspond_a_sa_table():
    jeu = points(("parc-installe", "", "solaire", serie(10 * (ANNEES - 2007))))
    resultat = previsions.calculer(jeu, **previsions.ANALYSE.parametres)

    assert list(resultat.columns) == list(previsions.ANALYSE.colonnes)
    projection = resultat.loc[0, "projection"]
    assert projection.obj[0]["annee"] == 2025


def test_sans_donnees_publiees_le_resultat_est_vide():
    vide = pd.DataFrame(columns=list(previsions.ENTREE))
    resultat = previsions.calculer(vide, **previsions.ANALYSE.parametres)

    assert resultat.empty
    assert list(resultat.columns) == list(previsions.COLONNES)
