# ADR 0001 — Pas de tracé des lignes du réseau de transport d'électricité

- **Statut :** accepté
- **Date :** 15 octobre 2026
- **Ticket :** #9 (« Lignes électriques 400 / 225 kV »)

## Contexte

Le ticket #9 prévoyait d'afficher les lignes publiques de transport (400 et
225 kV) en tuiles vectorielles, à partir des jeux ODRE / RTE.

Les jeux actuels de RTE sur ODRE — « Lignes aériennes RTE – nouveau
découpage » et « Lignes souterraines RTE – nouveau découpage » (Licence
Ouverte) — **ne contiennent plus aucune géométrie**. Leur description
indique : « RTE a fait évoluer l'accès aux données GPS des infrastructures
du réseau public de transport pour des raisons de sécurité publique ». Les
anciens jeux géolocalisés ont été retirés du portail.

Des tracés restent trouvables ailleurs : anciens exports départementaux
(DDT), OpenStreetMap (`power=line`).

## Décision

L'atlas **n'affiche pas les tracés des lignes de transport d'électricité**
et n'en reconstitue pas à partir d'autres sources.

Le PRD pose que « les postes, raccordements et tracés détaillés ne seront
intégrés que lorsque leur diffusion et leur réutilisation sont explicitement
autorisées » et exclut « l'exploitation de données géographiques soumises à
restriction ». L'exploitant a restreint ces données pour des raisons de
sécurité publique : utiliser une copie ancienne ou une source tierce
contournerait cette décision, quelle que soit la licence de la copie.

Les jeux RTE de postes électriques ne sont pas utilisés non plus.

## Conséquences

- La famille « Réseau électrique » ne présente pas de couche de lignes.
  La production (ticket #3) et les statistiques régionales de production et
  de consommation (ticket des séries historiques) restent dans le périmètre.
- Les données non géographiques publiées par RTE (liste des liaisons, niveau
  de tension, état, nombre de circuits) pourront alimenter des statistiques
  nationales si le besoin apparaît.
- Décision à revoir si RTE publie à nouveau des tracés, même généralisés,
  sous une licence de réutilisation.
