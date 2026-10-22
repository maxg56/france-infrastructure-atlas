"""Exécute une analyse : ``python -m socle <analyse>``."""

import logging
import sys

import psycopg

from socle.base import connexion, executer
from socle.registre import ANALYSES, charger

USAGE = "usage : python -m socle <analyse>\nanalyses : " + ", ".join(ANALYSES)


def main(arguments: list[str]) -> int:
    logging.basicConfig(level=logging.INFO, format="%(levelname)s %(name)s : %(message)s")
    if len(arguments) != 1:
        print(USAGE, file=sys.stderr)
        return 2
    try:
        analyse = charger(arguments[0])
    except KeyError:
        print(f"analyse inconnue : {arguments[0]}\n{USAGE}", file=sys.stderr)
        return 2
    try:
        with connexion() as conn:
            executer(conn, analyse)
    except psycopg.Error as erreur:
        print(f"analyse {analyse.nom} : {erreur}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
