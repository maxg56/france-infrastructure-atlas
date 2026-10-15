# Sources de données

Chaque source est évaluée **avant** l'écriture de son adaptateur. Seule une
évaluation positive permet de déclarer le Dataset `approved` dans son
adaptateur ; le pipeline refuse de publier tout autre statut.

## Territoires — contours administratifs (Etalab, d'après IGN Admin Express)

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Etalab / DINUM, d'après IGN Admin Express |
| Licence       | Licence Ouverte v2.0 — réutilisation libre avec mention de la source |
| URL           | <https://etalab-datasets.geo.data.gouv.fr/contours-administratifs/> |
| Millésime     | 2026, contours simplifiés à 100 m |
| Contenu       | Régions, départements, communes et arrondissements municipaux (Paris, Lyon, Marseille), avec contours |
| Périmètre     | 13 régions métropolitaines, 96 départements, ~35 000 communes ; outre-mer exclu (MVP) |
| Usage         | Rattachement des Infrastructures (jointure spatiale, ou commune pour les sources localisées à la commune), filtres territoriaux, recherche de lieux, emprise des territoires |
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
