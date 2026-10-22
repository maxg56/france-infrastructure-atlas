# ADR 0003 — Couches du catalogue alimentées par une analyse

- **Statut :** accepté
- **Date :** 22 octobre 2026
- **Ticket :** #30 (« Typologie des territoires »), mécanisme étendu par #31
  (rampes de couleur, géométrie propre à l'analyse : accessibilité des
  communes, regroupements, autocorrélation) et repris par #32 (résidus de
  régression)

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
    territory: departement   # region | departement | commune (ou geometry, ci-dessous)
    name: nom                # facultatif : colonne qui titre la fiche
    limitations: …           # facultatif : ce que les résultats ne disent pas (fiche)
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

### Rampes de couleur (#31)

Une valeur numérique se lit par une **rampe continue** ; un écart à une
référence (un résidu autour de 0) par une **rampe divergente**. Les deux
sont déclarées dans le `style` de toute couche (d'analyse ou non) :

```yaml
  filters: [{ attribute: distance_gare_km, label: Gare la plus proche, kind: range, unit: km }]
  style:
    colorRamp:
      attribute: distance_gare_km   # un filtre range de la couche
      kind: continuous              # ou diverging
      stops:                        # valeurs croissantes, couleurs #rrggbb
        - { value: 0, color: "#ffffcc" }
        - { value: 30, color: "#253494" }
      noDataColor: "#94a3b8"        # facultatif (défaut) : objets sans valeur
```

```yaml
    colorRamp:                      # #32 : résidus centrés sur 0
      attribute: residu
      kind: diverging
      center: 0                     # un palier intérieur : valeurs des deux côtés
      stops: [{ value: -2, color: "#2166ac" }, { value: 0, color: "#f7f7f7" }, { value: 2, color: "#b2182b" }]
```

- **Validation Go** (chargement du catalogue) : attribut déclaré comme
  filtre `range` (les tuiles le portent alors en nombre), au moins deux
  paliers de valeurs strictement croissantes, couleurs `#rrggbb`, pas de
  `colorBy` ni de `groups` en même temps ; `center` interdit pour une rampe
  continue, obligatoire pour une rampe divergente et égal à l'un de ses
  paliers intérieurs.
- **Carte** : expression MapLibre `interpolate linear` entre les paliers
  (interpolation RVB), couleur des extrémités au-delà, `noDataColor` pour
  une valeur absente ou non numérique ; la couleur d'une icône posée sur un
  disque suit le palier le plus proche. L'infobulle calcule la même couleur
  (`rampColor`, testée contre les valeurs attendues).
- **Légende** : barre en dégradé, paliers placés selon leur valeur,
  libellés avec l'unité du filtre (« ≤ 0 km », « ≥ 30 km », le centre d'une
  rampe divergente marqué « neutre ») et la couleur « Sans valeur ».
- **Image PNG** : la bande de légende liste les mêmes paliers et « Sans
  valeur » (pastilles de couleur), dans l'image et ses métadonnées.
- Les paliers sont des valeurs fixes du catalogue, pas des quantiles du
  dernier calcul : la légende reste comparable d'un calcul à l'autre.

### Géométrie propre à l'analyse (#31)

Quand les lignes ne sont pas des territoires (regroupements d'installations
calculés par l'analyse), la couche déclare `geometry` à la place de
`territory` :

```yaml
  geometryType: point          # point | line | polygon, selon la colonne
  analytics:
    analysis: regroupements
    geometry: geom             # colonne geometry(Point, 4326) de la table
    key: regroupement          # identifiant d'une ligne dans un calcul
    name: libelle              # nom de l'objet (carte, recherche q, fiche)
```

- La table porte aussi les colonnes `region` et `departement` (codes, ou
  NULL) : les filtres de territoire les lisent, comme pour une
  Infrastructure. L'analyse les déduit de ses propres données (pour un
  regroupement : le département de sa plus grande puissance).
- Un objet a pour identifiant `<couche>:<key>`, pour nom la colonne `name`,
  pour géométrie la colonne `geometry` ; ses attributs sont les autres
  colonnes (ni `run_id`, ni ces colonnes structurelles).
