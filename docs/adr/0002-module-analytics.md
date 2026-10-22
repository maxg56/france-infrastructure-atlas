# ADR 0002 — Module analytics : contrat entre les analyses Python et l'API

- **Statut :** accepté
- **Date :** 22 octobre 2026
- **Ticket :** #27 (« Data science : socle technique du module analytics »),
  socle des tickets #28 à #32

## Contexte

Le volet data science (#33) ajoute des analyses (contrôle statistique des
imports, prévisions, typologie, analyse spatiale, régression). Elles demandent
l'écosystème Python (pandas, scikit-learn, statsmodels) alors que l'API et le
pipeline d'import sont en Go. Il faut un contrat de sortie stable, servi par
l'API, et la garantie qu'une analyse ne modifie jamais les données publiées.

## Décision

- Le module `analytics/` (Python 3.12, uv, psycopg 3) est un **job à la
  demande** : `docker compose run --rm analytics <analyse>`. Aucune
  planification, aucun port.
- Il se connecte avec le rôle `atlas_analytics`, membre de deux rôles groupes
  créés par la migration `00008_analytics.sql` :
  - `atlas_analytics_ro` : `SELECT` sur les vues `published_infrastructures`,
    `published_series_points`, `published_import_jobs` et sur `communes`,
    rien d'autre ;
  - `atlas_analytics_rw` : écriture dans le schéma `analytics`, rien d'autre
    (ni `CREATE`, ni droit sur `public`).

  Les vues publiées appliquent la règle de publication avec les droits de leur
  propriétaire : le module ne voit que les versions publiées des Datasets
  validés. Le mot de passe d'`atlas_analytics` n'est pas dans les migrations :
  l'API le pose à chaque démarrage depuis `ATLAS_ANALYTICS_PASSWORD` (envoyé
  sous forme de vérificateur SCRAM, jamais en clair) ; sans variable, la
  connexion est impossible.
- Les résultats sont des **tables** du schéma `analytics`, servies par
  `GET /api/v1/analytics/{analyse}`, plutôt que des fichiers JSON : même base,
  même sauvegarde, écriture transactionnelle, requêtes SQL possibles (jointures
  avec les territoires pour les couches cartographiques).

## Contrat d'une analyse

| Élément | Règle |
|---------|-------|
| Nom | `^[a-z][a-z0-9_]*$` (53 caractères au plus), ex. `comptages` |
| Code | `analytics/<nom>/` : module (`__init__.py` exposant `ANALYSE`), `methode.ipynb` (sans sorties), `tests/` sur jeux figés |
| Registre | `<nom>` ajouté à `ANALYSES` (`analytics/socle/registre.py`) et à `module-name` (`analytics/pyproject.toml`) |
| Table de résultats | `analytics.analytics_<nom>`, créée par une migration goose ; première colonne `run_id bigint NOT NULL REFERENCES analytics.analytics_runs (id) ON DELETE CASCADE`, puis les colonnes de `ANALYSE.colonnes` dans le même ordre. Types triables (pas de `json` : `jsonb`) |
| Métadonnées | une ligne par exécution dans `analytics.analytics_runs` : `analysis`, `version` (de la méthode), `computed_at`, `duration_ms`, `parameters`, `data_versions` (`{ dataset: version publiée lue }`), `input_rows`, `output_rows` |
| Écriture | le socle (`socle.executer`) lit, calcule et remplace l'exécution précédente dans **une seule transaction** en lecture répétable : l'API sert l'ancien résultat ou le nouveau, jamais un mélange |
| API | `GET /api/v1/analytics/<nom>` : `{ analysis, run: { version, computedAt, durationMs, parameters, dataVersions, inputRows, outputRows }, rows: [...] }` ; colonnes en camelCase (`borne_basse` → `borneBasse`), `run_id` omis, lignes triées dans l'ordre des colonnes de la table ; `404 not_found` si l'analyse est inconnue ou pas encore calculée |

Une nouvelle vue `published_*` utile à une analyse est ouverte au module par
sa propre migration (`GRANT SELECT … TO atlas_analytics_ro`). Ainsi, le contrôle
statistique des imports (#28) lit l'historique des imports par la vue
`published_import_jobs` (migration `00016`) : imports réussis des Datasets
validés, colonnes de compteurs et de dates seulement (ni messages d'erreur,
ni versions), sans aucun droit sur `import_jobs`, `datasets` ou
`dataset_versions`. Les attributs numériques des Infrastructures sont déjà
dans `published_infrastructures`. Enfin, la vue
`departements_superficies` (migration `00020`, analyse `typologie`) donne le
code, le nom, la région et la superficie de chaque département, sans contour
ni accès à la table `departements`. L'analyse spatiale (#31) ajoute deux
vues de même nature : `communes_accessibilite` (migration `00025`), qui donne
pour chaque commune la gare, l'aéroport et le port publiés les plus proches
et leur distance (requête de plus proches voisins indexée, placée dans une
vue pour être testée par le seam backend avec ses index), et
`departements_voisins` (migration `00028`), couples de départements contigus
calculés sur les contours sans les exposer. Une source statistique sans
géométrie passe par `published_series_points`, déjà ouverte : la population
des départements (Dataset `insee-populations-legales`, série `population`),
lue par la régression (#32), n'a demandé aucun droit nouveau. Une analyse qui
s'affiche sur la carte le fait par une couche du catalogue : voir l'ADR 0003.
Les tables de résultats créées par les migrations reçoivent d'office les
droits de `atlas_analytics_rw` (privilèges par défaut du schéma).

## Conséquences

- Ajouter une analyse ne demande aucun code Go : une migration (sa table), un
  module Python et ses tests. Une route ou une vue dédiée reste possible quand
  le frontend a besoin d'un autre format (tuiles, GeoJSON).
- Les tests d'accès à la base (rôles, droits, service des résultats) sont dans
  le seam backend (`internal/httpapi/analytics_test.go`, testcontainers) ; les
  tests Python portent sur les calculs, sans base.
- Les rôles sont communs au serveur PostgreSQL : une restauration sur un
  nouveau serveur suppose que l'API a démarré une fois (migrations), comme le
  décrit déjà la procédure de restauration.
- Les résultats ne sont recalculés qu'à la demande : leur date
  (`run.computedAt`) et les versions lues (`run.dataVersions`) sont servies
  pour juger de leur fraîcheur.
