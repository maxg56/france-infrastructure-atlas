# France Infrastructure Atlas

Atlas cartographique privé et auto-hébergé des grandes infrastructures
publiques françaises. Voir [`CONTEXT.md`](CONTEXT.md) pour le vocabulaire du
domaine ; le spec et les tickets sont suivis dans les issues GitHub.

## Démarrer la stack de dev

```sh
cp .env.example .env    # facultatif
docker compose -f compose.dev.yaml up --build
```

L'application est servie sur <http://localhost:8000>. Le frontend est le seul
service exposé ; il relaie `/api` vers l'API Go, et PostGIS reste sur le réseau
interne.

Le service `worker` de la stack importe chaque source à échéance (`worker
schedule`) : territoires d'abord sur une base vide, puis chaque source selon
sa fréquence (hebdomadaire ou mensuelle, voir `internal/sources`). Un échec
conserve la version publiée et l'import est retenté au plus tard 6 h après.
Une nouvelle version qui perd plus de 50 % des objets, ou passe sous le
minimum de la source, n'est pas publiée.

Pour lancer un import à la main (le `worker` est dans l'image de l'API) :

```sh
docker compose -f compose.dev.yaml exec api /app/worker territoires
docker compose -f compose.dev.yaml exec api /app/worker import odre-registre-production
docker compose -f compose.dev.yaml exec api /app/worker import sncf-lignes
docker compose -f compose.dev.yaml exec api /app/worker import sncf-gares
docker compose -f compose.dev.yaml exec api /app/worker import rrn-routes
docker compose -f compose.dev.yaml exec api /app/worker import odre-production-regionale   # séries : voir docs/DATA_SOURCES.md
docker compose -f compose.dev.yaml exec api /app/worker import georisques-icpe
docker compose -f compose.dev.yaml exec api /app/worker import wikidata-ports
docker compose -f compose.dev.yaml exec api /app/worker import ourairports-aeroports
docker compose -f compose.dev.yaml exec api /app/worker sources   # sources disponibles
docker compose -f compose.dev.yaml exec api /app/worker import --force <source>  # publie malgré une baisse de volume attendue
```

Les sources, leurs licences et leurs limites sont décrites dans
[`docs/DATA_SOURCES.md`](docs/DATA_SOURCES.md).

## Production

`compose.yaml` décrit la pile de production (Coolify, Traefik, Authelia,
sauvegardes quotidiennes) : voir [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

## Développer

| Partie   | Emplacement      | Commandes                                                    |
|----------|------------------|--------------------------------------------------------------|
| API Go et worker | `apps/api`, `apps/worker`, `internal/` | `go run ./apps/api` (avec `ATLAS_DATABASE_URL`), `go test ./...` |
| Frontend | `apps/frontend`  | `pnpm dev`, `pnpm lint`, `pnpm typecheck`, `pnpm test`, `pnpm test:e2e` |

Pour le frontend en mode dev (`pnpm dev`), Vite relaie `/api` vers
`http://localhost:8080` (modifiable via `ATLAS_API_URL`).

## Catalogue des couches

`configs/layers.yaml` déclare les Familles et les Couches ; le frontend en
dérive le panneau des couches, les filtres, la légende et le style de la carte
sans cas particulier. Le style d'une Couche (`style`) accepte :

| Clé | Contenu |
|-----|---------|
| `sizeBy` | Taille des symboles ponctuels : `{ attribute, max }` sur un attribut numérique (surface proportionnelle à la valeur ; sert aussi au rang de la fiche et à la somme du dashboard), ou `{ attribute, sizes: [{ value, scale }] }` sur un filtre énuméré (part de la taille par défaut, dans ]0, 1] ; les autres valeurs gardent la taille par défaut) |
| `colorBy` | Couleur par valeur d'un filtre énuméré (`colors: [{ value, color }]`) ; les autres valeurs gardent la couleur de la Famille |
| `icon` | Icône des points (couches ponctuelles seulement), dessinée dans une pastille à la couleur du point ; sans icône, le point reste un disque |
| `iconBy` | Icône par valeur d'un filtre énuméré (`icons: [{ value, icon }]`, avec `icon`) ; les autres valeurs gardent `icon` |

