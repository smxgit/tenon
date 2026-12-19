# Les conteneurs

`tenon release` construit l'image de conteneur elle-même, sans Docker ni
Dockerfile : le binaire sur une base vide, pour que l'image ne contienne
rien dont un attaquant pourrait se servir.

## L'image

Renseignez `build.outputs.image` dans `tenon.yaml` (voir [Compiler et
publier](./build#tenon-yaml)). L'image de chaque cible linux contient :

| | |
| --- | --- |
| Base | `scratch` (vide) ; une autre base doit être fixée par empreinte (`image@sha256:…`) pour que les versions restent reproductibles |
| Fichiers | le binaire dans `/app/`, les certificats d'autorité (un paquet Mozilla que Tenon fixe), `/tmp`, et `/data` accessible en écriture à l'utilisateur |
| Utilisateur | `65532:65532`, jamais root |
| Dossier de travail | `/data`, où peut vivre une base SQLite |
| Environnement | `TENON_PROFILE=prod` |
| Port | `8080` ; le port de management (`/livez`, `/readyz`) est à publier pour les sondes seulement |
| Tags | la version et `latest`, ou `tags:` |

Pour l'essayer sans registre :

```sh
docker load -i dist/shop_0.1.0_image_linux_amd64.tar
```

`tenon release --push` la pousse avec le SBOM de chaque plateforme
attaché. Pour construire l'image vous-même, `outputs.dockerfile` écrit un
Dockerfile qui construit la même image à partir des binaires de
`dist/`.

## Les fichiers de déploiement

`outputs.deploy` écrit des fichiers prêts à adapter dans `dist/deploy` :
`compose`, `kustomize` (une base et des surcouches `dev`/`prod`),
`helm`, `systemd` et `launchd`. Ils suivent les mêmes règles :

- **Les migrations d'abord, avec le binaire de l'application** :
  `TENON_MIGRATE=up` les exécute puis s'arrête, comme conteneur
  d'initialisation, service Compose que l'application attend, ou
  `ExecStartPre`. Le verrou de migration de la base permet à plusieurs
  instances de démarrer en même temps.
- **Les sondes sur le port de management** : `/livez` pour la vie,
  `/readyz` pour la disponibilité. Dans un conteneur, réglez
  `management.addr: ":9090"` (par défaut, il n'écoute que la boucle
  locale), et ne publiez pas ce port au public.
- **Un délai d'arrêt plus long que l'arrêt de l'application** :
  `drain-delay` plus `timeout` de `server.shutdown`, pour que les
  requêtes en cours se terminent.
- **Verrouillé** : système de fichiers racine en lecture seule, aucune
  capacité, pas d'élévation de privilèges, secrets montés comme fichiers
  dans `/run/secrets`.

Le fichier Compose, par exemple :

```yaml
services:
  app:
    image: registry.example.com/shop:v0.1.0
    restart: unless-stopped
    user: "65532:65532"
    read_only: true
    tmpfs: [/tmp]
    ports: ["8080:8080"]
    environment:
      TENON_PROFILE: prod
      TENON_DATASOURCE_URL: sqlite:/data/shop.db
    volumes: ["data:/data"]
    depends_on:
      migrate: { condition: service_completed_successfully }
  migrate:
    image: registry.example.com/shop:v0.1.0
    user: "65532:65532"
    read_only: true
    tmpfs: [/tmp]
    environment:
      TENON_PROFILE: prod
      TENON_MIGRATE: up
      TENON_DATASOURCE_URL: sqlite:/data/shop.db
    volumes: ["data:/data"]
volumes:
  data: {}
```

Sans conteneurs, les `packages` (`deb`, `rpm`, `apk`) installent le
binaire avec un service systemd durci, et `deploy: [systemd]` écrit la
même unité pour une installation à la main.
