"""Grilles régulières de test et leur voisinage."""


def grille(lignes: int, colonnes: int, reine: bool) -> tuple[list[str], dict[str, list[str]]]:
    """Codes et voisins d'une grille, cases numérotées ligne par ligne."""
    codes = [f"{i:02d}" for i in range(lignes * colonnes)]
    voisins = {}
    for r in range(lignes):
        for c in range(colonnes):
            autour = []
            for dr in (-1, 0, 1):
                for dc in (-1, 0, 1):
                    diagonale = dr != 0 and dc != 0
                    if (dr, dc) == (0, 0) or (diagonale and not reine):
                        continue
                    if 0 <= r + dr < lignes and 0 <= c + dc < colonnes:
                        autour.append(codes[(r + dr) * colonnes + c + dc])
            voisins[codes[r * colonnes + c]] = autour
    return codes, voisins
