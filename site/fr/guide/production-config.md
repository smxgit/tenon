# La configuration et les secrets en production

Le même binaire tourne partout ; ce qui change, c'est sa configuration.
[La configuration](./configuration) explique les sources ; cette page
est la liste de vérification d'une production.

## Le profil

`TENON_PROFILE=prod` (l'image le pose) ajoute
`config/application-prod.yaml` par-dessus `application.yaml`. Gardez-y
ce qui est identique pour toute production : TLS, adresses, niveau de
journalisation.

<<< @/code/examples/production/config/application-prod.yaml#prod{yaml}

Ce qui change d'une production à l'autre (l'adresse d'une base, un
domaine) vient de l'environnement, et les secrets de fichiers de
secrets.

## Les variables d'environnement

Chaque clé a sa variable : `TENON_` et la clé en capitales, points et
tirets en `_`. `server.tls.cert-file` devient
`TENON_SERVER_TLS_CERT_FILE`. Une variable `TENON_` qui ne correspond à
aucune clé arrête le démarrage : une faute de frappe ne passe jamais
inaperçue.

```text
env TENON_SHOP_TYPO: no configuration key matches this variable
```

Le fichier `.env` n'est lu qu'avec le profil `dev` : jamais en
production.

## Les secrets

<<< @/code/examples/production/main.go#config

Un `config.Secret` s'affiche, se journalise et s'encode en `******`,
ici dans le journal JSON du démarrage :

```json
{"level":"INFO","msg":"shop configured","shop":{"Currency":"EUR","WebhookKey":"******"}}
```

Donnez-le dans un fichier au nom de sa clé, `shop.webhook-key`, dans
`/run/secrets` (secrets Docker et Kubernetes) ou
`$CREDENTIALS_DIRECTORY` (`LoadCredential=` de systemd) ; un retour
à la ligne final est retiré. Une variable d'environnement
marche aussi, mais reste visible de quiconque peut lire l'environnement
du processus.

## Vérifier avant de déployer

`tenon doctor` exécute le câblage de l'application avec le profil `prod`
et vérifie ce dont une production a besoin :

```sh
go tool tenon doctor
```

```text
ok    go 1.27.5 (go.mod: go 1.27)
ok    profiles prod
ok    server.tls.mode off, 3 trusted proxies
ok    CSRF protection on
info  provided at deploy time: datasource.url
```

Une clé obligatoire sans valeur est listée comme fournie au déploiement
au lieu d'échouer. `tenon audit` le lance aussi.
`tenon config -profile prod` montre chaque valeur et son origine, les
secrets masqués ; elle exécute les sources avec `go run` : lancez-la là
où sont les sources, avec les variables et les fichiers de secrets de
la production.

## Code complet

::: details main.go
<<< @/code/examples/production/main.go
:::
