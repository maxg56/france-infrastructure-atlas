# Sources de données

Chaque source est évaluée **avant** l'écriture de son adaptateur. Seule une
évaluation positive permet de déclarer le Dataset `approved` dans son
adaptateur ; le pipeline refuse de publier tout autre statut.

## Données sous ODbL

Les lignes et les gares de la SNCF sont sous
[Open Database License 1.0](https://opendatacommons.org/licenses/odbl/1-0/),
comme les données OpenStreetMap des fonds de carte CARTO. Pour les données de
la SNCF, une instance de l'atlas ouverte au public doit :

- **citer la source et la licence** : les fiches, le dashboard et les exports
  de données le font, avec un lien vers la licence. **La carte et les images
  PNG nomment la source et la licence, mais sans son adresse** ;
- **garder sous ODbL les données dérivées** : les lignes et gares importées,
  ainsi que, notamment, les résultats des analyses `typologie` et `accessibilite`, qui
  utilisent les gares ;
- **donner accès gratuitement à ces données dérivées**, ou à la méthode qui les
  produit : le code des imports (`internal/sources/sncf`), les migrations et le
  module `analytics` décrivent cette méthode. L'instance doit donc renvoyer
  vers ce dépôt, ou vers le code modifié si elle en utilise une autre version.
  **L'interface n'affiche pas encore ce lien.**

Les autres sources de l'atlas ne sont pas concernées. Cette section résume la
lecture du projet ; le texte de la licence fait foi.

## Territoires — contours administratifs (Etalab, d'après IGN Admin Express)

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Etalab / DINUM, d'après IGN Admin Express |
| Licence       | Licence Ouverte v2.0 — réutilisation libre avec mention de la source |
| URL           | <https://etalab-datasets.geo.data.gouv.fr/contours-administratifs/> |
| Millésime     | 2026, contours simplifiés à 100 m |
| Contenu       | Régions, départements, communes et arrondissements municipaux (Paris, Lyon, Marseille), avec contours |
| Périmètre     | 13 régions métropolitaines, 96 départements, ~35 000 communes ; outre-mer exclu (MVP) |
| Usage         | Rattachement des Infrastructures (jointure spatiale, ou commune pour les sources localisées à la commune), filtres territoriaux, recherche de lieux, emprise des territoires, contours et superficies des couches d'analyse (typologie des départements, résidus de la régression) |
| Chargement    | `worker territoires` |

Le centre d'une commune est son centroïde, ou un point de sa surface si le
centroïde tombe hors du contour. Un objet hors de tout département (côtier,
en mer) est rattaché au département le plus proche à moins de 0,2° ; au-delà,
il reste sans territoire. Limite : un point situé juste de l'autre côté d'une
frontière terrestre serait lui aussi rattaché à un département français.

## Registre national des installations de production et de stockage d'électricité — ODRE

Dataset `odre-registre-production` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | ODRE (RTE, Enedis, gestionnaires de réseaux) |
| Licence       | Licence Ouverte v2.0 (Etalab) |
| URL           | <https://odre.opendatasoft.com/explore/dataset/registre-national-installation-production-stockage-electricite-agrege/> |
| Fréquence     | Mensuelle |
| Couverture    | ~141 600 lignes, dont ~33 600 agrégats de petites installations (< 36 kW) |
| Précision     | **Aucune coordonnée** : localisation à la commune (code INSEE) |
| Import        | `worker import odre-registre-production` |

**Périmètre retenu.** Installations individuelles (`nbInstallations = 1`)
d'au moins **1 MW**, soit ~8 500 installations — les « grandes
infrastructures » du PRD. Les agrégats et les installations plus petites sont
comptés comme *ignorés* dans l'ImportJob.

**Attributs publics (liste blanche).** `filiere`, `technologie`,
`combustible`, `puissance_mw` (convertie depuis les kW de la source),
`statut` (régime d'exploitation), `date_mise_en_service`, `nb_groupes`.

**Exclus délibérément.** Tout ce qui décrit le raccordement au réseau :
poste source, tension et mode de raccordement, zone S3REnR, gestionnaire de
réseau. Conformément au PRD, les postes et raccordements ne sont pas diffusés.

**Limites connues.**
- Les installations sont placées au centroïde de leur commune : plusieurs
  installations d'une même commune partagent le même point.
- Certaines installations sont publiées par la source sous le nom
  « Confidentiel » ; le nom est repris tel quel.
- Les installations d'outre-mer (~210) sont ignorées : hors périmètre du MVP.
- Une installation dont la commune est absente du référentiel (communes
  fusionnées, codes historiques) est rejetée et comptée dans l'ImportJob
  (5 au premier import réel, octobre 2026).

## Réseau ferré national — SNCF Réseau

Dataset `sncf-lignes` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | SNCF Réseau |
| Licence       | Open Database License (ODbL) v1.0 — attribution obligatoire ; partage à l'identique d'une base dérivée utilisée publiquement (voir [Données sous ODbL](#données-sous-odbl)) |
| Portail       | <https://ressources.data.sncf.com> |
| Jeux utilisés | `formes-des-lignes-du-rfn` (géométrie et statut des tronçons), `lignes-lgv-et-par-ecartement` (type), `liste-des-lignes-electrifiees` (électrification), `regime-dexploitation-des-lignes` (nom de ligne, nombre de voies), `vitesse-maximale-nominale-sur-ligne` |
| Fréquence     | Irrégulière (dernières mises à jour 2020–2022) |
| Couverture    | ~1 600 tronçons, ~28 000 km dont ~2 500 km de LGV exploitées |
| Import        | `worker import sncf-lignes` |

**Construction des tronçons.** La base est le fichier de formes : un tronçon
est une ligne (`code_ligne`) entre deux points kilométriques, avec son statut.
Type, électrification, nombre de voies et vitesse proviennent des autres jeux,
rattachés par code de ligne : la valeur retenue est celle qui couvre la plus
grande partie du tronçon (les points kilométriques négatifs, « 000-377 »,
précèdent l'origine). Un tronçon publié en plusieurs morceaux devient une
seule géométrie multi-ligne.

**Normalisation.** Type : `lgv`, `classique`, `voie-etroite`. Électrification :
`25kv-ac`, `1-5kv-dc`, `autre` (15 kV 16⅔ Hz, 3 kV, 750–850 V par 3ᵉ rail),
`aucune`. Statut : `exploitee`, `neutralisee`, `fermee` (toutes variantes et
« retranchée »), `declassee`, `transferee`, `travaux` ; le libellé SNCF
d'origine est conservé (`statut_detail`).

**Exclus délibérément.** Les jeux décrivant la signalisation et la sécurité
(KVB, circuits de voie, liaison radio sol-train, cantonnement, traversées de
voie par le public) ne sont pas importés, conformément au PRD.

**Limites connues.**
- L'usage voyageurs ou fret n'est pas publié en open data : non disponible.
- Un tronçon partiellement électrifié prend l'électrification majoritaire.
- Les noms de lignes ne sont publiés que pour une partie du réseau ; à
  défaut, la ligne est nommée « Ligne <code> ».

## Gares de voyageurs — SNCF Gares & Connexions

Dataset `sncf-gares` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Licence       | Open Database License (ODbL) v1.0 — mêmes obligations (voir [Données sous ODbL](#données-sous-odbl)) |
| URL           | <https://ressources.data.sncf.com/explore/dataset/gares-de-voyageurs/> |
| Fréquence     | Quotidienne |
| Couverture    | ~2 800 gares, positionnées |
| Import        | `worker import sncf-gares` |

Catégorie DRG : A (nationale), B (régionale), C (locale) ; une gare classée
dans plusieurs segments (« A;B ») garde le plus élevé.

## Réseau routier national — Ministère de la Transition écologique

Dataset `rrn-routes` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Ministère de la Transition écologique (DGITM) |
| Licence       | Licence Ouverte v2.0 (Etalab) |
| URL           | <https://www.data.gouv.fr/fr/datasets/57a837e2c751df5b90bb5dd4/> (« Liaisons du réseau routier national ») |
| Format        | Archive shapefile annuelle (`VSMAP_TOUT`, Lambert-93) ; l'adaptateur prend la plus récente « Métropole SHP » |
| Fréquence     | Annuelle (référentiel au 1ᵉʳ janvier) |
| Couverture    | ~700 objets (route × département × gestionnaire) ; ~9 200 km d'autoroutes concédées |
| Import        | `worker import rrn-routes` |

**Pourquoi pas OpenStreetMap ?** Le projet envisageait d'abord un extrait
OSM. Une extraction nationale via Overpass n'est pas raisonnable (≈ 212 000
voies dans l'emprise, plusieurs minutes pour un simple comptage, instances
publiques en échec) et OSM ne porte pas de gestionnaire fiable. La source
officielle couvre exactement le périmètre (autoroutes et routes nationales),
fournit le **gestionnaire** et relève de la Licence Ouverte.

**Périmètre retenu.** Autoroutes (`A…`) et routes nationales (`N…`), un seul
sens de circulation (portées `D` et `U`, la portée `G` doublant les chaussées
séparées). Bretelles, annexes et routes d'autres réseaux sont ignorées.

**Gestionnaires.** `concession` (liste fermée des sociétés concessionnaires :
ASF, APRR, SANEF, Cofiroute…), `etat` (DIR et anciennes DDE), `collectivite`
(routes transférées aux régions AURA et Grand Est, Collectivité européenne
d'Alsace, départements, métropoles, CCI), `autre` pour tout gestionnaire non
reconnu (à classer lors d'une prochaine mise à jour). Une route relevée sur sa
seule chaussée `G` est conservée.

**Limites connues.**
- Les itinéraires européens (E-roads) ne figurent pas dans cette source : non
  disponibles pour l'instant.
- Les autoroutes concédées en cours de construction ou récentes peuvent
  manquer jusqu'au référentiel suivant.
- Les lignes marquées supprimées dans le DBF ne sont pas détectées (le
  lecteur shapefile ne l'expose pas) ; aucune n'a été observée dans le
  millésime 2025.

## Séries électriques annuelles — ODRE

Cinq tables annuelles d'ODRE alimentent les séries historiques du dashboard
(adaptateur générique `odre.SeriesAdapter`, une table par Dataset). Statut
**approved** pour les cinq.

| Dataset | Table ODRE | Contenu | Unité |
|---------|------------|---------|-------|
| `odre-production-regionale` | [prod-region-annuelle-filiere](https://odre.opendatasoft.com/explore/dataset/prod-region-annuelle-filiere/) | Production par région et filière, depuis 2008 | GWh |
| `odre-consommation-regionale` | [consommation-annuelle-brute-regionale](https://odre.opendatasoft.com/explore/dataset/consommation-annuelle-brute-regionale/) | Consommation brute d'électricité par région (RTE) | GWh |
| `odre-consommation-nationale` | [consommation-annuelle-brute](https://odre.opendatasoft.com/explore/dataset/consommation-annuelle-brute/) | Consommation brute d'électricité, France | GWh |
| `odre-parc-national` | [parc-prod-par-filiere](https://odre.opendatasoft.com/explore/dataset/parc-prod-par-filiere/) | Parc installé par filière au 31 décembre, France | MW |
| `odre-parc-regional` | [parc-regional-annuel-prod-eolien-solaire](https://odre.opendatasoft.com/explore/dataset/parc-regional-annuel-prod-eolien-solaire/) | Parc éolien et solaire installé par région | MW |

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | ODRE (RTE ; GRTgaz/NaTran et Teréga pour les colonnes gaz, non importées) |
| Licence       | Licence Ouverte v2.0 (Etalab) |
| Fréquence     | Annuelle (tables mises à jour en début d'année) ; vérifiée mensuellement |
| Couverture    | Régions métropolitaines (Corse comprise) ou France entière ; outre-mer ignoré |
| Données       | Statistiques agrégées, sans géométrie ni information sur les ouvrages |
| Import        | `worker import <dataset>` |

**Aucune série inventée.** Une valeur absente (`null`) n'est pas remplacée par
zéro : l'année ou la filière manque simplement. Une ligne sans aucune valeur
est comptée comme *ignorée*. Les séries nationales viennent de tables
nationales : les valeurs régionales ne sont jamais additionnées. Seules les
colonnes numériques sont lues ; le détail fioul / charbon / gaz du parc
national (publié en texte) n'est pas importé, il est compris dans le
thermique fossile.

**Limites connues.** Les dernières années peuvent être provisoires (colonne
`statut_rte`, non importée). Le parc n'est publié par région que pour
l'éolien et le solaire. Aucune série n'existe à l'échelle départementale.

**Profondeur des séries.** Le nombre d'années n'est fixé ni par
l'adaptateur (il importe toutes les années publiées, sans borne) ni par les
seuils d'import (`MinCount` porte sur le nombre de valeurs, toutes années
et filières confondues). Seule la production régionale documente son début
(2008, soit 16 à 17 années selon le millésime) ; celui des autres tables
n'est pas documenté. Ce sont des séries annuelles, donc courtes : le nombre
réel d'années de chaque série, territoire et filière est mesuré à chaque
calcul de l'analyse `previsions` (`points`, `premiere_annee`,
`derniere_annee` dans `GET /api/v1/analytics/previsions`) et conditionne les
modèles qu'elle compare.

## Populations légales — INSEE

Dataset `insee-populations-legales` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | INSEE (recensement de la population) |
| Licence       | Licence Ouverte v2.0 (Etalab) — réutilisation libre avec mention de la source |
| URL           | <https://www.insee.fr/fr/statistiques/7739582> (populations légales 2021, en vigueur au 1ᵉʳ janvier 2024) ; archive `ensemble.zip` |
| Format        | Archive de fichiers CSV (séparateur `;`, une ligne d'en-tête), un par niveau territorial ; l'adaptateur lit `donnees_departements.csv` : `REG;Région;DEP;Département;NBARR;NBCAN;NBCOM;PMUN;PTOT` (ou la variante `CODREG;REG;CODDEP;DEP;…`) |
| Fréquence     | Annuelle (fin décembre) ; vérifiée mensuellement |
| Couverture    | 96 départements métropolitains (Corse comprise) ; outre-mer ignoré |
| Données       | Statistique agrégée, sans géométrie |
| Import        | `worker import insee-populations-legales` |

**Valeur importée.** La **population municipale** (`PMUN`) : la population
statistique de référence, sans les doubles comptes de la population totale
(`PTOT`, qui ajoute les personnes comptées à part : étudiants, internats,
casernes…). Chaque département donne une valeur de la série `population`
(`published_series_points` : `territory` = code du département, `period` =
millésime, `key` vide), versionnée et publiée comme les autres séries. Une
ligne de l'outre-mer est comptée *ignorée* ; une population illisible aussi
(et la vérification du volume refuse un fichier tronqué : au moins 90
départements, et pas plus de 50 % de perte par rapport à la version publiée).

**Pourquoi une série et pas un attribut des territoires ?** La population est
une statistique datée et sous licence, publiée par une source : elle passe par
le pipeline d'import (licence, versions, ImportJob, règle de publication) au
même titre que les séries électriques, plutôt que d'être chargée avec les
contours IGN, qui ne sont pas versionnés. La vue `published_series_points`
étant déjà ouverte au module `analytics`, aucun droit nouveau n'est
nécessaire. Seul le niveau départemental est importé : c'est celui des
analyses (régression de la capacité installée) ; les ~35 000 communes
pourront être ajoutées (même fichier, `donnees_communes.csv`) quand une
analyse en aura besoin.

**Millésime.** L'adaptateur importe un millésime fixé dans le code
(`insee.Vintage`, `insee.FileURL`) : l'URL de l'archive change à chaque
publication, et un changement de millésime est une décision (il change les
densités de toutes les analyses). Un seul millésime est publié à la fois
(chaque import remplace la version précédente). La série n'est pas montrée
par le dashboard, qui ne présente que des séries régionales et nationales.

**Limites connues.**
- Le millésime a deux ans de décalage avec sa publication et trois avec son
  entrée en vigueur (le recensement est réalisé par roulement sur cinq ans).
- **Import réel non vérifié** : l'adaptateur suit le format documenté par
  l'INSEE et il est testé sur une archive locale reproduisant ce format, mais
  le téléchargement depuis insee.fr n'a pas pu être exécuté depuis
  l'environnement de développement (proxy). Au premier import réel, vérifier
  l'URL de l'archive et l'en-tête du fichier : un en-tête différent fait
  échouer l'import (message « fichier source illisible ou incomplet ») sans
  toucher à la version publiée.

## Grands sites industriels — Géorisques (ICPE)

Dataset `georisques-icpe` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Ministère de la Transition écologique (Géorisques, base des installations classées) |
| Licence       | Licence Ouverte v2.0 (Etalab) |
| URL           | <https://www.georisques.gouv.fr/risques/installations/donnees> — API publique v1 (la v2 exige une inscription) |
| Fréquence     | Mise à jour continue ; importée chaque semaine |
| Précision     | Coordonnées de l'établissement (WGS 84) |
| Import        | `worker import georisques-icpe` |

**Périmètre retenu.** Établissements **IED** (directive sur les émissions
industrielles : les plus grandes installations) **en exploitation** des
divisions NAF 19 (cokéfaction et raffinage → `raffinage`), 20 (chimie →
`chimie`) et 24 (métallurgie, dont sidérurgie → `metallurgie`), soit ~440
établissements. Outre-mer et établissements en cessation ignorés.

**Attributs publics (liste blanche).** `activite` (libellé du secteur),
`regime` (autorisation, enregistrement…), `commune`, `code_aiot`
(identifiant Géorisques, pour retrouver la fiche officielle).

**Exclus délibérément.** Statut Seveso, rubriques ICPE, rapports
d'inspection, documents, adresse et SIRET : l'atlas reste documentaire et
ne décrit ni les dangers ni les quantités de substances.

**Généralisation.** La couche déclare `geometryPrecision: 0.01` : à
l'import, la position est ramenée sur une grille de 0,01° (≈ 1 km), après
le rattachement territorial calculé sur la position exacte, qui n'est pas
conservée.

## Aéroports — OurAirports

Dataset `ourairports-aeroports` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | OurAirports (projet collaboratif) |
| Licence       | Domaine public (<https://ourairports.com/data/>) |
| URL           | <https://davidmegginson.github.io/ourairports-data/airports.csv> |
| Fréquence     | Quotidienne ; importée mensuellement |
| Import        | `worker import ourairports-aeroports` |

**Périmètre retenu.** Aéroports de France métropolitaine (pays `FR` ;
l'outre-mer y est rangé sous d'autres pays) **avec vols réguliers** : type
`large_airport` → `grand-aeroport`, `medium_airport` → `aeroport-regional`
(~46). Aérodromes, héliports et bases militaires sont exclus.
Attributs : `iata`, `icao`, `commune`.

## Ports — Wikidata

Dataset `wikidata-ports` — statut **approved** (CC0).

**Sélection.** Éléments situés en France, avec coordonnées et non fermés,
qui sont des ports (classe *port* et sous-classes) ou des opérateurs
portuaires (les grands ports maritimes y sont souvent décrits comme des
organisations). Sont retenus : les terminaux méthaniers
(`terminal-methanier`), les ports intérieurs et fluviaux (`fluvial`), et
comme ports maritimes de commerce (`maritime`) les grands ports maritimes,
les ports autonomes, les ports de commerce ou maritimes et tout port doté
d'un code UN/LOCODE (lieu de commerce). Ports de plaisance, de pêche,
militaires, patrimoniaux et haltes nautiques sont exclus, ainsi que
l'outre-mer. ~60 ports. Attributs : `locode`, `wikidata`.

**Limites connues.** La couverture dépend de Wikidata : certains grands
ports (Rouen, La Rochelle) n'y sont pas typés comme ports et manquent ;
quelques petits ports de canal sont classés « fluvial ». Aucune source
officielle ouverte et géolocalisée des ports de commerce n'a été trouvée
(la World Port Index de la NGA, dans le domaine public, refuse les
téléchargements automatisés).

## Plateformes logistiques — SDES (évalué, non importé)

Le répertoire des entrepôts et plateformes logistiques du SDES (Licence
Ouverte) n'est diffusé qu'agrégé (région, département, EPCI, aires
logistiques, avec secret statistique) : aucune plateforme n'est localisée.
Les contours des « aires logistiques » sont publiés en GeoPackage ; ils
pourront former une couche surfacique lorsque le pipeline lira ce format.

## Lignes du réseau de transport d'électricité — RTE (non utilisé)

Jeux examinés : `lignes-aeriennes-rte-nv`, `lignes-souterraines-rte-nv`
(ODRE, Licence Ouverte, juin 2026). **Aucune géométrie** n'y est publiée :
RTE a restreint l'accès aux données GPS de ses infrastructures pour des
raisons de sécurité publique. Conformément au PRD, l'atlas n'affiche pas ces
tracés et n'en reconstitue pas depuis d'autres sources (anciens exports,
OpenStreetMap) ; les jeux de postes électriques ne sont pas utilisés.
Voir [ADR 0001](adr/0001-pas-de-trace-des-lignes-rte.md).

## Centrales électriques — Wikidata

Dataset `wikidata-centrales` — statut **approved**.

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Wikidata (contributeurs) |
| Licence       | CC0 1.0 (domaine public) — aucune obligation ; l'atlas cite la source |
| Accès         | Service SPARQL <https://query.wikidata.org/sparql>, une requête (~2 s) |
| Couverture    | ~420 centrales situées en France avec coordonnées, ~60 % avec puissance installée |
| Fréquence     | Hebdomadaire (base collaborative, mise à jour en continu) |
| Import        | `worker import wikidata-centrales` |

**Rôle.** Le registre ODRE place les installations au centre de leur commune ;
Wikidata positionne précisément les grandes centrales. Les deux sources
alimentent la couche « Installations de production ».

**Filière.** Déduite des types directs de chaque centrale par une table
explicite (centrale nucléaire, parc éolien terrestre, centrale de
pompage-turbinage, barrage hydroélectrique…) ; en cas de plusieurs types, la
filière la plus spécifique l'emporte (une usine marémotrice est
« énergies marines », pas « hydraulique »). Les anciennes centrales et les
projets sont ignorés.

### Dédoublonnage ODRE ↔ Wikidata

Règle déclarée dans le catalogue (`dedup` de la couche) et recalculée après
chaque import de l'une ou l'autre source :

1. Candidats : enregistrements ODRE de **même filière** à moins de **10 km**
   d'une centrale Wikidata.
2. Si la **somme** des puissances des candidats vaut la puissance de la
   centrale à **10 %** près, la centrale les absorbe tous (les réacteurs ou
   groupes d'une même centrale : Gravelines, 6 × 910 MW = 5 460 MW).
3. Sinon, le candidat dont la puissance est la plus proche est absorbé s'il
   est lui-même à 10 % près.
4. Un enregistrement n'est absorbé que par la centrale la plus proche ; une
   centrale sans puissance publiée n'absorbe rien.

L'objet servi est la centrale Wikidata (position précise) ; sa fiche liste
les enregistrements ODRE absorbés. Le nombre d'enregistrements fusionnés est
noté dans l'ImportJob (≈ 300 en octobre 2026). La tolérance est volontairement
stricte : deux installations proches mais distinctes ne sont jamais fusionnées
par coïncidence de puissance — au prix de doublons résiduels quand les
sources divergent de plus de 10 %. Les centrales fermées (date de
dissolution ou de fin de service dans Wikidata) sont ignorées ; le
pompage-turbinage est classé « stockage », comme dans le registre ODRE.

Limites connues :
- quand des unités sont plus proches d'une autre centrale, elles lui sont
  attribuées sans que la règle de somme de la première soit réévaluée ;
- le rang « dans la région » de la fiche compare des centrales entières
  (Wikidata) et des unités (ODRE).