- Au démarrage de l'API, la colonne doit être une `geometry` du type de la
  couche (`Point`/`MultiPoint`, `LineString`/`MultiLineString`,
  `Polygon`/`MultiPolygon`, d'après son modificateur de type), en
  EPSG:4326, avec un index GiST (filtres d'emprise et tuiles) ; sinon l'API
  refuse de démarrer.
- Une couche de points d'analyse peut dimensionner ses symboles
  (`style.sizeBy`) : elle n'a ni indicateur au dashboard ni rang dans une
  fiche d'Infrastructure, les deux autres usages de cet attribut.
- L'endpoint générique (ADR 0002) sert la colonne géométrique en GeoJSON
  (conversion de PostGIS) : une telle table reste petite (quelques
  centaines de lignes).

### Validation

Au chargement du catalogue : nom d'analyse valide ; soit un niveau de
territoire valide avec `geometryType: polygon` et sans `key`, soit
`geometry`, `key` et `name`, trois colonnes distinctes autres que `region`
et `departement` ; `datasets` non vide, `exportAllowed: false`, ni `dedup`,
ni `geometryPrecision` (réservés aux Infrastructures), `sizeBy` seulement
sur des points à géométrie propre ; aucun filtre ni ligne de fiche sur
`subcategory` ou sur une colonne structurelle (territoire, clé, nom,
géométrie) ; identifiant de couche différent de tout identifiant de Dataset
(les identifiants `<couche>:<code>` ne doivent pas ressembler à ceux des
Infrastructures, `<dataset>:<id source>`). Pour des groupes : colonnes
valides, filtre énuméré déclaré **sans valeurs** sur `groups.attribute`, pas
de `colorBy` (déduit), au moins une couleur. Un filtre sur le groupe accepte
toute valeur bien formée (paramètre SQL), les groupes n'étant connus qu'au
calcul.

Au démarrage de l'API, après les migrations : la table
`analytics.analytics_<analyse>` de chaque couche d'analyse doit exister avec
la colonne du territoire (ou la clé, le nom, la géométrie, `region` et
`departement`) et toutes les colonnes que la couche lit (filtres, groupes,
fiche), et une colonne géométrique doit avoir le type, le SRID et l'index
attendus ; sinon l'API refuse de démarrer.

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
  `renderMode: tiles` (≈ 35 000 contours), rampe continue sur le score,
  `name` (« Saint-Malo (35) ») pour titrer la fiche, `limitations`
  (« distances à vol d'oiseau… ») ; les colonnes numériques se filtrent par
  `kind: range`. `minZoom: 8` : sur un banc de 35 000 communes, une tuile du
  zoom 6 pèse près de 1 Mo (1,4 s), une tuile du zoom 8 65 Ko (0,12 s).
- **Zones chaudes et froides (#31, Moran local)** : deux couches sur la même
  analyse (`autocorrelation`), une par filière, colorées par `colorBy` sur la
  colonne de zone (valeurs fixes, déclarées au catalogue).
- **Résidus par département (#32)** : couche `regression-residus`,
  `territory: departement`, résidu studentisé déclaré en filtre `range` et
  coloré par une rampe divergente centrée sur 0 (paliers fixes à ±1 et ±2),
  filtre `boolean` sur les départements influents, `limitations` pour
  rappeler qu'il s'agit d'une association et non d'une causalité.
- **Regroupements de points (#31, DBSCAN)** : géométrie propre à
  l'analyse (section ci-dessus), points dimensionnés par leur puissance.

## Conséquences

- Une analyse cartographiée = sa table (migration), sa couche au catalogue et
  ses colonnes ; aucune route ni requête spécifique.
- Les groupes sont renumérotés à chaque calcul : un lien de vue filtré sur un
  groupe désigne le groupe d'un calcul donné (la légende et la fiche donnent
  le libellé du calcul en cours).
- `GET /api/v1/layers` lit la base (dernier calcul de chaque couche
  d'analyse) : une requête légère par couche et par chargement de page.
