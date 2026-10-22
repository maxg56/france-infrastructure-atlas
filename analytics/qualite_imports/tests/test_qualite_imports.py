import numpy as np
import pandas as pd
import pytest

import qualite_imports as qi

GRAINE = 20261022


def jobs(volumes, rejetes=0, repares=0, dataset="source-test") -> pd.DataFrame:
    """Un import par semaine avec les compteurs donnés."""
    n = len(volumes)
    return pd.DataFrame(
        {
            "job_id": np.arange(1, n + 1),
            "dataset_id": dataset,
            "debut": pd.date_range("2026-01-05", periods=n, freq="7D", tz="UTC"),
            "imported": np.asarray(volumes, dtype=int),
            "rejected": np.broadcast_to(np.asarray(rejetes, dtype=int), n),
            "repaired": np.broadcast_to(np.asarray(repares, dtype=int), n),
        }
    )


def volumes_stables(n=60, niveau=10_000, bruit=100) -> np.ndarray:
    return np.random.default_rng(GRAINE).normal(niveau, bruit, n).round()


def serie(resultat: pd.DataFrame, indicateur="volume") -> pd.DataFrame:
    return resultat[resultat["indicateur"] == indicateur].reset_index(drop=True)


def premiere_alerte(points: pd.DataFrame, depuis: int) -> int | None:
    alertes = [i for i, r in enumerate(points["regles"]) if r and i >= depuis]
    return alertes[0] if alertes else None


def test_le_resultat_a_les_colonnes_de_sa_table():
    resultat = qi.controler(jobs(volumes_stables()))
    assert list(resultat.columns) == list(qi.COLONNES)
    assert set(resultat["indicateur"]) == {"volume", "taux_rejet", "taux_reparation"}


def test_un_processus_stable_declenche_peu_de_fausses_alertes():
    # 100 séries stables de 60 imports : part des points de surveillance
    # (après les 20 de référence) qui déclenchent une règle. Avec des limites
    # estimées sur 20 points, elle dépasse la valeur théorique (environ 1,7 %
    # pour des limites exactes) : voir le notebook de méthode.
    rng = np.random.default_rng(GRAINE)
    alertes = regle_1 = 0
    for _ in range(100):
        points = serie(qi.controler(jobs(rng.normal(10_000, 100, 60).round())))
        surveillance = points.loc[20:, "regles"]
        alertes += sum(bool(r) for r in surveillance)
        regle_1 += sum("1" in r for r in surveillance)
        assert not points["regle_actuelle"].any()
    assert alertes / 4000 < 0.06
    assert regle_1 / 4000 < 0.015


def test_les_limites_encadrent_le_niveau_du_processus():
    points = serie(qi.controler(jobs(volumes_stables())))
    assert len(points) == 60
    assert points["limite_basse"].iloc[0] < 10_000 < points["limite_haute"].iloc[0]
    # L'intervalle de confiance de sigma contient le vrai écart-type.
    assert points["sigma_bas"].iloc[0] < 100 < points["sigma_haut"].iloc[0]


def test_une_chute_brutale_est_vue_par_le_spc_et_par_la_regle_actuelle():
    volumes = volumes_stables()
    volumes[40:] *= 0.3
    points = serie(qi.controler(jobs(volumes)))
    assert "1" in points.loc[40, "regles"]
    assert points.loc[40, "regle_actuelle"]
    assert points["regle_actuelle"].sum() == 1


def test_une_baisse_progressive_echappe_a_la_regle_actuelle_mais_pas_au_spc():
    volumes = volumes_stables()
    # -2 % par import à partir du 30e : jamais plus de 50 % d'un import à l'autre.
    volumes[30:] *= 0.98 ** np.arange(1, 31)
    points = serie(qi.controler(jobs(volumes)))
    alerte = premiere_alerte(points, depuis=30)
    assert alerte is not None and alerte <= 33
    assert not points["regle_actuelle"].any()


def test_un_petit_decalage_de_niveau_est_detecte_par_les_regles_de_zone():
    volumes = volumes_stables()
    # 1,5 sigma de moins : sous les limites à 3 sigma, une seule règle 1 ne suffit pas.
    volumes[30:] -= 150
    points = serie(qi.controler(jobs(volumes)))
    alerte = premiere_alerte(points, depuis=30)
    assert alerte is not None and alerte <= 40
    declenchees = {r for regles in points.loc[30:, "regles"] for r in regles}
    assert declenchees & {"2", "3", "4", "mm"}
    assert not points["regle_actuelle"].any()


