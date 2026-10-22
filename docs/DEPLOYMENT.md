# Déploiement en production

Cible : VPS Debian 13 avec Docker, **Coolify** (qui fournit **Traefik**) et
**Authelia**, domaine `atlas.example.com`.

> Les étapes marquées 👤 se font à la main, dans Coolify, chez le registrar ou
> dans la configuration d'Authelia. Le reste est décrit par `compose.yaml`.

## Architecture

```text
Internet ──HTTPS──▶ Traefik (Coolify) ──forward-auth──▶ Authelia
                        │ (autorisé)
                        ▼
                    frontend (nginx : SPA + relais /api)        réseau « coolify »
   ─────────────────────│──────────────────────────────────────────────────────
                        ▼                                       réseau interne
                       api ◀──────── db (PostGIS) ◀──── backup (pg_dump quotidien)
                                       ▲    ▲
                                       │    └──── analytics (à la demande : docker compose run)
                                     worker ──────▶ Internet (téléchargement des sources)
```

- Seul `frontend` est routé par Traefik, et toujours derrière le middleware
  forward-auth d'Authelia. **Aucun service ne publie de port** (vérifié en CI).
- Le réseau `internal` n'a pas de route vers l'extérieur ; seul le `worker` a
  en plus un accès sortant (`outbound`) pour télécharger les sources.
