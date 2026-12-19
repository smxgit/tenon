# 9. Le temps réel : les autres voient un nouveau livre apparaître

Quand quelqu'un ajoute un livre, les autres ne le voient qu'en
rechargeant la page. Nous rendons l'étagère vivante : chaque page ouverte
garde une connexion avec le serveur, qui la prévient quand l'étagère
change, et la page recharge sa liste toute seule.

## Ajouter le module de temps réel

```sh
go tool tenon add sse
```

Il ajoute à `main.go` la ligne `a.Install(sse.Module())`, et à
`config/application.yaml` ses clés, en commentaire. Le module utilise les
[Server-Sent Events](https://developer.mozilla.org/fr/docs/Web/API/Server-sent_events) :
une requête qui reste ouverte, sur laquelle le serveur envoie des
messages. `web.Head()` charge maintenant aussi l'extension `hx-sse` de
htmx.

## Un flux, et un signal

Dans `pages.go`, `BookPages` reçoit le **hub** du module, qui tient les
flux ouverts :

<<< @/code/tutorial/step09/pages.go#controller

À la fin du fichier, trois ajouts :

<<< @/code/tutorial/step09/pages.go#live

- `Events` ouvre le flux du sujet `"books"`. Comme toutes les routes, il
  demande un compte ; c'est le handler qui choisit le sujet, jamais le
  navigateur.
- `Books` répond la liste seule, pour une page qui la recharge.
- `changed` publie le signal `books-changed` sur le sujet.

`List` enveloppe la page dans la connexion :

<<< @/code/tutorial/step09/pages.go#list

`Create` et `Delete` appellent `p.changed(ctx)` une fois l'étagère
modifiée :

<<< @/code/tutorial/step09/pages.go#form

<<< @/code/tutorial/step09/pages.go#delete

::: info Pourquoi un signal, et pas le nouveau livre ?
Le serveur pourrait envoyer lui-même le HTML du livre. Mais la liste
diffère d'une personne à l'autre : seule la personne qui a ajouté un livre
voit son bouton **Delete**. Avec un signal, chaque page redemande sa
liste, avec les droits de son propre compte.
:::

## La page écoute

Dans `views.templ`, la liste passe dans un composant à elle, `bookItems`,
qui se recharge quand le signal arrive, et `live` ouvre la connexion :

<<< @/code/tutorial/step09/views.templ#list

`hx-sse:connect="/events"` ouvre le flux ; chaque évènement reçu devient
un évènement DOM du même nom. `hx-trigger="books-changed from:body"`
redemande alors `/books/list`, et `hx-swap="outerHTML"` met la réponse à
la place de la liste. Le formulaire n'en fait pas partie : ce que
quelqu'un est en train de taper reste.

## Brancher le tout

Dans `main.go`, le contrôleur reçoit le hub :

<<< @/code/tutorial/step09/main.go#routes

## Essayer

Enregistrez. Ouvrez l'étagère dans deux navigateurs différents (ou une
fenêtre normale et une fenêtre privée), connectés avec deux comptes.
Ajoutez un livre dans l'un : il apparaît dans l'autre, sans recharger.
Supprimez-le : il disparaît des deux.

Le hub envoie le signal aux pages connectées à cette instance de
l'application. Quand plusieurs instances tournent derrière un répartiteur
de charge, le module `sse-relay` fait passer les signaux de l'une à
l'autre par la base de données.

## Code complet de cette étape

::: details pages.go
<<< @/code/tutorial/step09/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step09/views.templ
:::

::: details main.go
<<< @/code/tutorial/step09/main.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step09/config/application.yaml
:::
