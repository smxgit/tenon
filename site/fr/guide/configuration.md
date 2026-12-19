# La configuration

Les réglages d'une application, comme son adresse, sa base de données ou
la clé d'un fournisseur, vivent hors du code, dans des fichiers YAML, des
variables d'environnement et des fichiers de secrets. Tenon les lit tous
au démarrage, les fusionne et remplit des structs Go que votre code lit
comme n'importe quelle autre valeur.

## Les fichiers

`config/application.yaml` contient ce que tous les environnements
partagent :

<<< @/code/examples/configuration/config/application.yaml#shop{yaml}

Un **profil** nomme un environnement. `TENON_PROFILE=dev` (ce que règle
`tenon dev`) lit `config/application-dev.yaml` par-dessus, et
`TENON_PROFILE=prod` lit `config/application-prod.yaml` :

<<< @/code/examples/configuration/config/application-dev.yaml#dev{yaml}

Plusieurs profils peuvent être actifs, `TENON_PROFILE=prod,eu` : leurs
fichiers sont lus dans cet ordre. Le dossier `config` est embarqué dans
le binaire (`//go:embed config` dans `main.go`) : une application
déployée emporte ses fichiers.

## Lire une section en Go

Décrivez la section par une struct :

<<< @/code/examples/configuration/main.go#struct

et liez-la dans la fonction de câblage :

<<< @/code/examples/configuration/main.go#bind

`config.Bind[ShopConfig](a.Config(), "shop")` remplit la struct avec les
clés sous `shop`. Les tags de la struct disent comment :

| Tag | Sens |
| --- | --- |
| `cfg:"public-url"` | le nom de la clé, quand il diffère de celui du champ |
| `default:"20"` | la valeur quand aucune source ne règle la clé |
| `validate:"required"` | l'application ne démarre pas sans elle |

Les clés ignorent la casse, les tirets et les soulignés : `page-size`,
`page_size` et `pageSize` sont la même clé. Les types sont les types
habituels : textes, nombres, `bool`, durées (`30s`, `5m`), listes et
structs imbriquées.

## Surcharger pour un environnement

Chaque source surcharge celles qui la précèdent :

1. les tags `default` ;
2. `application.yaml` ;
3. les fichiers de profil, dans l'ordre de `TENON_PROFILE` ;
4. les variables d'environnement : `TENON_SHOP_GREETING` règle
   `shop.greeting` ;
5. les fichiers de secrets (plus bas) ;
6. la ligne de commande : `--shop.greeting=Hi`.

Les fichiers contiennent donc les valeurs par défaut, et la production
change ce dont elle a besoin par l'environnement, sans nouvelle
compilation :

```sh
TENON_PROFILE=prod TENON_SHOP_API_KEY=… ./shop
```

Hors de `dev`, Tenon veut aussi savoir comment on joint l'application :
ici `application-prod.yaml` dit qu'un proxy placé devant elle gère HTTPS
(`server.tls.mode: "off"` et `server.trusted-proxies`) ; le fichier est
dans Code complet, et les choix possibles dans [la référence](../reference/configuration).

Une valeur peut aussi lire n'importe quelle variable d'environnement,
avec une valeur par défaut : `${PUBLIC_URL:http://localhost:8080}` dans
le fichier plus haut. Écrivez `$${` pour un `${` littéral.

## Les secrets

`config.Secret[string]` contient une valeur qui ne doit pas fuiter :
affichée avec `fmt`, écrite dans un journal ou encodée en JSON, elle
donne `******`. Le code qui a besoin de la valeur elle-même la demande :

<<< @/code/examples/configuration/main.go#value

Un secret n'a pas sa place dans un fichier du projet. En production,
donnez-le dans une variable d'environnement, ou dans un **fichier de
secret** : Tenon lit les dossiers `$CREDENTIALS_DIRECTORY` (systemd) et
`/run/secrets` (Docker, Kubernetes), où un fichier nommé `shop.api-key`
qui contient la clé règle `shop.api-key`. Avec `validate:"required"`, une
production sans la clé s'arrête aussitôt :

```text
configuration:
config: shop.api-key: is required
```

## Les erreurs arrêtent le démarrage

Après la fonction de câblage, Tenon vérifie que chaque clé réglée a bien
été lue. Une faute de frappe ne passe pas inaperçue :

```text
configuration:
application.yaml:7:12: unknown key shop.greting
```

Il en va de même pour une valeur du mauvais type, comme
`page-size: ten` : l'application ne démarre pas, et le message donne le
fichier, la ligne et la clé.

## Voir le résultat

`tenon config` affiche chaque clé, sa valeur et sa provenance ; les
secrets restent cachés :

```text
$ tenon config -profile dev
KEY              VALUE                  ORIGIN
shop.api-key     ******                 application-dev.yaml:7:12
shop.greeting    Hello from dev         application-dev.yaml:4:13
shop.name        Corner shop            application.yaml:7:9
shop.public-url  http://localhost:8080  application.yaml:8:15
```

Les clés de Tenon lui-même et de ses modules sont dans la
[référence de la configuration](../reference/configuration).

## Code complet

::: details main.go
<<< @/code/examples/configuration/main.go
:::

::: details config/application.yaml
<<< @/code/examples/configuration/config/application.yaml
:::

::: details config/application-dev.yaml
<<< @/code/examples/configuration/config/application-dev.yaml
:::

::: details config/application-prod.yaml
<<< @/code/examples/configuration/config/application-prod.yaml
:::
