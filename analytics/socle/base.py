"""Accès à la base : lecture des versions publiées, écriture d'une exécution."""

import logging
import time

import pandas as pd
import psycopg
from psycopg import sql
from psycopg.types.json import Jsonb

from socle.analyse import Analyse

journal = logging.getLogger(__name__)


def connexion() -> psycopg.Connection:
    """Ouvre la connexion du module.

    Les paramètres viennent des variables standard de libpq (``PGHOST``,
    ``PGDATABASE``, ``PGUSER``, ``PGPASSWORD``…) : le rôle de connexion est
    ``atlas_analytics``, en lecture seule sur les données publiées.
    """
    conn = psycopg.connect("application_name=atlas-analytics")
    conn.isolation_level = psycopg.IsolationLevel.REPEATABLE_READ
    return conn


def versions_publiees(conn: psycopg.Connection) -> dict[str, int]:
    """Version publiée de chaque Dataset lu par les vues publiées."""
    with conn.cursor() as cur:
        cur.execute(
            """
            SELECT dataset_id, version_id FROM published_infrastructures
            UNION
            SELECT dataset_id, version_id FROM published_series_points
            ORDER BY 1
            """
        )
        return dict(cur.fetchall())


def lignes(resultat: pd.DataFrame, colonnes: tuple[str, ...]) -> list[tuple]:
    """Lignes du résultat dans l'ordre des colonnes de la table.

    Les valeurs manquantes (NaN, NA, NaT) deviennent NULL ; la conversion en
    ``object`` donne des valeurs Python plutôt que des scalaires numpy. Une
    colonne absente ou en trop est une erreur : le résultat doit correspondre
    exactement à sa table.
    """
    if set(resultat.columns) != set(colonnes) or len(resultat.columns) != len(colonnes):
        raise ValueError(
            f"colonnes du résultat {list(resultat.columns)} ≠ colonnes de la table {list(colonnes)}"
        )
    valeurs = resultat.loc[:, list(colonnes)].astype(object)
    valeurs = valeurs.where(valeurs.notna(), None)
    return list(valeurs.itertuples(index=False, name=None))


def executer(conn: psycopg.Connection, analyse: Analyse) -> int:
    """Calcule une analyse et remplace son exécution précédente ; renvoie l'id du run.

    Lecture et écriture forment une seule transaction en lecture répétable :
    les versions enregistrées sont celles des données lues, et l'API ne voit
    jamais un résultat à moitié écrit.
    """
    debut = time.monotonic()
    with conn.transaction():
        versions = versions_publiees(conn)
        donnees = analyse.lire(conn)
        resultat = analyse.calculer(donnees, **analyse.parametres)
        a_ecrire = lignes(resultat, analyse.colonnes)
        duree_ms = round((time.monotonic() - debut) * 1000)
        with conn.cursor() as cur:
            cur.execute("DELETE FROM analytics.analytics_runs WHERE analysis = %s", (analyse.nom,))
            cur.execute(
                """
                INSERT INTO analytics.analytics_runs (analysis, version, duration_ms,
                    parameters, data_versions, input_rows, output_rows)
                VALUES (%s, %s, %s, %s, %s, %s, %s)
                RETURNING id
                """,
                (
                    analyse.nom,
                    analyse.version,
                    duree_ms,
                    Jsonb(dict(analyse.parametres)),
                    Jsonb(versions),
                    len(donnees),
                    len(resultat),
                ),
            )
            (run_id,) = cur.fetchone()
            copie = sql.SQL("COPY {} ({}) FROM STDIN").format(
                sql.Identifier("analytics", analyse.table),
                sql.SQL(", ").join(map(sql.Identifier, ("run_id", *analyse.colonnes))),
            )
            with cur.copy(copie) as copy:
                for ligne in a_ecrire:
                    copy.write_row((run_id, *ligne))
    journal.info(
        "analyse %s v%s : %d lignes lues, %d résultats (run %d, %d ms)",
        analyse.nom,
        analyse.version,
        len(donnees),
        len(resultat),
        run_id,
        duree_ms,
    )
    return run_id