def test_une_hausse_du_taux_de_rejet_est_detectee():
    rng = np.random.default_rng(GRAINE)
    volumes = np.full(50, 10_000)
    rejetes = rng.binomial(10_000, 0.01, 50)
    rejetes[35:] = rng.binomial(10_000, 0.03, 15)
    points = serie(qi.controler(jobs(volumes, rejetes=rejetes)), "taux_rejet")
    assert points.loc[35, "valeur"] == pytest.approx(rejetes[35] / (10_000 + rejetes[35]))
    assert all("1" in r for r in points.loc[35:, "regles"])
    assert sum(bool(r) for r in points.loc[:34, "regles"]) <= 1
    # La règle actuelle ne porte que sur le volume.
    assert points["regle_actuelle"].isna().all()


def test_les_limites_viennent_des_premiers_points_et_l_etendue_mobile():
    volumes = np.array([100, 104, 98, 102, 96, 100, 300, 300])
    points = serie(qi.controler(jobs(volumes), reference=6))
    etendue = np.mean(np.abs(np.diff(volumes[:6])))
    assert points.loc[0, "centre"] == pytest.approx(100)
    assert points.loc[0, "sigma"] == pytest.approx(etendue / 1.128)
    assert points.loc[0, "points_reference"] == 6
    assert "1" in points.loc[6, "regles"]


def test_l_incertitude_des_limites_diminue_avec_l_historique():
    volumes = volumes_stables()
    courte = serie(qi.controler(jobs(volumes[:8])))
    longue = serie(qi.controler(jobs(volumes), reference=60))
    for points in (courte, longue):
        assert (points["sigma_bas"] < points["sigma"]).all()
        assert (points["sigma"] < points["sigma_haut"]).all()
    largeur = lambda p: (p["sigma_haut"] - p["sigma_bas"]).iloc[0] / p["sigma"].iloc[0]  # noqa: E731
    assert largeur(longue) < largeur(courte)
    assert largeur(courte) > 1


def test_un_historique_trop_court_n_a_pas_de_limites():
    points = serie(qi.controler(jobs([100, 120, 90, 30])))
    assert len(points) == 4
    assert points["centre"].isna().all() and points["limite_haute"].isna().all()
    assert (points["points_reference"] == 4).all()
    assert all(r == [] for r in points["regles"])
    # La règle actuelle, elle, ne demande que l'import précédent.
    assert list(points["regle_actuelle"]) == [False, False, False, True]


def test_une_serie_constante_signale_tout_ecart():
    repares = [0] * 25 + [5]
    points = serie(qi.controler(jobs([1000] * 26, repares=repares)), "taux_reparation")
    assert points.loc[0, "sigma"] == 0
    assert all(r == [] for r in points.loc[:24, "regles"])
    assert "1" in points.loc[25, "regles"]


def test_un_taux_sans_denominateur_n_est_pas_un_point():
    resultat = qi.controler(jobs([0, 100, 100, 100, 100, 100], rejetes=[0, 1, 0, 0, 0, 0]))
    assert len(serie(resultat, "volume")) == 6
    assert list(serie(resultat, "taux_rejet")["job_id"]) == [2, 3, 4, 5, 6]
    assert list(serie(resultat, "taux_reparation")["job_id"]) == [2, 3, 4, 5, 6]


def test_chaque_source_a_ses_propres_cartes():
    a = jobs(volumes_stables(), dataset="a")
    b = jobs(volumes_stables(niveau=500, bruit=5)[:30], dataset="b")
    resultat = qi.controler(pd.concat([a, b], ignore_index=True))
    volumes = resultat[resultat["indicateur"] == "volume"]
    assert volumes.groupby("dataset_id").size().to_dict() == {"a": 60, "b": 30}
    centres = volumes.groupby("dataset_id")["centre"].first()
    assert centres["a"] == pytest.approx(10_000, rel=0.01)
    assert centres["b"] == pytest.approx(500, rel=0.01)


def test_sans_import_le_resultat_est_vide():
    resultat = qi.controler(pd.DataFrame(columns=list(qi.JOBS)))
    assert resultat.empty
    assert list(resultat.columns) == list(qi.COLONNES)