- Tous les conteneurs retirent toutes les capacités Linux (`cap_drop: ALL`)
  et tournent avec `no-new-privileges`. Seuls `db` et `backup` en rendent
  quelques-unes (`CHOWN`, `SETUID`, `SETGID`… : leur entrée prépare les
  fichiers puis bascule sur l'utilisateur `postgres`). `api`, `worker` et
  `frontend` ont un système de fichiers en lecture seule (`tmpfs` pour les
  fichiers temporaires).
  L'API et le worker sont des binaires statiques en image *distroless
  nonroot* ; le frontend est un nginx non privilégié ; `analytics` est une
  image Python qui tourne sous un utilisateur non root, système de fichiers
  en lecture seule.
- Chaque service a un healthcheck et `restart: unless-stopped`.

## 1. 👤 DNS

Créer un enregistrement `A` (et `AAAA` si IPv6) `atlas.example.com`
vers l'adresse du VPS.

## 2. 👤 Authelia

Authelia doit déjà tourner sur le serveur, attaché au réseau `coolify`, avec
un middleware Traefik forward-auth déclaré par ses labels :

```yaml
labels:
  - traefik.http.middlewares.authelia.forwardAuth.address=http://authelia:9091/api/authz/forward-auth
  - traefik.http.middlewares.authelia.forwardAuth.trustForwardHeader=true
  - traefik.http.middlewares.authelia.forwardAuth.authResponseHeaders=Remote-User,Remote-Groups,Remote-Email,Remote-Name
```

Règles d'accès dans `configuration.yml` — l'atlas est privé, la double
authentification est exigée pour l'administration :

```yaml
access_control:
  default_policy: deny
  rules:
    # Administrateurs : double authentification (TOTP ou WebAuthn).
    - domain: atlas.example.com
      subject: ['group:atlas-admins']
      policy: two_factor
    # Lecteurs autorisés (étudiants, chercheurs…) : accès en lecture.
    - domain: atlas.example.com
      subject: ['group:atlas-lecteurs']
      policy: one_factor
```

L'atlas n'a pas d'écran d'administration : l'administration se fait sur le
serveur (Coolify, `docker compose exec`). Pour exiger la double
authentification de tous, passer la seconde règle en `two_factor`.

## 3. 👤 Application dans Coolify

1. *New Resource* → *Docker Compose* depuis le dépôt GitHub
   `maxg56/france-infrastructure-atlas`, branche `main`, fichier
   `compose.yaml`.
2. **Ne pas renseigner de domaine dans Coolify pour le service `frontend`** :
   le routage (domaine, HTTPS, middleware Authelia) est déclaré par les labels
   Traefik de `compose.yaml`, à partir des variables ci-dessous. Un domaine
   saisi dans Coolify y ajouterait un second routeur, sans Authelia.
3. Variables d'environnement (onglet *Environment Variables*) — voir
   `.env.example` pour la liste complète :

   | Variable | Valeur |
   |----------|--------|
   | `POSTGRES_USER` | `atlas` |
   | `POSTGRES_PASSWORD` | secret long et aléatoire (`openssl rand -base64 32`) — **obligatoire** |
   | `ATLAS_DOMAIN` | `atlas.example.com` — **obligatoire** |
   | `PROXY_NETWORK` | `coolify` (réseau du proxy de Coolify) |
   | `TRAEFIK_CERT_RESOLVER` | `letsencrypt` (résolveur de Coolify) |
   | `AUTHELIA_MIDDLEWARE` | `authelia@docker` (nom déclaré à l'étape 2) |
   | `BACKUP_HOUR`, `BACKUP_KEEP_DAYS` | `3`, `14` |
   | `ATLAS_ANALYTICS_PASSWORD` | secret hexadécimal (`openssl rand -hex 32`) ; facultatif : vide, le module analytics ne peut pas se connecter |

   Aucun secret n'est dans le dépôt ; `compose.yaml` refuse de démarrer sans
   `POSTGRES_PASSWORD` ni `ATLAS_DOMAIN`.
4. *Deploy*. Coolify construit les images (`Dockerfile`, cibles `api` et
   `frontend`) et démarre la pile. Les volumes `db-data` et `backups` sont
   persistants.

> Commandes `docker compose` ci-dessous : sur le serveur, Coolify nomme le
> projet d'après l'identifiant de la ressource. Ajoutez `-p <identifiant>`
> (visible dans Coolify, ou `docker compose ls`), ou utilisez le terminal du
> conteneur dans l'interface de Coolify.

## 4. Premier chargement des données

Rien à faire : au démarrage sur une base vide, le `worker` charge les
territoires puis importe chaque source (quelques minutes en tout). Suivre :

```sh
docker compose -p <projet coolify> logs -f worker
```

L'état de chaque source est visible dans l'atlas (sous chaque couche) et sur
`/api/v1/datasets`. Un import à la main :

```sh
docker compose exec worker /app/worker import <source>          # sources : /app/worker sources
docker compose exec worker /app/worker import --force <source>  # publier malgré une baisse de volume attendue
```

## 5. Vérifications après déploiement

- `https://atlas.example.com` redirige vers Authelia, puis affiche
  la carte.
- `docker compose ps` : tous les services `healthy`.
- `curl -sI https://atlas.example.com` sans session : réponse
  d'Authelia (302 ou 401), jamais la page de l'atlas.
- Aucun port publié : `docker compose ps --format '{{.Ports}}'` ne contient
  aucune adresse de l'hôte.

## Analyses (module analytics)

Le service `analytics` n'est démarré ni par le déploiement ni par `up` (profil
`analytics`) et rien ne le planifie : une analyse se lance à la main, une fois
l'API démarrée (elle applique les migrations et le mot de passe du rôle) :

```sh
docker compose run --rm analytics comptages   # analyses disponibles : sans argument
```

Le job se connecte avec le rôle `atlas_analytics` (`ATLAS_ANALYTICS_PASSWORD`) :
lecture des seules vues publiées et des communes, écriture du seul schéma
`analytics`. Il reste sur le réseau `internal`, sans accès sortant ni port.
Changer le mot de passe : modifier la variable puis redéployer (l'API le
repose à chaque démarrage). Le résultat est servi par
`/api/v1/analytics/<analyse>` ; le contrat est décrit dans
[`adr/0002-module-analytics.md`](adr/0002-module-analytics.md).

## Sauvegardes et restauration

Le service `backup` fait un `pg_dump` (format personnalisé, compressé) au
démarrage puis chaque jour à `BACKUP_HOUR` UTC, dans le volume `backups`, et
supprime les sauvegardes de plus de `BACKUP_KEEP_DAYS` jours. Il est
`unhealthy` s'il n'existe aucune sauvegarde de moins de deux jours.

👤 Copier régulièrement le volume `backups` hors du serveur (par exemple avec
la sauvegarde S3 de Coolify ou `rsync`) : une sauvegarde sur le même disque
ne protège pas d'une perte du serveur.

Restauration (procédure testée le 15 octobre 2026 sur une copie de
production : 13 432 infrastructures et 34 791 communes restaurées à
l'identique) :

```sh
docker compose exec backup ls -lt /backups               # choisir une sauvegarde
docker compose stop api worker
docker compose exec backup sh /scripts/restore.sh /backups/atlas-<date>.dump
docker compose start api worker
```

`restore.sh` supprime puis recrée chaque objet de la base (`pg_restore
--clean`). Une sauvegarde peut aussi être restaurée dans une base vide
(nouveau serveur) : déployer la pile, arrêter `api` et `worker`, restaurer.

## Mises à jour

Un push sur `main` (ou *Redeploy* dans Coolify) reconstruit et redémarre la
pile ; les migrations de base sont appliquées au démarrage de l'API et du
worker, sous verrou. nginx résout l'adresse de l'API (alias `atlas-api`) à
chaque requête : un redéploiement de l'API ne coupe pas le site.

Le `worker` est `unhealthy` si la base ne répond pas ou si son planificateur
n'a pas donné signe de vie depuis une heure (import bloqué).

La CI (`.github/workflows/ci.yml`) teste le code, analyse les images `api`,
`frontend` et `analytics` (Trivy : échec sur toute vulnérabilité **critique**
corrigeable) et vérifie que `compose.yaml` ne publie aucun port, services à la
demande compris.

## Sécurité — récapitulatif

| Exigence (PRD § 9) | Mise en œuvre |
|--------------------|---------------|
| HTTPS obligatoire | Routeur Traefik sur l'entrée `https`, certificat Let's Encrypt |
| Authelia + Traefik | Middleware forward-auth sur l'unique routeur |
| MFA pour l'administration | Règle `two_factor` pour `atlas-admins` |
| Pas de port de base exposé | Aucun port publié, réseau `internal` sans sortie |
| Pas de secret dans le dépôt | Variables Coolify ; `compose.yaml` exige `POSTGRES_PASSWORD` ; aucune migration ne contient de mot de passe |
| Analyses sans écriture sur les données publiées | Rôle `atlas_analytics` : lecture des vues `published_*` et de `communes`, écriture du seul schéma `analytics` (vérifié par les tests) |
| Permissions minimales | `cap_drop: ALL`, `no-new-privileges`, lecture seule, images non root |
| Images analysées | Trivy en CI |
| En-têtes HTTP | CSP stricte (pas de script en ligne ; hôtes cartographiques dans `ATLAS_CSP_MAP_HOSTS`), `nosniff`, `Referrer-Policy`, `frame-ancestors 'none'` |
| HTTP → HTTPS | Routeur `http` qui redirige vers `https` |
