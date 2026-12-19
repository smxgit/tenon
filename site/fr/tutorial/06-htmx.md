# 6. htmx : mettre à jour une partie de la page

Ajouter un livre charge une nouvelle page : celle du formulaire, puis
celle de la liste après la redirection. Avec
[htmx](https://htmx.org), déjà chargé par `web.Head()` dans la mise en
page, un formulaire peut envoyer sa requête en arrière-plan et ne
remplacer qu'une partie de la page par la réponse. Nous n'écrivons pas
de JavaScript : quelques attributs dans le HTML, et des handlers qui
répondent un morceau de page.

## Le formulaire sur la page de la liste

Le formulaire passe sur la page de la liste, au-dessus des livres. Dans
`views.templ`, remplacez `bookList` par `shelf`, qui contient le
formulaire et la liste, chaque livre avec un bouton **Delete** :

<<< @/code/tutorial/step06/views.templ#list

Sous `bookURL`, ajoutez `deleteURL`, l'adresse où le formulaire
**Delete** envoie sa requête :

<<< @/code/tutorial/step06/views.templ#page

et donnez au formulaire ses attributs htmx :

<<< @/code/tutorial/step06/views.templ#form

Les attributs disent quoi faire :

| Attribut | Sens |
| --- | --- |
| `hx-post="/books"` | envoyer le formulaire à `/books` en arrière-plan |
| `hx-target="#shelf"` | mettre la réponse à la place de l'élément `id="shelf"` |
| `hx-swap="outerHTML"` | remplacer l'élément lui-même, et non seulement son contenu |
| `hx-target="closest li"` | pour **Delete** : la ligne du livre |

`method` et `action` restent : sans JavaScript, les formulaires
fonctionnent toujours, en rechargeant toute la page. Le lien de l'en-tête mène maintenant au
formulaire : `href="/#add"`.

## Répondre une partie de la page

Dans `pages.go`, `List` et `Create` partagent une méthode qui affiche
l'étagère, et la page `/books/new` disparaît :

<<< @/code/tutorial/step06/pages.go#list

<<< @/code/tutorial/step06/pages.go#form

`web.IsHTMX(ctx)` dit si c'est htmx qui a envoyé la requête. Dans ce cas,
Tenon envoie la vue seule, sans la mise en page : htmx la place dans la
page. Un formulaire qui a des problèmes revient lui aussi sous forme
d'étagère, avec le statut 422 : htmx l'affiche aussi.

Puis la suppression :

<<< @/code/tutorial/step06/pages.go#delete

Avec htmx, `Delete` répond une vue vide : htmx remplace la ligne du
livre par rien, ce qui la supprime.

::: tip Côté Go
`web.ViewFunc(func(context.Context, io.Writer) error { return nil })` est
une fonction écrite sur place, sans nom : elle n'affiche rien.
`web.ViewFunc` en fait une vue.
:::

## Essayer

Enregistrez, et ajoutez un livre : il apparaît en haut de la liste, le
formulaire se vide, et la page ne se recharge pas. Envoyez le formulaire
avec un titre fait d'espaces : le message apparaît et ce que vous avez
saisi reste. Supprimez un livre : sa ligne disparaît.

## Code complet de cette étape

::: details pages.go
<<< @/code/tutorial/step06/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step06/views.templ
:::
