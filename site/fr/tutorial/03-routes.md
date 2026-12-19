# 3. Les routes et les handlers typés

Chaque livre reçoit sa propre page sur `/books/1`, `/books/2`…, et
l'étagère une API JSON sur `/api/books`. Au passage, nous découvrons la
façon dont Tenon écrit les routes : une méthode par route, avec son
adresse dans un commentaire.

## Une étagère qui sait trouver un livre

Dans `books.go`, donnez à `Book` des noms pour l'API JSON, et ajoutez un
type `shelf` qui contient les livres :

<<< @/code/tutorial/step03/books.go#book

<<< @/code/tutorial/step03/books.go#shelf

`List` et `Get` sont des **méthodes** de `shelf` : des fonctions qu'on
appelle sur une étagère, comme `s.List()`. `Get` renvoie deux valeurs :
le livre, et `true` quand il a été trouvé.

::: tip Côté Go
`func (s *shelf) Get(id int64) (Book, bool)` se lit : sur une `shelf`
nommée `s`, la méthode `Get` prend un `id` et renvoie un `Book` et un
`bool`. Le `*` signifie que `s` désigne l'étagère elle-même, et non une
copie : toutes les requêtes voient les mêmes livres.

Plusieurs requêtes peuvent s'exécuter en même temps. Le **mutex** `mu`
laisse une seule d'entre elles utiliser les livres à la fois : `Lock`
attend son tour, et `defer s.mu.Unlock()` le libère quand la méthode se
termine, quoi qu'il arrive.
:::

## Un contrôleur pour les pages

Recréez `pages.go` (l'étape 2 l'a supprimé), pour un **contrôleur** :
un type dont les méthodes répondent aux requêtes. Il commence par la
ligne du paquet et les imports :

<<< @/code/tutorial/step03/pages.go#head

Puis le contrôleur :

<<< @/code/tutorial/step03/pages.go#controller

Le commentaire `//tenon:get /books/{id}` au-dessus de `Show` dit que `GET
/books/{id}` l'appelle. `BookID` dit ce dont `Show` a besoin dans la
requête : le `{id}` du chemin, sous forme de nombre. Tenon le lit avant
d'appeler `Show`, qui ne s'occupe donc que des livres. `/books/abc`
n'est pas l'adresse d'un livre : Tenon répond 404 sans appeler `Show`.

Quand ce livre n'existe pas, `Show` renvoie l'erreur `web.NotFound(…)` :
Tenon répond 404 avec une page d'erreur dans la mise en page.

`tenon dev` lance `tenon generate` quand vous enregistrez : il écrit,
dans `zz_tenon_gen.go`, le code qui lit `BookID` et enregistre les routes
des commentaires. Ce code est du Go ordinaire, que vous pouvez lire.

::: tip Côté Go
Une fonction Go peut renvoyer plusieurs valeurs, et renvoie une `error`
en dernier quand quelque chose peut mal se passer. `nil` signifie « pas
d'erreur ». L'appelant la vérifie : `if err != nil { … }`.

Le texte entre accents graves après un champ, `` `path:"id"` ``, est un
**tag de struct** : une note sur le champ que des outils lisent. Ici, il
dit à Tenon d'où vient la valeur.

Plus dans [Les erreurs](../go/errors).
:::

## Une API JSON

Recréez `api.go`, avec un second contrôleur, sous
`/api/books` :

<<< @/code/tutorial/step03/api.go

`List` renvoie un `[]Book`, et non une page : Tenon l'écrit en JSON, avec
les noms des tags `json`.

## Les brancher

Dans `main.go`, montez les deux contrôleurs sur la même étagère :

<<< @/code/tutorial/step03/main.go#routes

## Relier les livres

Dans `views.templ`, faites de chaque titre un lien, et ajoutez la page
d'un livre :

<<< @/code/tutorial/step03/views.templ#list

<<< @/code/tutorial/step03/views.templ#page

## Essayer

Enregistrez. Cliquez sur un titre : sa page s'ouvre. Essayez
[http://localhost:8080/books/99](http://localhost:8080/books/99) : une
page « introuvable ». Ouvrez
[http://localhost:8080/api/books](http://localhost:8080/api/books) : les
livres en JSON.

## Code complet de cette étape

::: details books.go
<<< @/code/tutorial/step03/books.go
:::

::: details pages.go
<<< @/code/tutorial/step03/pages.go
:::

::: details api.go
<<< @/code/tutorial/step03/api.go
:::

::: details main.go
<<< @/code/tutorial/step03/main.go
:::

::: details views.templ
<<< @/code/tutorial/step03/views.templ
:::
