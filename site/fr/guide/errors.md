# Les erreurs

Un handler renvoie une `error` avec son résultat. Tenon la transforme en
réponse : un message pour le client quand l'erreur lui est destinée, une
réponse générique quand elle ne l'est pas, pour qu'aucun détail interne
n'arrive jamais jusqu'à un navigateur. Les erreurs de Go vous sont nouvelles ?
Commencez par [Les erreurs en Go](../go/errors).

## Les erreurs pour le client

<<< @/code/examples/errors/main.go#client

Une `*web.Error` porte un statut, un code stable et un message, envoyés
tels quels au client :

| Fonction | Statut | Code |
| --- | --- | --- |
| `web.BadRequest(msg)` | 400 | `bad_request` |
| `web.Unauthorized(msg)` | 401 | `unauthorized` |
| `web.Forbidden(msg)` | 403 | `forbidden` |
| `web.NotFound(msg)` | 404 | `not_found` |
| `web.Conflict(msg)` | 409 | `conflict` |
| `web.Invalid(fields)` | 422 | `invalid` |
| `web.TooManyRequests(msg, wait)` | 429, avec `Retry-After` | `too_many_requests` |
| `web.NewError(status, code, msg)` | au choix | le vôtre |

`web.Invalid` prend un problème par champ, comme le donnent les règles
`validate` : le formulaire ou le client affiche chacun à côté de son
champ. C'est le moyen de signaler ce que les tags ne peuvent pas
vérifier, comme le stock ci-dessus.

<<< @/code/examples/errors/main.go#rate

## Les erreurs du serveur

Toute autre erreur, comme une base de données qui ne répond pas, est une
**erreur du serveur** :

<<< @/code/examples/errors/main.go#server

Le client reçoit un 500 qui ne dit rien de la cause :

```json
{"type":"about:blank","title":"Internal Server Error","status":500,
 "detail":"internal error","code":"internal",
 "request_id":"01a28c59-a9c4-7d9d-a6ed-21019fefb884"}
```

et les journaux reçoivent la cause, avec le même identifiant de requête :

```json
{"level":"ERROR","msg":"request failed","method":"GET","path":"/api/report",
 "error":"monthly report: db: connection reset by peer",
 "request_id":"01a28c59-a9c4-7d9d-a6ed-21019fefb884"}
```

Un message de la base de données ou un chemin de fichier dit à un
attaquant comment l'application est construite ; l'identifiant de la
requête suffit pour retrouver la cause dans les journaux. Quand un échec
a un message utile à donner, comme « an export is already running »,
`web.NewError` le donne, `WithHeader` ajoute un en-tête, et `WithCause`
garde la vraie erreur pour les journaux seulement.

## Dans une API et dans une page

La même erreur répond dans le format de la requête :

- une route JSON répond `application/problem+json` (RFC 9457), avec
  `errors` par champ pour `web.Invalid` (voir
  [les API JSON](./json-api#les-erreurs-problem-json)) ;
- une page répond une page d'erreur HTML, dans la mise en page ; sous
  htmx, la page d'erreur seule.

La page d'erreur de Tenon est un document minimal :

```html
<!doctype html>
<html><head><meta charset="utf-8"><title>404 Not Found</title></head><body><h1>404 Not Found</h1><p>no such order</p></body></html>
```

Dans une mise en page, et sous htmx, seul son contenu est écrit :
`<h1>404 Not Found</h1><p>no such order</p>`.

`web.ErrorView` donne la vôtre, à un groupe, à un contrôleur
(`a.Mount(c, web.ErrorView(…))`) ou à une route. Elle peut aussi
renvoyer `web.Redirect`, pour envoyer un 401 vers la page de connexion
par exemple ; comme celle d'un handler, la redirection doit rester sur
le site :

<<< @/code/examples/errors/views.templ#view

<<< @/code/examples/errors/main.go#wire

## Vérifier une erreur en Go

Une `*web.Error` est une erreur Go ordinaire : `errors.As(err, &e)` la
retrouve, même enveloppée, et `errors.Is(err, errDatabase)` voit à
travers `WithCause`. Un test vérifie l'erreur d'un handler sans serveur :

```go
_, err := getOrder(ctx, OrderID{ID: 9})
var e *web.Error
if !errors.As(err, &e) || e.Status != 404 { … }
```

## Code complet

::: details main.go
<<< @/code/examples/errors/main.go
:::

::: details views.templ
<<< @/code/examples/errors/views.templ
:::
