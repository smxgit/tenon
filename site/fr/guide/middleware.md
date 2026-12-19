# Les middlewares

Un **middleware** fait quelque chose autour des handlers : il ajoute un
en-tête, mesure le temps, vérifie une condition, avant ou après le
handler. Dans Tenon, un middleware est celui de Go, une fonction qui
prend le handler suivant et renvoie un handler : les middlewares écrits
pour `net/http` fonctionnent tels quels.

## En écrire un

<<< @/code/examples/middleware/main.go#write

Le middleware fait son travail, puis appelle `next.ServeHTTP(w, r)` pour
passer la requête à la suite ; le code après cet appel s'exécute une fois
que le handler a répondu. Un middleware qui répond lui-même, comme un
refus, n'appelle pas `next`.

## Où il s'applique

<<< @/code/examples/middleware/main.go#wire

| Déclaré avec | Enveloppe |
| --- | --- |
| `a.Use(mw)` | toutes les requêtes, les 404 compris |
| `a.Group(prefix, web.Middleware(mw))` | les routes du groupe |
| une option d'une route, `a.GET(path, h, mw)` | cette route |

Une simple `func(http.Handler) http.Handler` devient une option de route
ou de groupe avec `web.Middleware(mw)` ; une fonction qui renvoie déjà
un `web.Middleware`, comme `trace` ci-dessous, en est une.

## L'ordre

<<< @/code/examples/middleware/main.go#trace

Une requête vers `/admin/stats` reçoit `X-Trace: app, admin, route` : les
middlewares de `a.Use` passent d'abord, puis ceux du groupe, puis ceux de
la route, chacun dans l'ordre donné, et le handler en dernier. Au
retour, après `next.ServeHTTP`, l'ordre s'inverse.

Les middlewares d'un groupe ou d'une route passent avant sa règle
d'accès : un middleware qui compte les requêtes compte aussi celles que
la règle refuse.

## Le cache HTTP

Deux middlewares de Tenon règlent le cache d'une route ou d'un groupe :

- `web.CacheControl("max-age=60")` laisse les navigateurs et les proxys
  garder les réponses une minute ; les erreurs gardent `no-store` ;
- `web.ETag()` ajoute un `ETag`, une empreinte du corps : le navigateur
  le renvoie dans `If-None-Match`, et reçoit `304 Not Modified`, sans
  corps, tant que la réponse n'a pas changé. Un fragment htmx interrogé
  toutes les quelques secondes ne coûte alors qu'une réponse vide.

`web.ETag()` laisse de côté les réponses qui posent un cookie, qui sont
envoyées en flux, ou qui dépassent 1 Mio ; sans `CacheControl`, il règle
`no-cache` pour que le navigateur redemande à chaque fois.

## Déjà en place

Tenon installe ses propres middlewares avant les vôtres, réglés par
`config/application.yaml` : l'identifiant de requête, les en-têtes de
sécurité (CSP, HSTS…), la protection contre les requêtes intersites, les
sessions et la compression. Leurs clés sont dans la
[référence de la configuration](../reference/configuration).

## Code complet

::: details main.go
<<< @/code/examples/middleware/main.go
:::
