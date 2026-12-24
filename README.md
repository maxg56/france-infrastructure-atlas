# France Infrastructure Atlas

France Infrastructure Atlas réunit sur une même carte les grandes
infrastructures françaises : production d'énergie, réseau ferroviaire, routes
nationales, sites industriels, ports et aéroports. Les données viennent de
sources publiques, importées et mises à jour automatiquement. On peut les
filtrer, comparer des régions ou des départements, suivre l'évolution de la
production d'électricité et télécharger les résultats.

![Carte de France sombre : lignes ferroviaires et pôles de production éolienne, en bleu, et solaire, en jaune.](docs/images/carte-france.png)

*Les regroupements d'éoliennes (en bleu) et d'installations solaires (en jaune), avec le réseau ferré.*

![Carte des communes autour de Lyon, colorées selon leur accessibilité, avec la fiche de la commune de Ternay.](docs/images/accessibilite-communes.png)

*L'accessibilité de chaque commune : distance à la gare, à l'aéroport et au port les plus proches.*

![Tableau de bord d'Auvergne-Rhône-Alpes : nombre d'installations, puissance installée, répartition par filière et classement des régions.](docs/images/dashboard-region.png)

*Le tableau de bord d'une région, ici Auvergne-Rhône-Alpes.*

![Courbes annuelles de production, de consommation et de puissance installée, prolongées par des prévisions avec leurs intervalles.](docs/images/previsions.png)

*L'évolution de l'électricité dans la région, avec une prévision à trois ans et sa marge d'incertitude.*

L'atlas s'héberge soi-même. Voir [`CONTEXT.md`](CONTEXT.md) pour le
vocabulaire du domaine.

## Démarrer la stack de dev

