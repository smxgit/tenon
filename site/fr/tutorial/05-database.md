# 5. Une base de données

Jusqu'ici, l'étagère repartait de trois livres à chaque redémarrage. Nous
gardons les livres dans [SQLite](https://sqlite.org), une base de données
tenue dans un seul fichier, sans serveur à installer. Tenon écrit les
requêtes SQL à notre place.

## Ajouter SQLite

Dans le dossier du projet, pendant que `tenon dev` tourne dans un autre
terminal :

```sh
go tool tenon add sqlite
```

`tenon add` montre ce qu'il va modifier et demande avant d'écrire :

- dans `main.go`, l'import du starter SQLite, une variable qui embarque
  le dossier `migrations` dans le programme, et dans `wire` la ligne
  `db := a.Database(sqlite.Driver())` suivie des migrations ;
- dans `config/application.yaml`, les clés de la base, en commentaire,
  pour mémoire ;
- un dossier `migrations` avec un `README.md` qui l'explique ;
- dans `go.mod`, la nouvelle dépendance.

La base a besoin d'une adresse. Sur votre ordinateur, mettez-la dans
`config/application-dev.yaml`, à la fin :

<<< @/code/tutorial/step05/config/application-dev.yaml#datasource{yaml}

`sqlite:bookshelf.db` est un fichier `bookshelf.db` dans le dossier où
le programme tourne. `migrate-on-start` crée ou met à jour les tables au
démarrage, ce qui convient sur votre ordinateur ; en production, les
migrations sont une étape du déploiement ([étape 10](./10-ship)). Ajoutez
`*.db`, `*.db-shm` et `*.db-wal` au `.gitignore`, pour ne pas enregistrer
dans Git la base, ni les deux fichiers que SQLite écrit à côté pendant
qu'il travaille.

## La table

Une **migration** est un fichier SQL qui modifie la base. Créez
`migrations/0001_books.up.sql` :

<<< @/code/tutorial/step05/migrations/0001_books.up.sql

et `migrations/0001_books.down.sql`, qui l'annule :

<<< @/code/tutorial/step05/migrations/0001_books.down.sql

Tenon applique les migrations dans l'ordre de leur numéro, une fois
chacune, et retient celles qu'il a appliquées.

## Le dépôt

Remplacez le contenu de `books.go`. `Book` gagne sa date d'ajout, et
l'étagère en mémoire cède la place à un **dépôt** (*repository*), la
table vue depuis Go :

<<< @/code/tutorial/step05/books.go

Vous n'écrivez que l'interface : `tenon generate` écrit `NewBookRepo` et
ses méthodes dans `zz_tenon_gen.go`. `data.CRUD[Book, int64]` apporte les
méthodes habituelles (`FindByID`, `Insert`, `DeleteByID`…), et la
requête de `FindAllByOrderByCreatedAtDescIDDesc` vient de son nom : tous
les livres, du plus récent au plus ancien.

::: tip Côté Go
Une **interface** liste des méthodes sans dire comment elles
fonctionnent : tout type qui les possède peut servir là où l'interface
est attendue. Le code généré dans `zz_tenon_gen.go` est un de ces types,
et un test pourrait en utiliser un autre, tenu en mémoire.

`data.CRUD[Book, int64]` est un type **générique** : la même interface
pour n'importe quelle entité, à qui l'on donne ici le type de l'entité
(`Book`) et celui de sa clé (`int64`).

Plus dans [Les interfaces](../go/interfaces).
:::

## S'en servir

`main.go` ouvre maintenant la base et donne le dépôt aux contrôleurs, à
la place de l'étagère :

<<< @/code/tutorial/step05/main.go#routes

Le fichier entier, tel que `tenon add` l'a laissé et avec ce changement :

::: details main.go
<<< @/code/tutorial/step05/main.go
:::

Les contrôleurs gardent leurs méthodes, avec le dépôt à la place de
l'étagère. Chaque méthode reçoit maintenant un `ctx` et le passe à la
base :

<<< @/code/tutorial/step05/pages.go#controller

<<< @/code/tutorial/step05/pages.go#form

<<< @/code/tutorial/step05/api.go#api

::: tip Côté Go
Un `context.Context` (`ctx`) accompagne une requête du début à la fin.
Quand le visiteur ferme la page, ou que la requête dure trop longtemps,
le contexte est annulé, et la base cesse de travailler pour rien.
`errors.Is(err, data.ErrNotFound)` demande si l'erreur est « introuvable »,
quelle que soit l'erreur qui l'enveloppe.

Plus dans [context.Context](../go/context).
:::

Une étagère vide le dit maintenant, dans `views.templ` :

<<< @/code/tutorial/step05/views.templ#list

## Les tests

`go test ./...` démarre l'application avec le profil `dev`, qui désigne
maintenant `bookshelf.db`. Pour que les tests aient leur propre base,
donnez à `start`, dans `main_test.go`, une base dans un dossier
temporaire :

<<< @/code/tutorial/step05/main_test.go#start

## Essayer

Enregistrez. `tenon dev` redémarre, crée `bookshelf.db` et la table :
l'étagère est vide. Ajoutez deux livres, arrêtez `tenon dev` avec Ctrl+C,
relancez-le : les livres sont toujours là, le plus récent en premier.

## Code complet de cette étape

::: details books.go
<<< @/code/tutorial/step05/books.go
:::

::: details pages.go
<<< @/code/tutorial/step05/pages.go
:::

::: details api.go
<<< @/code/tutorial/step05/api.go
:::

::: details views.templ
<<< @/code/tutorial/step05/views.templ
:::

::: details main_test.go
<<< @/code/tutorial/step05/main_test.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step05/config/application.yaml
:::

::: details config/application-dev.yaml
<<< @/code/tutorial/step05/config/application-dev.yaml
:::

::: details migrations/README.md
<<< @/code/tutorial/step05/migrations/README.md
:::

::: details .gitignore
<<< @/code/tutorial/step05/.gitignore
:::
