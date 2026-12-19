# La commande tenon

`tenon` est la ligne de commande du framework. Un projet créé avec
`tenon new app` l'enregistre comme outil Go, à la version du projet :
dans un projet, on la lance avec `go tool tenon`. Chaque commande a son
aide (`go tool tenon <commande> -h`), recopiée dans la
[référence](../reference/cli).

## Par étape

| Étape | Commande | Fait |
| --- | --- | --- |
| Créer | `tenon new app <dir>` | une nouvelle application (`--with templ`, `--db sqlite\|pg\|mysql`) |
| | `tenon add <module>` | un module : sa ligne de câblage et ses clés, voir [Les modules](./modules) |
| | `tenon gen resource <Name> <field:type>...` | une table avec son dépôt, son API, ses pages et ses tests |
| Développer | `tenon dev` | recompilation, rechargement, la Dev UI et les tests concernés, voir [La Dev UI](./dev-ui) |
| | `tenon generate` | le code `Bind`, `Validate` et JSON de vos types ; `tenon dev` le lance à l'enregistrement |
| | `tenon migrate up\|down\|status` | les migrations de la base |
| Inspecter | `tenon routes` | chaque route avec sa règle d'accès, son entrée et sa sortie |
| | `tenon config` | la configuration résolue et l'origine de chaque valeur |
| | `tenon openapi` | le document OpenAPI des routes JSON |
| Vérifier | `tenon audit` | règles, vulnérabilités, secrets, licences, voir [L'audit](./audit) |
| | `tenon doctor` | la configuration de production, avant un déploiement |
| Livrer | `tenon build`, `tenon release`, `tenon ci` | binaires, images et paquets |
| | `tenon keys`, `tenon verify` | signer les versions et les vérifier |
| | `tenon cert` | l'autorité de certification locale de `server.tls.mode: local` |

## Inspecter une application

`routes`, `config` et `openapi` lancent votre paquet main en **mode
inspection** : la fonction de câblage s'exécute, rien ne démarre et rien
n'écoute. Elles lisent la configuration comme l'application, depuis le
dossier courant et l'environnement. Sans `-profile` ni `TENON_PROFILE`,
elles prennent `dev` :

```sh
go tool tenon routes
```

```text
METHOD  PATTERN            ACCESS  INPUT           OUTPUT         NOTE
GET     /{$}               public  -               web.View       html
GET     /greet             public  main.NameInput  web.View       html
GET     /api/hello         public  main.NameInput  main.Greeting
GET     /static/{path...}  public  -               -
```

`-profile prod` examine la production ; une application toute neuve
créée avec `--db` s'arrête alors sur `datasource.url: is required`, car
l'adresse de la base n'est que dans `application-dev.yaml` : donnez-la
avec `TENON_DATASOURCE_URL`.

`tenon config` montre chaque clé qui a une valeur, avec le fichier et la
ligne, ou la variable, qui l'a fixée. Les secrets sont masqués :

```sh
go tool tenon config
```

```text
KEY                    VALUE   ORIGIN
data.migrate-on-start  true    application-dev.yaml:11:21
datasource.url         ******  application-dev.yaml:9:8
log.format             text    application-dev.yaml:4:11
log.level              debug   application-dev.yaml:5:10
```

`-json` donne la même chose en JSON, pour un script.
