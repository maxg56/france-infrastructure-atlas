# France Infrastructure Atlas — Contexte du domaine

Atlas cartographique privé des infrastructures publiques françaises (France
métropolitaine, Corse comprise). Projet **documentaire** : aucune analyse de
vulnérabilité, aucune donnée non publique.

## Glossaire

- **Famille** — grand groupe d'infrastructures : réseau électrique, production
  énergétique, ferroviaire, routier, industrie et logistique. Porte la couleur
  commune à la carte, la légende et le dashboard.
- **Couche** (*Layer*) — ensemble affichable et activable d'Infrastructures
  d'une même Famille, avec son style, ses filtres et son mode de rendu
  (`tiles` : tuiles vectorielles ; `features` : GeoJSON paginé par emprise).
  Les Couches sont déclarées dans le **catalogue** (`configs/layers.yaml`),
  seule source dont le frontend dérive le panneau des couches, les filtres et
  la légende.
- **Dataset** — jeu de données source versionné : organisme, licence, URL,
  date de publication, date d'import, statut de validation
  (`pending` | `approved` | `rejected`). Seul un Dataset `approved` est publié.
- **Infrastructure** — objet géographique normalisé, rattaché à exactement un
  Dataset, avec des attributs publics limités à une liste blanche par source.
- **ImportJob** — une exécution du pipeline d'import pour une source : statut,
  compteurs, erreurs, durée.
- **Territoire** — région, département ou commune (référentiel IGN).
- **Analyse** — calcul statistique du module `analytics/` (Python) sur les
  données publiées uniquement, avec sa méthode documentée (notebook) et sa
  table de résultats `analytics.analytics_<analyse>`. Chaque **exécution**
  (*run*) enregistre la version de la méthode, ses paramètres et les versions
  des Datasets lues ; seule la dernière est conservée et servie.
- **Prévision** — projection d'une série annuelle par l'analyse `previsions`,
  avec ses intervalles de prédiction. Un modèle qui ne fait pas nettement
  mieux que la **baseline** (dernière valeur reconduite) en backtest
  walk-forward ne produit pas de prévision.
- **Couche d'analyse** — Couche du catalogue qui montre le dernier calcul
  d'une Analyse plutôt que des Infrastructures : un Territoire par ligne,
  dessiné avec son contour, ou un objet de l'analyse avec sa propre
  géométrie (famille « Analyses territoriales »). Elle cite les
  Datasets lus mais n'a ni licence propre ni export de fichier (ADR 0003).
- **Accessibilité** — distance à vol d'oiseau du centre d'une commune à la
  gare de voyageurs, à l'aéroport et au port de commerce publiés les plus
  proches, résumée en un score de 0 à 100 ; pas un temps de trajet.
- **Regroupement** — ensemble d'au moins trois installations éoliennes ou
  solaires proches de proche en proche (DBSCAN, 5 km), résumé par son centre,
  son rayon et sa puissance : un pôle de parcs, pas un parc.
- **Zone chaude / froide** — département dont la puissance installée
  (éolienne ou solaire) et celle de ses voisins sont toutes deux fortes
  (chaude) ou faibles (froide), significativement (indice local de Moran).
- **Typologie** — Analyse qui range les départements en groupes de profils
  d'infrastructures voisins ; chaque groupe a un libellé, une description et
  ses départements les plus typiques.
- **Résidu** — écart d'un département à la capacité renouvelable qu'attend
  l'Analyse `regression` d'après sa superficie, sa densité de population et sa
  densité industrielle : au-dessus (> 0) ou en dessous (< 0) de l'attendu. Une
  association statistique, jamais une explication causale.

## Décisions

Les décisions structurantes sont consignées dans [`docs/adr/`](docs/adr/).

## Garde-fous

- Statut de licence `approved` obligatoire pour publier un Dataset.
- Liste blanche d'attributs par source : un attribut non déclaré n'est jamais
  stocké ni servi.
- Une erreur d'import conserve la dernière version publiée ; la publication
  d'une nouvelle version est atomique.
- Une donnée dont l'exploitant a restreint la diffusion (tracés des lignes
  RTE, postes électriques) n'est pas reconstituée depuis d'autres sources.
