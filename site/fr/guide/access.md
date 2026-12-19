# Les règles d'accès et les limites

Chaque route dit qui peut l'appeler : tout le monde, un utilisateur
connecté, un rôle, ou une règle à vous. Une route qui ne dit rien reçoit
la règle par défaut de l'application, et une application qui n'en a pas
ne démarre pas. Les limites ralentissent qui répète une action qui
échoue.

## Les règles, de l'application à la route

<<< @/code/examples/access/main.go#wire

| Écrit | S'applique à |
| --- | --- |
| `a.Access(rule)`, avant les routes | toutes les routes qui ne disent rien |
| `a.Group(prefix, rule)` | les routes du groupe |
| `a.Mount(controller, rule)` | les routes du contrôleur |
| une option de la route | cette route |

La plus proche l'emporte : `/` est publique bien que la règle par défaut
soit `LoggedIn()`.

| Règle | Laisse passer | Sinon |
| --- | --- | --- |
| `web.Public()` | tout le monde | |
| `security.LoggedIn()` | un utilisateur connecté | 401 |
| `security.Role("admin", "staff")` | un utilisateur qui a l'un des rôles | 401 sans connexion, 403 |
| `web.Require(rule)` | ce que `rule` autorise | ce que `rule` répond |

Les rôles sont ceux du `security.User`, donnés à la connexion
(`Account.Roles` avec `security.Auth`). Une règle s'exécute avant le
handler et avant la lecture de l'entrée : une requête refusée ne coûte
rien de plus.

Pour une page, un 401 affiche la page d'erreur, dans la mise en page.
Pour envoyer plutôt les visiteurs vers le formulaire de connexion,
donnez aux routes une [vue d'erreur](./errors) qui répond
`web.Redirect("/login")` pour un 401.

## Une règle à vous

Une règle est un type avec deux méthodes : `Authorize`, qui renvoie
`nil` pour laisser passer la requête, et `String`, son nom dans les
listes de routes :

<<< @/code/examples/access/main.go#rule

`r.PathValue("id")` lit le chemin ; `security.CurrentUser` la session.
Une règle peut aussi lire un en-tête, l'heure, ou interroger une base de
données : elle reçoit le contexte de la requête.

## Voir la règle de chaque route

`tenon routes` liste les routes telles que l'application les déclare,
avec leur règle :

```text
METHOD  PATTERN             ACCESS          INPUT          OUTPUT
GET     /{$}                public          -              main.Text
GET     /account            logged-in       -              main.Text
GET     /users/{id}/orders  owner-or-admin  main.UserID    main.Text
GET     /admin/stats        role=admin      -              main.Text
POST    /api/coupons/check  public          main.Coupon    main.Discount
```

Une revue la lit pour vérifier qu'aucune route n'est plus ouverte
qu'elle ne devrait. La Dev UI montre le même tableau.

## Les limites

`security.Limiter` ralentit les échecs répétés pour une clé : un compte,
une adresse de client, un coupon. Il répond combien de temps la clé doit
attendre :

<<< @/code/examples/access/main.go#limit

`security.NewLimiter(free, base, max, window)` laisse passer `free`
échecs ; ensuite, chaque échec bloque la clé pendant `base`, doublé à
chaque nouvel échec jusqu'à `max`. Une clé est oubliée `window` après
son dernier échec. `Reset` l'oublie tout de suite, après un succès.

`web.TooManyRequests(message, wait)` répond 429 avec `Retry-After`, en
secondes. `web.ClientIP(ctx)` est l'adresse du client, lue dans les
en-têtes du proxy seulement quand le proxy est dans
`server.trusted-proxies` ; `security.AddrKey` regroupe les adresses IPv6
par /64, le bloc que détient en général un abonné.

Les connexions sont déjà limitées, par compte et par adresse : voir
[La connexion](./authentication#ce-qu-apprend-un-attaquant). Un limiteur
vit en mémoire : chaque instance compte de son côté.

## Code complet

::: details main.go
<<< @/code/examples/access/main.go
:::
