# Les routes et les handlers

Une **route** associe une méthode et un chemin, comme `GET /notes/{id}`,
à la fonction qui y répond, le **handler**. Dans Tenon, un handler est
une simple fonction Go : elle reçoit une struct avec ce que porte la
requête, et renvoie un résultat et une erreur. Tenon lit la requête dans
la struct, et écrit le résultat en HTML ou en JSON.

## Déclarer les routes

<<< @/code/examples/routing/main.go#wire

Chaque route est déclarée avec son chemin complet, dans la fonction de
câblage de `main` : la liste des adresses de l'application est à un seul
endroit. `tenon routes` l'affiche : la méthode, le chemin, la règle
d'accès, l'entrée et la sortie de chaque route.

`{id}` dans un chemin est un **joker** : il correspond à un segment,
comme `/notes/42`. Les motifs sont ceux de `net/http` en Go :
`{path...}` correspond au reste du chemin, et `/notes/{$}` à `/notes/`
seul.

## Le handler

<<< @/code/examples/routing/main.go#handlers

Un handler est une fonction `func(ctx context.Context, in In) (Out, error)` :

- `ctx` porte le contexte de la requête : son échéance, l'utilisateur
  connecté, l'identifiant de la requête pour les journaux ;
- `in` est l'entrée, lue dans la requête ;
- `Out` est le résultat : une `web.View` répond en HTML, tout autre type
  est envoyé en JSON ;
- l'`error` décide de la réponse d'erreur : `web.NotFound("no such note")`
  répond 404 avec ce message (voir [Les erreurs](./errors)).

Un handler s'écrit et se teste comme n'importe quelle fonction : pas de
`http.ResponseWriter` à remplir, pas de requête à analyser.

## Les entrées

L'entrée est une struct dont les tags (voir
[Les tags de struct](../go/struct-tags)) disent d'où vient chaque champ :

<<< @/code/examples/routing/main.go#inputs

| Tag | Lit |
| --- | --- |
| `path:"id"` | le joker `{id}` du chemin |
| `query:"q"` | la chaîne de requête : `?q=tea` |
| `form:"text"` | un champ d'un formulaire envoyé |
| `header:"X-Name"` | un en-tête de la requête |
| `cookie:"name"` | un cookie |
| `file:"cover"` | un fichier envoyé (`web.Upload`) |
| pas de tag | le corps JSON, avec le nom `json` du champ |

`default:"1"` donne la valeur quand la requête n'en a pas, et `validate`
la vérifie :

| Règle | Vérifie |
| --- | --- |
| `required` | la valeur est présente et non vide |
| `min=1`, `max=200` | les bornes d'un nombre, ou la longueur d'un texte ou d'une liste |
| `len=5` | la longueur exacte d'un texte, en caractères |
| `email` | une adresse email |
| `oneof=draft published` | l'une de ces valeurs |
| `trim` | retire d'abord les espaces autour d'un texte |

`tenon generate`, que `tenon dev` lance pour vous à chaque
enregistrement, lit ces tags et écrit le code qui lit et vérifie l'entrée
dans `zz_tenon_gen.go`, un fichier à committer et à ne pas modifier.
Aucune réflexion ne tourne à chaque requête : le code généré est du Go
ordinaire, que vous pouvez lire.

Quand la requête ne convient pas, le handler n'est pas appelé :

| Requête | Réponse |
| --- | --- |
| `/notes/abc` (`{id}` est un nombre) | 404 : cette adresse n'existe pas |
| `/notes?page=two` | 422, champ `page` : « must be an integer » |
| `/notes?page=0` | 422, champ `page` : « at least 1 » |
| `DELETE /notes/1` | 405, avec l'en-tête `Allow` qui liste `GET` |

Une route sans entrée prend `web.NoInput`.

## Les contrôleurs

Quand plusieurs routes partagent leurs données, un **contrôleur** les
regroupe : un type dont les méthodes sont des handlers, chacune avec sa
route dans un commentaire :

<<< @/code/examples/routing/main.go#controller

`//tenon:controller /admin` donne le préfixe de ses routes, et
`//tenon:get /stats` fait répondre `Stats` à `GET /admin/stats`.
`tenon generate` écrit la méthode `Routes` du contrôleur, qu'appelle
`a.Mount`. Les options données à `Mount`, ici une règle d'accès,
s'appliquent à toutes ses routes ; `//tenon:get /path public` rend une
route publique.

## Les groupes

`a.Group("/api/v1")` renvoie un groupe : ses routes partagent le
préfixe, et les options données au groupe, comme une règle d'accès ou un
middleware. La plupart des applications ont besoin de peu de groupes :
une route avec son chemin complet se retrouve plus facilement.

## Les règles d'accès

Chaque route dit qui peut l'appeler. Tenon refuse de démarrer quand une
route ne le dit pas :

```text
wiring: web: route GET /notes declares no access rule: add web.Public() or web.Require(rule)
```

`a.Access`, appelé avant les routes, règle l'accès des routes qui ne
disent rien, et une route, un groupe ou un contrôleur peut dire autre
chose. `web.Public()` laisse
passer tout le monde ; `web.Require(rule)` lance la règle avant le
handler :

<<< @/code/examples/routing/main.go#rule

Ici, une requête sans la clé reçoit 403 « admins only ». Les comptes
apportent leurs propres règles : `security.LoggedIn()` et
`security.Role("admin")` (voir [les comptes du tutoriel](../tutorial/07-accounts)).

## Code complet

::: details main.go
<<< @/code/examples/routing/main.go
:::
