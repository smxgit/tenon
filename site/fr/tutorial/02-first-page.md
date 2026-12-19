# 2. Une première page et une mise en page

Nous décrivons un livre en Go, posons trois livres sur l'étagère et les
affichons sur la page d'accueil, dans une mise en page commune à toutes
les pages.

## Décrire un livre

Créez un fichier `books.go` à côté de `main.go`. Comme tous les
fichiers Go du dossier, il commence par la ligne du paquet :

<<< @/code/tutorial/step02/books.go#head

Puis le livre :

<<< @/code/tutorial/step02/books.go#book

`Book` est une **struct** : un type fait de champs nommés, chacun avec
son propre type. `int64` est un nombre entier, `string` un texte, `int`
un nombre entier pour l'année.

::: tip Côté Go
En Go, le type vient après le nom : `Title string` se lit « Title, un
texte ». Un nom qui commence par une majuscule (`Book`, `Title`) peut
servir dans d'autres paquets ; un nom qui commence par une minuscule
(`sample`, `wire`) reste dans son paquet.
:::

En dessous, dans le même fichier, posez trois livres sur l'étagère :

<<< @/code/tutorial/step02/books.go#sample

`[]Book{…}` est une **slice** de livres : une liste qui peut grandir.
Jusqu'à l'étape 5, l'étagère vit dans cette variable : elle repart donc
de ces trois livres à chaque redémarrage du programme.

## Afficher les livres

Remplacez le contenu de `views.templ` par ceci. D'abord la ligne du
paquet et les imports :

<<< @/code/tutorial/step02/views.templ#head

Puis la mise en page, qui a maintenant un en-tête avec un lien vers la
page d'accueil :

<<< @/code/tutorial/step02/views.templ#layout

Puis la liste :

<<< @/code/tutorial/step02/views.templ#list

Un **composant** templ ressemble à une fonction Go : `bookList` reçoit
les livres et écrit du HTML. `for _, b := range books` répète le `<li>`
pour chaque livre, et `{ b.Title }` écrit le titre en l'échappant : un
titre qui contient `<script>` s'affiche comme du texte et ne s'exécute
pas.

::: tip Côté Go
`for i, v := range liste` parcourt une slice : `i` est la position et
`v` l'élément. `_` jette une valeur dont on n'a pas besoin, ici la
position. `strconv.Itoa` transforme un nombre en texte (*Itoa* : *integer
to ASCII*).
:::

## Brancher la page

Dans `main.go`, remplacez les trois routes de la démonstration dans
`wire` par la liste :

<<< @/code/tutorial/step02/main.go#routes

puis supprimez `pages.go` et `api.go`, qui servaient la démonstration.
`a.Page("/", bookList(sample))` répond à `/` avec la liste, dans la mise
en page donnée à `a.Layout`.

Les tests de `main_test.go` vérifiaient aussi la démonstration :
supprimez les fonctions `TestGreetFragment` et `TestHelloAPI`, et gardez
le reste. `TestHome` vérifie toujours que la page d'accueil répond avec
sa feuille de style.

## Essayer

Enregistrez : le navigateur affiche **Bookshelf** et les trois livres.
Lancez les tests :

```sh
go test ./...
```

## Code complet de cette étape

::: details books.go
<<< @/code/tutorial/step02/books.go
:::

::: details views.templ
<<< @/code/tutorial/step02/views.templ
:::

::: details main.go
<<< @/code/tutorial/step02/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step02/main_test.go
:::
