# 8. L'envoi de fichiers : une couverture de livre

Un livre peut maintenant avoir une couverture : une image envoyée avec
le formulaire, gardée par le module de fichiers de Tenon, et affichée
dans la liste.

## Ajouter le module de fichiers

```sh
go tool tenon add files
```

Il ajoute à `main.go` l'import et la ligne `a.Install(files.Module())`, à
`config/application.yaml` les clés du module, en commentaire, et à
`.gitignore` le dossier `/data/files/`, où vont les fichiers sur votre
ordinateur.

Le module range les fichiers dans deux **zones** : `files.Public`, servie
par Tenon sous `/files/` à tout le monde, et `files.Private`, que seuls
vos handlers envoient, après avoir vérifié qui demande. Une couverture
est publique.

## Où va la couverture

Une troisième migration, `migrations/0003_cover.up.sql`, donne à chaque
livre la clé de sa couverture :

<<< @/code/tutorial/step08/migrations/0003_cover.up.sql

et `migrations/0003_cover.down.sql` :

<<< @/code/tutorial/step08/migrations/0003_cover.down.sql

Dans `books.go`, `Book` gagne `Cover` ; `json:"-"` le garde hors de l'API :

<<< @/code/tutorial/step08/books.go#book

## Recevoir le fichier

Dans `pages.go`, `BookInput` gagne un champ de fichier :

<<< @/code/tutorial/step08/pages.go#input

Le tag `validate` est obligatoire sur un fichier : 5 Mo au plus, et l'un
de trois types d'image. Tenon lit le type dans les premiers octets du
fichier, et non dans son nom : un fichier texte nommé `fake.png` est
refusé. Il vérifie le fichier avant que `Create` ne s'exécute : un
fichier refusé affiche donc la page d'erreur, qui liste maintenant les
champs en erreur.

`Create` enregistre le fichier, puis le livre avec la clé du fichier. Si
le livre ne peut pas être enregistré, le fichier est supprimé, pour
qu'aucun fichier ne reste sans son livre. `Delete` supprime la couverture
avec le livre :

<<< @/code/tutorial/step08/pages.go#form

<<< @/code/tutorial/step08/pages.go#delete

Le contrôleur reçoit le stock de fichiers du module, dans `main.go` :

<<< @/code/tutorial/step08/main.go#routes

`a.Need[*files.Store]()` demande à l'application le `*files.Store` que
fournit `files.Module()`.

## L'afficher

Dans `views.templ`, les imports gagnent le paquet `files` :

<<< @/code/tutorial/step08/views.templ#head

Le formulaire envoie des fichiers
(`enctype="multipart/form-data"`), et `accept` fait proposer des images
seulement par le navigateur :

<<< @/code/tutorial/step08/views.templ#form

La liste affiche la couverture, à l'adresse que donne `store.URL` :

<<< @/code/tutorial/step08/views.templ#list

La page d'erreur liste les champs en erreur :

<<< @/code/tutorial/step08/views.templ#errors

## Les tests

Pour que `go test` n'écrive pas dans `data/files`, donnez à `start` un
dossier à lui :

<<< @/code/tutorial/step08/main_test.go#start

## Essayer

Enregistrez, et ajoutez un livre avec une couverture : elle apparaît dans
la liste. Choisissez un fichier qui n'est pas une image (renommez un
fichier texte en `.png`) : la page d'erreur dit ce qui ne va pas.

## Code complet de cette étape

::: details books.go
<<< @/code/tutorial/step08/books.go
:::

::: details pages.go
<<< @/code/tutorial/step08/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step08/views.templ
:::

::: details main.go
<<< @/code/tutorial/step08/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step08/main_test.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step08/config/application.yaml
:::

::: details .gitignore
<<< @/code/tutorial/step08/.gitignore
:::
