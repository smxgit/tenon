# Le temps réel

Le module `sse` pousse des mises à jour vers les pages que les gens ont
ouvertes : une commande est prête, et la page du client l'affiche sans
rechargement. Il utilise les Server-Sent Events, un flux que le
navigateur garde ouvert, et l'extension SSE de htmx : pas de WebSocket,
pas de JavaScript à écrire.

## Installer

<<< @/code/examples/realtime/main.go#wire

Avec le module installé, `web.Head()` dans la mise en page charge aussi
l'extension SSE de htmx.

## La route du flux

Une page ouvre un seul flux, depuis une route à vous :

<<< @/code/examples/realtime/main.go#stream

Le handler abonne la requête à des **sujets** (topics), des noms comme
`orders` ; `sse.Topic("user", u.ID)` en construit un à partir de
morceaux. Le handler les choisit, jamais le navigateur : un visiteur ne
peut pas écouter le sujet de quelqu'un d'autre. La route a sa règle
d'accès comme toute autre : ici `LoggedIn()`, et un visiteur non
connecté reçoit un 401.

## Publier

N'importe quel code publie sur un sujet, et chaque flux abonné reçoit
l'événement :

<<< @/code/examples/realtime/main.go#publish

Il y a deux sortes d'événements :

| Événement | La page | Pour |
| --- | --- | --- |
| `sse.Signal("orders-changed")` | déclenche un événement DOM de ce nom | dire aux pages que quelque chose a changé ; chaque page recharge sa partie, avec les droits de son utilisateur |
| `sse.HTML(view)` | insère le HTML dans la cible de l'élément connecté | un fragment destiné au sujet d'un seul utilisateur |

Un signal ne porte pas de données : chaque page qui le reçoit redemande
au serveur, par ses routes et ses règles d'accès habituelles.
Préférez-le pour tout ce qui est partagé, et n'envoyez du HTML qu'à un
sujet qui appartient à un seul utilisateur.

## La page

<<< @/code/examples/realtime/views.templ#page

`hx-sse:connect` ouvre le flux. Les événements sans nom (HTML) vont dans
le `hx-target` de l'élément, avec son `hx-swap`. Les événements nommés
(signaux) déclenchent `hx-trigger="orders-changed from:body"`.

La liste se recharge aussi sur `htmx:sse:after:connection`, déclenché à
chaque ouverture du flux : au chargement de la page, et quand le
navigateur se reconnecte après `sse.max-age` ou une coupure réseau. Les
événements publiés pendant la déconnexion ne sont pas rejoués : c'est ce
rechargement qui garde la liste juste.

<<< @/code/examples/realtime/views.templ#notice

## Les flux en production

| Clé | Par défaut | |
| --- | --- | --- |
| `sse.keep-alive` | `15s` | un commentaire envoyé sur un flux inactif, pour que les proxys ne le ferment pas |
| `sse.max-age` | `5m` | le flux se ferme et le navigateur se reconnecte aussitôt, en repassant par la règle d'accès : une déconnexion ou un rôle retiré arrête les événements |
| `sse.max-streams` | `10000` | au-delà, un nouveau flux reçoit un 503 |

Un hub livre aux flux de sa propre instance. Avec plusieurs instances,
`tenon add sse-relay` ajoute `sse.Relay(db)` : `Publish` écrit alors
l'événement dans la base, dans la transaction de son contexte s'il y en
a une (livré une fois validée), et chaque instance le livre à ses flux.
Les événements ne sont pas rejoués : une page qui se reconnecte reçoit
les événements publiés à partir de ce moment, d'où le rechargement sur
`htmx:sse:after:connection` ci-dessus.

Sans relais, `Publish` envoie aussitôt, même dans une transaction qui
sera ensuite annulée (rollback). Publiez plutôt après la validation :

```go
db.AfterCommit(ctx, func() { hub.Publish(ctx, "orders", sse.Signal("orders-changed")) })
```

## Code complet

::: details main.go
<<< @/code/examples/realtime/main.go
:::

::: details views.templ
<<< @/code/examples/realtime/views.templ
:::
