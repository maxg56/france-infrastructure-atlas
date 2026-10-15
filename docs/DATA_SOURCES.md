# Sources de données

Chaque source est évaluée **avant** l'écriture de son adaptateur. Seule une
évaluation positive permet de déclarer le Dataset `approved` dans son
adaptateur ; le pipeline refuse de publier tout autre statut.

## Référentiel des communes — geo.api.gouv.fr

| Critère       | Évaluation |
|---------------|------------|
| Organisme     | Etalab / DINUM, d'après IGN Admin Express |
| Licence       | Licence Ouverte v2.0 — réutilisation libre avec mention de la source |
| Contenu       | Code INSEE, nom, département, région, centroïde des communes et arrondissements municipaux |
| Fréquence     | Annuelle (millésime Admin Express) |
| Usage         | Localiser les installations publiées à la commune ; rattachement région / département |
| Chargement    | `worker communes` |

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
- Une installation dont la commune est absent du référentiel (communes
  fusionnées, codes historiques) est rejetée et comptée dans l'ImportJob
  (5 au premier import réel, octobre 2026).