`make` liste les raccourcis : `make dev`, `make import SOURCE=…`, `make check`
(mêmes vérifications que la CI).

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
docker compose -f compose.dev.yaml exec api /app/worker import insee-populations-legales   # population des départements
docker compose -f compose.dev.yaml exec api /app/worker sources   # sources disponibles
docker compose -f compose.dev.yaml exec api /app/worker import --force <source>  # publie malgré une baisse de volume attendue
```

Les sources, leurs licences et leurs limites sont décrites dans
[`docs/DATA_SOURCES.md`](docs/DATA_SOURCES.md).

## Analyses (module `analytics/`)

Les analyses statistiques sont des jobs Python lancés **à la demande** (rien
ne les planifie) : chacune lit les données publiées en lecture seule, calcule
et écrit son résultat dans le schéma PostgreSQL `analytics`, que l'API sert
sur `GET /api/v1/analytics/{analyse}`.

```sh
docker compose -f compose.dev.yaml run --rm analytics comptages   # une analyse
docker compose -f compose.dev.yaml run --rm analytics             # analyses disponibles
curl http://localhost:8000/api/v1/analytics/comptages             # dernier résultat
```

- **Où sont les résultats :** table `analytics.analytics_<analyse>` (une ligne
  par résultat) et `analytics.analytics_runs` (une ligne par analyse : version
  de la méthode, date et durée du calcul, paramètres, versions des Datasets
  lues, nombre de lignes lues et produites). Un nouveau calcul remplace le
  précédent en une transaction.
- **Droits :** le job se connecte avec le rôle `atlas_analytics`, qui ne lit
  que les vues `published_*`, `communes`, `departements_superficies` (code,
  nom, région et superficie, sans contour), `departements_voisins` (couples
  de départements contigus) et `communes_accessibilite` (équipements de
  transport les plus proches de chaque commune) et n'écrit que dans `analytics` ;
  son mot de passe est `ATLAS_ANALYTICS_PASSWORD` (voir `.env.example`), posé
  par l'API à son démarrage.
- **Reproduire :** `run.dataVersions` donne la version publiée de chaque
  Dataset lue et `run.version` celle de la méthode ; chaque analyse documente
  sa méthode dans `analytics/<analyse>/methode.ipynb`.
- **Ajouter une analyse :** voir le contrat dans
  [`docs/adr/0002-module-analytics.md`](docs/adr/0002-module-analytics.md).

`comptages` (nombre d'Infrastructures publiées par couche et par département)
est l'analyse modèle : elle vérifie la chaîne complète.

`previsions` estime la tendance des séries annuelles (production,
consommation, parc installé), par territoire et par filière, et la prolonge
de trois ans avec des intervalles de prédiction à 80 % et 95 %, tracés sous
chaque série du dashboard. Cinq modèles simples (dernière valeur reconduite,
droite, polynôme de degré 2, Holt, ARIMA(1,1,0)) sont comparés en
walk-forward (prévision à un an, MAE, RMSE, MAPE) ; un modèle n'est retenu
que s'il fait au moins 10 % mieux que la dernière valeur reconduite, sinon
aucune prévision n'est affichée. Chaque prévision indique son modèle, ses
métriques de backtest et son nombre d'années d'apprentissage. **Limites :**
les séries annuelles sont courtes (16 à 17 années pour la production
régionale, publiée depuis 2008), si bien que seuls des modèles simples ont
un sens ; une projection prolonge le passé sans prévoir les ruptures, et
seule l'erreur à un an est validée. Méthode et limites détaillées :
`analytics/previsions/methode.ipynb`.

Analyses disponibles :

| Analyse | Résultat | Restitution |
|---------|----------|-------------|
| `comptages` | Nombre d'Infrastructures publiées par couche et par département | — |
| `previsions` | Tendance et prévision à trois ans des séries annuelles, intervalles à 80 % et 95 % | Sous chaque série du dashboard |
| `qualite_imports` | Cartes de contrôle des imports de chaque source (volume importé, taux de rejet, taux de réparation) : limites à 3 sigma et leur incertitude, règles de dérive de type Western Electric, moyenne mobile, comparaison avec la règle des 50 % | Page « Qualité des données » (`?v=qualite`) |
| `qualite_aberrations` | Valeurs aberrantes des attributs numériques (IQR, Isolation Forest en comparaison) | Page « Qualité des données » |
| `qualite_completude` | Part des objets publiés qui renseignent chaque attribut, score de complétude par source | Page « Qualité des données » |
| `typologie` | Groupe de chaque département selon son profil d'infrastructures (ACP, k-means, HDBSCAN en comparaison) | Couche « Typologie des départements » de la carte (filtre et fiche par groupe) |
| `accessibilite` | Distance de chaque commune à la gare, à l'aéroport et au port publiés les plus proches (plus proches voisins PostGIS indexés), score de 0 à 100 | Couche « Accessibilité des communes » (choroplèthe, rampe continue) |
| `regroupements` | Regroupements DBSCAN (rayon de 5 km) des installations éoliennes et solaires : centre, rayon, puissance | Couche « Regroupements éoliens et solaires » (points dimensionnés par la puissance) |
| `autocorrelation` | Indice de Moran global et local (LISA) de la puissance éolienne et solaire par département, contiguïté reine, permutations à graine fixée | Couches « Zones chaudes et froides » de l'éolien et du solaire |
| `regression` | Régression de la capacité renouvelable installée par département sur sa superficie, sa densité de population et sa densité industrielle (MCO, Ridge et Lasso en comparaison) ; résidus, VIF, points influents, validation croisée | Couche « Résidus de la régression » (choroplèthe, rampe divergente centrée sur 0) |

Les trois analyses de qualité se lancent l'une après l'autre
(`… run --rm analytics qualite_imports`, etc.) ; leurs méthodes et le choix
des seuils sont dans `analytics/qualite_*/methode.ipynb`. L'historique des
imports n'est lu qu'à travers la vue `published_import_jobs` (imports réussis
des Datasets validés, compteurs seulement).

`typologie` range les départements en groupes de profils d'infrastructures
voisins (ACP, k-means, HDBSCAN en comparaison) d'après sept variables :
densités d'installations éoliennes et solaires, de gares, de grands sites
industriels et de routes nationales, présence d'un port et d'un aéroport.
Elle alimente la couche « Typologie des départements » de la carte (filtre et
fiche par groupe). **Limites :** des comptages de sources ouvertes aux
couvertures inégales ; départements seulement. Méthode et limites :
`analytics/typologie/methode.ipynb`. Une analyse peut alimenter une couche de
la carte : voir
[`docs/adr/0003-couches-analytics.md`](docs/adr/0003-couches-analytics.md).

L'analyse spatiale tire parti de PostGIS. `accessibilite` lit la vue
`communes_accessibilite` : pour chaque commune, l'équipement publié le plus
proche de son centre dans chaque couche, trouvé par un parcours d'index GiST
dans l'ordre des distances (`<->` sur la géographie, un index partiel par
couche), mesuré sur l'ellipsoïde ; environ 5 s pour 35 000 communes contre
~7 min sans index (banc d'essai et plan dans le notebook). `regroupements`
applique DBSCAN sur la distance du grand cercle en mètres ; `autocorrelation`
lit le voisinage des départements dans la vue `departements_voisins` et
calcule Moran et LISA avec numpy (testés contre les valeurs d'esda/PySAL).
**Limites :** distances **à vol d'oiseau depuis le centre des communes, pas
des temps de trajet** ; installations du registre placées au centre de leur
commune (les regroupements sont des pôles de communes équipées) ; zones
locales au seuil de 5 % sans correction des tests multiples. Méthodes :
`analytics/{accessibilite,regroupements,autocorrelation}/methode.ipynb`.

`regression` met en regard la capacité renouvelable installée (installations
de 1 MW et plus) de chaque département et sa superficie (contours IGN), sa
densité de population (populations légales INSEE, `worker import
insee-populations-legales`) et sa densité de grands sites industriels. Le
modèle linéaire (moindres carrés, erreurs-types robustes) est comparé à Ridge
et Lasso en validation croisée imbriquée ; ses résidus désignent les
départements au-dessus ou en dessous de ce qu'il attend, avec les mesures
d'influence (levier, distance de Cook). **Limites :** une association, pas une
causalité — la ressource naturelle (vent, soleil, relief), absente du modèle,
explique l'essentiel des résidus ; installations de 1 MW et plus seulement ;
un seul millésime de population ; dépendance spatiale non traitée. Méthode et
limites : `analytics/regression/methode.ipynb`.

## Production

`compose.yaml` décrit la pile de production (Coolify, Traefik, Authelia,
sauvegardes quotidiennes) : voir [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

## Développer

| Partie   | Emplacement      | Commandes                                                    |
|----------|------------------|--------------------------------------------------------------|
| API Go et worker | `apps/api`, `apps/worker`, `internal/` | `go run ./apps/api` (avec `ATLAS_DATABASE_URL`), `go test ./...` |
| Frontend | `apps/frontend`  | `pnpm dev`, `pnpm lint`, `pnpm typecheck`, `pnpm test`, `pnpm test:e2e` |
| Analyses (Python 3.12, uv) | `analytics/` | `uv sync`, `uv run ruff check .`, `uv run ruff format .`, `uv run pytest`, `uv run python -m socle <analyse>` (variables `PG*` du rôle `atlas_analytics`), `uv run --group notebooks jupyter lab` |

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
| `colorRamp` | Couleur continue selon un filtre `range` (exclut `colorBy`) : `{ attribute, kind, stops: [{ value, color }], noDataColor }`, paliers croissants interpolés ; `kind: continuous`, ou `kind: diverging` avec un `center` neutre pris parmi les paliers intérieurs (résidus autour de 0) ; légende en dégradé et paliers dans l'image PNG |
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

### Couches d'analyse

Une couche qui déclare `analytics` montre le dernier calcul d'une analyse du
module `analytics/` : une ligne par territoire, dessinée avec son contour
(`territory` : `region`, `departement` ou `commune`), ou avec sa propre
géométrie (`geometry`, `key` et `name` : colonne géométrique en EPSG:4326
indexée, identifiant et nom), ses colonnes servant d'attributs (filtres,
fiche) ; `limitations` s'affiche avec la fiche. Pour une typologie, `groups` désigne les
colonnes du groupe ; le filtre de groupe et les couleurs (`colors`, dans
l'ordre des groupes) suivent le calcul. Ces couches citent les Datasets lus
(`datasets`), n'ont pas d'export de fichier et l'API vérifie au démarrage que
leur table existe. Contrat complet :
[`docs/adr/0003-couches-analytics.md`](docs/adr/0003-couches-analytics.md).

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
| `v` | Vue : absent pour la carte, `dashboard`, `qualite` (page « Qualité des données ») |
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

Les calculs des analyses Python sont des fonctions pures testées par `pytest`
sur des jeux figés (`analytics/<analyse>/tests/`), sans base ; les droits des
rôles analytics et le service des résultats sont vérifiés par le seam backend.
Les notebooks sont versionnés sans sorties (`uv run nbstripout <notebook>`,
vérifié en CI).

## API

| Route                | Description                                     |
|----------------------|-------------------------------------------------|
| `GET /api/health`    | État de l'API et de la base (`503` si la base est injoignable) |
| `GET /api/v1/layers` | Catalogue des Familles et Couches ; une couche d'analyse porte son dernier calcul (`analytics.run`, `null` s'il n'existe pas) et, pour une typologie, ses groupes en valeurs de filtre et en couleurs |
| `GET /api/v1/infrastructures/{id}` | Fiche d'une Infrastructure : attributs publics, Dataset (organisme, licence, URL source, date de mise à jour), rang dans sa région selon l'attribut de taille de sa couche |
| `GET /api/v1/datasets` | Datasets dont la licence est validée : licence, URL, version publiée (date, nombre d'objets) et dernier import (`lastImport` : statut, dates, durée, compteurs, erreurs) |
| `GET /api/v1/tiles/{layer}/{z}/{x}/{y}` | Tuile vectorielle (MVT) d'une couche, mêmes filtres que `/infrastructures` ; `204` si vide ; `ETag` lié à la version publiée des Datasets, ou au calcul pour une couche d'analyse (revalidation `304`) |
| `GET /api/v1/regions` | Régions et départements métropolitains, avec leur emprise (`bbox`) |
| `GET /api/v1/search?q=` | Recherche sans tenir compte de la casse ni des accents : lieux (`results` : régions, départements, communes, 10 au plus) et Infrastructures des couches du catalogue dont le nom contient `q` (`infrastructures` : 5 au plus, noms commençant par `q` d'abord) |
| `GET /api/v1/stats/overview` | Indicateurs nationaux du dashboard : par couche publiée, nombre d'objets et somme de l'attribut de taille (puissance…), ventilés par sous-catégorie ; pour les couches linéaires, longueur géodésique (km, la partie de chaque tracé dans le territoire) et densité (km/km²). Chaque indicateur porte `value`, `unit`, `period` (ISO 8601 : date d'état des données, année ou intervalle `a/b`), `sources[]` et `limitations`. `series` : séries annuelles nationales publiées (parc installé, consommation), chacune avec `unit`, `period` (`première/dernière` année), `sources[]`, `limitations` et `points` (`period`, `value`, `breakdown`) |
| `GET /api/v1/stats/regions` | Les mêmes indicateurs pour chaque région (`?region=` : une seule ; `404` si inconnue), avec ses séries publiées (`series`, vide s'il n'y en a pas) |
| `GET /api/v1/stats/departements` | Les mêmes indicateurs pour chaque département (`?departement=`) |
| `GET /api/v1/export` | Téléchargement des objets d'une couche : `format=csv` ou `geojson`, mêmes paramètres que `/infrastructures` (`layer`, `bbox`, territoire, `attr.*`, `q`). Chaque fichier mentionne l'attribution de la couche et la source et la licence de chaque objet (rappel des obligations ODbL le cas échéant). `403 export_forbidden` si la couche n'est pas exportable (`exportAllowed`) ou montre une analyse, `413` au-delà de 50 000 objets |
| `GET /api/v1/analytics/{analyse}` | Dernier résultat d'une analyse du module `analytics/` : `analysis`, `run` (`version` de la méthode, `computedAt`, `durationMs`, `parameters`, `dataVersions` : version publiée de chaque Dataset lue, `inputRows`, `outputRows`) et `rows` (colonnes de la table `analytics.analytics_<analyse>` en camelCase). `404` si l'analyse est inconnue ou pas encore calculée |
| `GET /api/v1/infrastructures` | Infrastructures publiées d'une couche (pour une couche d'analyse : ses territoires, identifiants `<couche>:<code>`), en GeoJSON. Paramètres : `layer` (obligatoire), `bbox=minLon,minLat,maxLon,maxLat`, `region`, `departement`, filtres d'attributs déclarés au catalogue (`attr.<nom>=v1,v2`, `attr.<nom>.min`, `attr.<nom>.max` ; un filtre non déclaré renvoie 400), `q` (nom contenant le texte, sans casse ni accents), `limit` (1–2000, défaut 500), `cursor`. Réponse : `features`, `nextCursor`, et `total` sur la première page |

Les erreurs suivent le format `{"error": {"code": "...", "message": "..."}}`.

## Licence

Le code est sous licence [MIT](LICENSE). Elle ne couvre pas les données, ni
les fonds de carte visibles sur les captures, qui gardent leurs propres
licences :

| Données | Source | Licence |
|---------|--------|---------|
| Contours administratifs | Etalab, d'après IGN Admin Express | Licence Ouverte 2.0 |
| Installations de production, séries électriques | ODRE (RTE, GRTgaz, Teréga, Enedis et gestionnaires de réseaux) | Licence Ouverte 2.0 |
| Lignes ferroviaires | SNCF Réseau | ODbL 1.0 |
| Gares de voyageurs | SNCF Gares & Connexions | ODbL 1.0 |
| Routes nationales | Ministère de la Transition écologique (DGITM) | Licence Ouverte 2.0 |
| Grands sites industriels | Ministère de la Transition écologique (Géorisques) | Licence Ouverte 2.0 |
| Populations légales | INSEE | Licence Ouverte 2.0 |
| Centrales électriques, ports | Wikidata | CC0 1.0 |
| Aéroports | OurAirports | Domaine public |
| Fonds de carte sombre et clair | © OpenStreetMap contributors, © CARTO | ODbL 1.0 pour les données OpenStreetMap |
| Plan et photographies aériennes | IGN (Géoplateforme) | Licence Ouverte 2.0 |

Les petits extraits de données utilisés par les tests (`testdata/`,
`fixtures/`) gardent aussi la licence de leur source : ceux de la SNCF restent
sous ODbL. Mettre l'atlas en ligne pour le public entraîne des obligations
propres à cette licence, résumées dans
[Données sous ODbL](docs/DATA_SOURCES.md#données-sous-odbl).

Le détail et les limites de chaque source sont dans
[`docs/DATA_SOURCES.md`](docs/DATA_SOURCES.md). Les icônes de la carte sont en
CC0 1.0, dont une partie vient de Maki (Mapbox) : voir
[leurs crédits](apps/frontend/src/map/icons/CREDITS.md).
