# Les journaux et la santé

## Les journaux

Tenon journalise avec `log/slog` de Go : des lignes JSON par défaut, un
objet par événement, prêtes pour n'importe quel collecteur.

| Clé | Par défaut | |
| --- | --- | --- |
| `log.level` | `info` | `debug`, `info`, `warn` ou `error` |
| `log.format` | `json` | `text` pour une personne qui lit un terminal (le profil `dev` de `tenon new` le règle) |
| `log.source` | | ajoute le fichier et la ligne de chaque appel |

`a.Logger()` est le journal de l'application. Avec le contexte de la
requête (`a.Logger().InfoContext(ctx, …)` ou `LogAttrs(ctx, …)`), une ligne reçoit
l'identifiant de la requête, et celui de la trace quand la requête est
arrivée avec un en-tête W3C `traceparent`. Les fonctions `slog.Info` du paquet ne
l'utilisent pas : passez le journal au code qui journalise.

## Les erreurs et les identifiants de requête

Chaque requête a un identifiant : le `X-Request-ID` reçu quand il fait
de 1 à 128 lettres, chiffres, `.`, `_`, `:` ou `-`, sinon un nouvel
UUIDv7. Il est renvoyé dans `X-Request-ID`.

<<< @/code/examples/observability/main.go#error

Une erreur qui n'est pas une `web.Error` est un bogue ou une panne : le
client reçoit une réponse générique avec l'identifiant de la requête,
jamais le texte de l'erreur…

```json
{"type":"about:blank","title":"Internal Server Error","status":500,"detail":"internal error","code":"internal","request_id":"req-7f3e"}
```

…et le journal reçoit l'erreur, avec le même identifiant pour la
retrouver :

```json
{"level":"ERROR","msg":"request failed","method":"GET","path":"/api/stock","error":"supplier: stock query: connection refused","request_id":"req-7f3e"}
```

## La santé

Le **port de management** (`management.addr`, `localhost:9090` par
défaut) sert deux sondes, à l'écart du trafic de l'application :

| Sonde | Répond | Pour |
| --- | --- | --- |
| `/livez` | `200 {"status":"up"}` tant que le processus tourne | redémarrer un processus bloqué |
| `/readyz` | `200`, ou `503` quand une vérification échoue ou que le serveur s'arrête | n'envoyer le trafic qu'aux instances qui peuvent servir |

Un composant ajouté avec `a.Add` qui a une méthode
`CheckHealth(ctx) error` participe à `/readyz` ; la base de données
aussi.

<<< @/code/examples/observability/main.go#health

Tant que le fournisseur est en panne, `/readyz` répond `503`, avec le
nom de chaque vérification mais jamais son erreur, qui va au journal :

```json
{"status":"down","checks":[{"name":"supplier","status":"down"},{"name":"tls","status":"up"}]}
```

```json
{"level":"WARN","msg":"health check failed","check":"supplier","error":"supplier: connection refused"}
```

`/livez` reste à `200` : redémarrer l'application ne ramènerait pas le
fournisseur. Chaque vérification a 5 secondes.

## L'arrêt

Sur `SIGTERM` (ou `SIGINT`), le serveur s'arrête dans l'ordre :

1. `/readyz` passe au rouge, et les répartiteurs de charge cessent
   d'envoyer de nouvelles requêtes ;
2. il continue de servir pendant `server.shutdown.drain-delay` (`0s`
   par défaut), le temps qu'ils s'en aperçoivent ;
3. il attend jusqu'à `server.shutdown.timeout` (`30s`) les requêtes en
   cours, puis autant pour arrêter les composants, dans l'ordre
   inverse.

Derrière un répartiteur de charge, réglez `drain-delay` à quelques
secondes, et donnez à la plateforme un délai de grâce plus long que
`drain-delay` plus deux fois `timeout`.

## Code complet

::: details main.go
<<< @/code/examples/observability/main.go
:::
