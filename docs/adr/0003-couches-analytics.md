# ADR 0003 — Couches du catalogue alimentées par une analyse

- **Statut :** accepté
- **Date :** 22 octobre 2026
- **Ticket :** #30 (« Typologie des territoires »), mécanisme repris par #31
  (accessibilité des communes, regroupements) et #32 (résidus de régression)

## Contexte

Les analyses du module `analytics/` (ADR 0002) écrivent une ligne par
territoire dans `analytics.analytics_<analyse>`. Celles qui se lisent sur une
carte (typologie des départements, accessibilité des communes, résidus d'une
régression) doivent profiter de ce que le catalogue donne déjà aux couches
d'Infrastructures : panneau, légende, filtres, état de vue dans l'URL, fiche,
attribution, image PNG. Elles ne sont pourtant pas des Infrastructures : elles
n'appartiennent à aucun Dataset, n'ont pas de licence propre et dérivent de
plusieurs sources.

## Décision

Une couche du catalogue peut déclarer une **source analytics** ; elle reste
une couche comme les autres pour le frontend et les routes de l'API.

```yaml
- id: typologie-departements
  family: analyses
  geometryType: polygon
  renderMode: tiles          # ou features
  analytics:
    analysis: typologie      # table analytics.analytics_typologie
    territory: departement   # region | departement | commune
    groups:                  # facultatif : chaque ligne appartient à un groupe
      attribute: groupe
      label: groupe_libelle
      description: groupe_description   # facultatif
      rank: rang_typique                # facultatif, 1 = le plus typique
      colors: ["#e69f00", "#56b4e9"]    # une couleur par groupe, dans l'ordre
  datasets: [...]            # les Datasets que l'analyse lit
  exportAllowed: false
  filters: [{ attribute: groupe, label: Groupe, kind: enum }]  # valeurs : celles du calcul
  attributes: [...]          # colonnes de la fiche
```

### Données servies

- Une ligne du **dernier calcul** de l'analyse = un objet, dessiné avec le
  contour du territoire dont le code est dans la colonne nommée comme
  `territory` (`departement` pour un département) ; une ligne dont le code
  n'est pas un territoire du référentiel n'est pas dessinée. Identifiant
  `<couche>:<code>`, nom celui du territoire, `region` et `departement` ceux
  du territoire ; les autres colonnes (hors `run_id`) sont les attributs, sous
  leur nom de colonne (snake_case, comme les attributs d'Infrastructures).
- Les **routes existantes** servent ces couches sans code propre :
  `/api/v1/infrastructures` (GeoJSON paginé), `/api/v1/tiles/{couche}/…`
  (MVT, `ETag` lié au calcul : un nouveau calcul invalide les tuiles), avec
  les mêmes paramètres (`bbox`, `region`, `departement`, `q` sur le nom du
  territoire, `attr.*` sur les colonnes déclarées en filtres). Le Go
  (`geo.relation`) remplace la vue `published_infrastructures` par une
  sous-requête aux mêmes colonnes ; le reste (conditions, pagination, tuiles)
  est commun.
- `GET /api/v1/layers` sert la couche avec `analytics.run` (`version`,
  `computedAt` ; `null` tant que l'analyse n'est pas calculée) et, pour des
  groupes, le filtre énuméré rempli des groupes du dernier calcul (valeur et
  libellé) et `style.colorBy` construit avec `colors` : le frontend utilise
  sa légende, ses filtres et ses liens de vue habituels. Un calcul illisible
  est journalisé et la couche servie comme non calculée, sans priver la carte
  du reste du catalogue.
- La **fiche** d'un territoire (frontend, `AnalyticsSheet`) lit
  `GET /api/v1/analytics/{analyse}` (ADR 0002) : valeurs du territoire
  (`attributes`), et pour des groupes : libellé, description, profil médian
  du groupe comparé à l'ensemble (part de « oui » pour une colonne booléenne)
  et territoires les plus typiques (`rank`), puis le calcul (version, date)
  et les Datasets lus (`run.dataVersions`), avec leur licence.

### Validation

Au chargement du catalogue : nom d'analyse et niveau de territoire valides,
`geometryType: polygon`, `datasets` non vide, `exportAllowed: false`, ni
`dedup`, ni `geometryPrecision`, ni `sizeBy`, ni icône (réservés aux
Infrastructures) ; aucun filtre sur `subcategory` ou sur la colonne du
territoire ; identifiant de couche différent de tout identifiant de Dataset
(les identifiants `<couche>:<code>` ne doivent pas ressembler à ceux des
Infrastructures, `<dataset>:<id source>`). Pour des groupes : colonnes
valides, filtre énuméré déclaré **sans valeurs** sur `groups.attribute`, pas
de `colorBy` (déduit), au moins une couleur. Un filtre sur le groupe accepte
toute valeur bien formée (paramètre SQL), les groupes n'étant connus qu'au
calcul.

Au démarrage de l'API, après les migrations : la table
`analytics.analytics_<analyse>` de chaque couche d'analyse doit exister avec
la colonne du territoire et toutes les colonnes que la couche lit (filtres,
groupes, fiche) ; sinon l'API refuse de démarrer.

### Garde-fous

- **Pas de licence propre, des sources citées.** Une couche d'analyse ne
  publie aucune donnée nouvelle : elle montre un calcul sur les versions
  publiées des Datasets validés (vues `published_*`, règle de publication
  inchangée). `datasets` les cite dans le panneau des couches (organisme,
  licence, date), `attribution` sur la carte et dans l'image PNG, la fiche
  avec les versions effectivement lues.
- **Pas d'export de fichier.** Un résultat dérivé de sources aux licences
  différentes (dont l'ODbL, à partage à l'identique) n'est pas redistribué
  comme fichier : `exportAllowed` doit valoir `false`, `/api/v1/export`
  répond `403 export_forbidden` avec un message propre et le menu d'export
  l'explique. Les résultats restent consultables (carte, fiche, endpoint
  générique de l'ADR 0002).
- Ces couches n'ont pas de fiche d'Infrastructure (`/infrastructures/{id}` :
  404), pas d'indicateur au dashboard et ne sortent pas dans la recherche
  d'Infrastructures.

## Réutiliser le mécanisme

- **Choroplèthe des communes (#31, accessibilité)** : `territory: commune`,
  `renderMode: tiles` (≈ 35 000 contours) ; les colonnes numériques se
  filtrent par `kind: range`. Une coloration continue (rampe) n'existe pas
  encore : l'ajouter au `style` du catalogue (validation Go, expression
  MapLibre, légende) est le complément attendu.
- **Résidus par département (#32)** : `territory: departement`, une colonne
  de résidu ; même besoin d'une rampe divergente.
- **Regroupements de points (#31, DBSCAN)** : la géométrie vient alors de
  l'analyse et non d'un territoire ; il faudra un autre mode de `relation`
  (colonne géométrique de la table), à valider de la même façon.

## Conséquences

- Une analyse cartographiée = sa table (migration), sa couche au catalogue et
  ses colonnes ; aucune route ni requête spécifique.
- Les groupes sont renumérotés à chaque calcul : un lien de vue filtré sur un
  groupe désigne le groupe d'un calcul donné (la légende et la fiche donnent
  le libellé du calcul en cours).
- `GET /api/v1/layers` lit la base (dernier calcul de chaque couche
  d'analyse) : une requête légère par couche et par chargement de page.