Icônes connues (jeu fermé, validé au chargement du catalogue) : `gare`,
`aeroport`, `port`, `usine`, `centrale`, `nucleaire`, `hydraulique`, `eolien`,
`solaire`, `thermique`, `bioenergies`, `stockage`, `terminal-methanier`,
`autre`. Ajouter une icône demande un dessin dans
`apps/frontend/src/map/icons/drawings.ts` et son nom dans
`internal/catalog/icons.go`. Les dessins sont embarqués dans le frontend ;
ils viennent de [Maki](https://github.com/mapbox/maki) (Mapbox, CC0 1.0) ou
ont été dessinés pour l'atlas (CC0 1.0) : voir
[`apps/frontend/src/map/icons/CREDITS.md`](apps/frontend/src/map/icons/CREDITS.md).

## Liens de vue

L'état de la vue est dans l'URL, ce qui permet de la partager (bouton « Copier
le lien de la vue ») et de naviguer avec Précédent / Suivant :

| Paramètre | Contenu |
|-----------|---------|
| `c`, `z` | Centre (`lon,lat`) et zoom ; absents : toute la France |
| `fond` | Fond de carte (`sombre`, `clair`, `plan-ign`, `photo-ign`) ; absent : celui du thème du lecteur |
| `couches` | Couches actives, séparées par des virgules |
| `f.<couche>` | Filtres : `attribut:e:v1\|v2` (valeurs), `attribut:r:min~max` (bornes), `attribut:b:1` (oui/non), séparés par `;` |
| `region`, `dep` | Filtre territorial (codes INSEE) |
| `sel` | Fiche ouverte (identifiant d'infrastructure) |
| `v` | Vue : absent pour la carte, `dashboard` |
| `cmp`, `niveau` | Territoires du dashboard (codes INSEE séparés par des virgules) ; `niveau=dep` pour des départements |

Le thème (clair ou sombre) est une préférence du lecteur, mémorisée dans le
navigateur et absente des liens.

## Tests

Deux seams, et seulement deux :

1. **Backend** — `go test ./...` démarre un vrai PostGIS via testcontainers
   (Docker requis), applique les migrations et vérifie le comportement
   uniquement à travers l'API HTTP (`httptest`). Helpers : `internal/testkit`.
2. **Frontend** — `pnpm test:e2e` pilote le build de production avec
   Playwright ; toutes les requêtes `/api/**` sont servies depuis
   `apps/frontend/e2e/fixtures` via `mockApi`. Les modules purs ont des tests
   Vitest (`pnpm test`).

## API

| Route                | Description                                     |
|----------------------|-------------------------------------------------|
| `GET /api/health`    | État de l'API et de la base (`503` si la base est injoignable) |
| `GET /api/v1/layers` | Catalogue des Familles et Couches               |
| `GET /api/v1/infrastructures/{id}` | Fiche d'une Infrastructure : attributs publics, Dataset (organisme, licence, URL source, date de mise à jour), rang dans sa région selon l'attribut de taille de sa couche |
| `GET /api/v1/datasets` | Datasets dont la licence est validée : licence, URL, version publiée (date, nombre d'objets) et dernier import (`lastImport` : statut, dates, durée, compteurs, erreurs) |
| `GET /api/v1/tiles/{layer}/{z}/{x}/{y}` | Tuile vectorielle (MVT) d'une couche, mêmes filtres que `/infrastructures` ; `204` si vide ; `ETag` lié à la version publiée des Datasets (revalidation `304`) |
| `GET /api/v1/regions` | Régions et départements métropolitains, avec leur emprise (`bbox`) |
| `GET /api/v1/search?q=` | Recherche sans tenir compte de la casse ni des accents : lieux (`results` : régions, départements, communes, 10 au plus) et Infrastructures des couches du catalogue dont le nom contient `q` (`infrastructures` : 5 au plus, noms commençant par `q` d'abord) |
| `GET /api/v1/stats/overview` | Indicateurs nationaux du dashboard : par couche publiée, nombre d'objets et somme de l'attribut de taille (puissance…), ventilés par sous-catégorie ; pour les couches linéaires, longueur géodésique (km, la partie de chaque tracé dans le territoire) et densité (km/km²). Chaque indicateur porte `value`, `unit`, `period` (ISO 8601 : date d'état des données, année ou intervalle `a/b`), `sources[]` et `limitations`. `series` : séries annuelles nationales publiées (parc installé, consommation), chacune avec `unit`, `period` (`première/dernière` année), `sources[]`, `limitations` et `points` (`period`, `value`, `breakdown`) |
| `GET /api/v1/stats/regions` | Les mêmes indicateurs pour chaque région (`?region=` : une seule ; `404` si inconnue), avec ses séries publiées (`series`, vide s'il n'y en a pas) |
| `GET /api/v1/stats/departements` | Les mêmes indicateurs pour chaque département (`?departement=`) |
| `GET /api/v1/export` | Téléchargement des objets d'une couche : `format=csv` ou `geojson`, mêmes paramètres que `/infrastructures` (`layer`, `bbox`, territoire, `attr.*`, `q`). Chaque fichier mentionne l'attribution de la couche et la source et la licence de chaque objet (rappel des obligations ODbL le cas échéant). `403 export_forbidden` si la couche n'est pas exportable (`exportAllowed`), `413` au-delà de 50 000 objets |
| `GET /api/v1/infrastructures` | Infrastructures publiées d'une couche, en GeoJSON. Paramètres : `layer` (obligatoire), `bbox=minLon,minLat,maxLon,maxLat`, `region`, `departement`, filtres d'attributs déclarés au catalogue (`attr.<nom>=v1,v2`, `attr.<nom>.min`, `attr.<nom>.max` ; un filtre non déclaré renvoie 400), `q` (nom contenant le texte, sans casse ni accents), `limit` (1–2000, défaut 500), `cursor`. Réponse : `features`, `nextCursor`, et `total` sur la première page |

Les erreurs suivent le format `{"error": {"code": "...", "message": "..."}}`.
