# context.Context

Un `context.Context` accompagne un travail, comme une requête, de
fonction en fonction. Il porte deux choses : **quand s'arrêter** (une
échéance, ou une annulation), et quelques **valeurs** sur le travail,
comme l'utilisateur connecté.

## S'arrêter à temps

<<< @/code/examples/gofor/context/example_test.go#slow

`ctx.Done()` est un canal qui se ferme quand le travail doit s'arrêter :
l'échéance est passée, ou l'appelant a annulé. `ctx.Err()` dit alors
pourquoi.

<<< @/code/examples/gofor/context/example_test.go#timeout

`context.WithTimeout` donne un contexte qui se termine après 50 ms ;
l'appel lent s'arrête là au lieu de prendre 2 secondes. `defer cancel()`
libère le minuteur au retour de la fonction.

## Les règles

- Une fonction qui peut bloquer, comme un appel à la base de données ou
  une requête HTTP, prend un `ctx context.Context` en premier paramètre.
- Elle transmet ce `ctx` à ce qu'elle appelle : toute la chaîne s'arrête
  ensemble.
- `context.Background()` commence une chaîne, dans `main` ou dans un
  test ; ailleurs, utilisez le `ctx` que vous avez reçu.

## Où Tenon s'en sert

- Chaque handler reçoit le `ctx` de la requête. Quand le navigateur s'en
  va, il est annulé, et les appels à la base faits avec lui s'arrêtent
  aussi.
- Il porte les valeurs de la requête : `security.CurrentUser(ctx)`,
  `web.IsHTMX(ctx)`, l'identifiant de la requête dans les journaux.
- Le `Stop(ctx)` des composants reçoit un contexte qui se termine avec
  le délai d'arrêt : [L'application](../guide/app).
