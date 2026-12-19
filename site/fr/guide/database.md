# La base de données

Tenon fonctionne avec PostgreSQL, MySQL et SQLite à travers le
`database/sql` de Go. Vous écrivez le SQL de vos tables dans des
migrations et décrivez chaque table par une struct Go ; `tenon generate`
écrit les dépôts, avec les requêtes que décrivent les noms de leurs
méthodes. Pas d'ORM : ce qui s'exécute est du SQL que vous pouvez lire,
dans le fichier généré.

## Se connecter

Un pilote est un module à part : l'application ne télécharge que celui
qu'elle utilise.

```sh
tenon add sqlite   # ou pg, ou mysql
```

<<< @/code/examples/database/main.go#wire

<<< @/code/examples/database/config/application.yaml#datasource{yaml}

<<< @/code/examples/database/config/application-dev.yaml#dev{yaml}

| Base | `datasource.url` |
| --- | --- |
| SQLite | `sqlite:shop.db`, `sqlite:/var/lib/shop/shop.db` |
| PostgreSQL | `postgres://user@host:5432/shop` |
| MySQL | `mysql://user@host:3306/shop` |

Gardez le mot de passe hors du fichier : `TENON_DATASOURCE_URL` ou un
fichier de secret (voir [La configuration](./configuration#les-secrets)).
La base est un composant : elle est vérifiée au démarrage, par
`/readyz`, et fermée à l'arrêt.

## Les migrations

Une migration est une paire de fichiers SQL dans `migrations/`,
numérotés :

```text
migrations/
  0001_products.up.sql      appliquées dans l'ordre des numéros
  0001_products.down.sql    l'annule
  0002_orders.up.sql
  0002_orders.down.sql
```

::: details 0001_products.up.sql
<<< @/code/examples/database/migrations/0001_products.up.sql
:::

La table `tenon_migrations` enregistre ce qui a été appliqué ; chaque
migration s'exécute dans une transaction (sur MySQL, les instructions
DDL sont validées aussitôt : une migration qui échoue en cours de route
laisse ses premiers changements), et un verrou empêche deux instances de
migrer en même temps. Un fichier pour une seule base porte
son nom : `0003_search.pg.up.sql`.

| Pour | Lancez |
| --- | --- |
| appliquer les nouvelles migrations à chaque démarrage | `data.migrate-on-start: true` (le profil `dev` de `tenon new`) |
| les appliquer à la main | `tenon migrate up` |
| annuler la dernière, ou les N dernières | `tenon migrate down`, `tenon migrate down -n 3` |
| les lister | `tenon migrate status` |
| migrer en production, avec le binaire | `TENON_MIGRATE=up ./shop` (aussi `down`, `down:N`, `status`) |

Avec `TENON_MIGRATE`, le binaire migre puis s'arrête au lieu de servir :
un déploiement le lance une fois avant de démarrer la nouvelle version.

## Les entités

Une struct décrit une ligne :

<<< @/code/examples/database/repo.go#entity

Chaque champ est une colonne, nommée en snake_case (`PriceCents` est
`price_cents` ; `db:"name"` la nomme autrement). Les options après la
virgule :

| Tag | Sens |
| --- | --- |
| `db:",pk"` | la clé primaire : un entier donné par la base, ou un `uuid.UUID` que Tenon fixe (version 7) |
| `db:",created"` | fixé par `Insert` |
| `db:",updated"` | fixé par `Insert` et `Update` |
| `db:",version"` | augmenté par `Update`, qui échoue si la ligne a changé depuis sa lecture |
| `db:"-"` | pas une colonne |

## Les dépôts

<<< @/code/examples/database/repo.go#repo

`data.CRUD` apporte huit méthodes. Les autres disent leur requête dans
leur nom :

| Partie | Exemples |
| --- | --- |
| l'action | `Find`, `Count`, `Exists`, `Delete` |
| une limite (Find) | `FindFirstBy…`, `FindTop10By…` |
| les conditions, après `By` | `ByEmail`, `ByOwnerAndDone`, `ByStatusOrPriority` |
| un opérateur après un champ | `LessThan`, `GreaterThanEqual`, `Between`, `In`, `NotIn`, `IsNull`, `IsTrue`, `Containing`, `StartingWith`, `Not`, `Before`, `After` |
| sans tenir compte de la casse | `ByEmailIgnoreCase` |
| l'ordre | `OrderByNameAsc`, `OrderByCreatedAtDescIDDesc` |

Les paramètres suivent les conditions, dans l'ordre. Un `Find` renvoie
une entité (`ErrNotFound` s'il n'y en a pas), une slice, ou, avec un
`data.Page` en dernier, une `data.Slice`. `tenon generate` refuse un nom
qu'il ne sait pas lire, un champ qui n'existe pas, ou des paramètres du
mauvais type, avec le fichier et la ligne.

Quand un nom serait trop long, `//tenon:query` donne le SQL ; ses `?`
sont les paramètres de la méthode. `data.Like` fabrique un motif `LIKE`
qui reconnaît `%` et `_` littéralement, avec `ESCAPE '!'` dans la
requête.

Câblez un dépôt avec la fonction `New…` qu'écrit le générateur :
`NewProductRepo(db)`.

## Lire et écrire

<<< @/code/examples/database/main.go#crud

`Update` avec une `Version` périmée renvoie `data.ErrConflict` : deux
personnes qui modifient le même produit ne peuvent pas écraser la
modification de l'autre sans le savoir. `db.Dialect().Unique(err)`
reconnaît la violation d'une contrainte d'unicité, pour répondre « cet
email est déjà inscrit ».

## Des pages de résultats

<<< @/code/examples/database/main.go#page

```json
{"items":[…],"page":{"number":0,"size":2},"has_next":true}
```

`has_next` dit si une autre page suit, sans compter toute la table.

## Du SQL à la main

`db.QueryRow`, `db.Query` et `db.Exec` exécutent n'importe quel SQL.
Écrivez `?` pour les paramètres : Tenon les réécrit pour PostgreSQL
(`$1`) :

<<< @/code/examples/database/main.go#sql

`data.One` et `data.All` exécutent une requête et lisent ses lignes avec
une fonction que vous donnez : `data.All(ctx, db, scan, "SELECT …",
args…)`.

## Les transactions

<<< @/code/examples/database/main.go#tx

`db.Tx` exécute la fonction dans une transaction : chaque requête faite
avec le `ctx` qu'elle reçoit, dépôts compris, en fait partie. Elle
valide quand la fonction renvoie `nil`, et annule quand elle renvoie une
erreur ou panique. Un `Tx` dans un `Tx` rejoint celui du dessus.

Sur un conflit que la base signale comme pouvant être rejoué (un
interblocage, un échec de sérialisation), `Tx` relance la fonction
depuis le début : elle ne doit pas avoir d'effet hors de la base.
`db.AfterCommit` est l'endroit pour ceux-là, comme envoyer un reçu : il
s'exécute une fois la transaction validée, et jamais si elle est
annulée.

## Code complet

::: details main.go
<<< @/code/examples/database/main.go
:::

::: details repo.go
<<< @/code/examples/database/repo.go
:::
