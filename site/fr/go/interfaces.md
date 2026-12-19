# Les interfaces

Une **interface** est un ensemble de méthodes. Tout type qui a ces
méthodes la satisfait, sans avoir à le dire.

## Définir et satisfaire

<<< @/code/examples/gofor/interfaces/example_test.go#define

`Email` et `Log` ne mentionnent jamais `Notifier` : avoir
`Notify(string) error` suffit. Le code écrit pour l'interface fonctionne
avec les deux :

<<< @/code/examples/gofor/interfaces/example_test.go#use

<<< @/code/examples/gofor/interfaces/example_test.go#call

`io.Writer`, une interface de la bibliothèque standard avec une seule
méthode, `Write`, permet à `Log` d'écrire dans le terminal, un fichier,
une connexion réseau, ou un `strings.Builder` dans un test.

## De petites interfaces

Les interfaces de Go sont petites, souvent une seule méthode :
`io.Reader`, `io.Writer`, `fmt.Stringer`, et `error` elle-même
(`Error() string`). La fonction qui a besoin d'un comportement déclare
l'interface, avec les seules méthodes qu'elle appelle ; les types qui le
fournissent n'ont pas besoin de la connaître.

## Où Tenon s'en sert

- `web.View` est une interface : un composant templ, un `web.Template`,
  un `web.Redirect` sont tous des vues. Voir [Les pages](../guide/pages).
- Un composant n'implémente `Start`, `Stop` ou `CheckHealth` que s'il en
  a besoin : Tenon regarde quelles méthodes il a. Voir
  [L'application](../guide/app).
- `web.Rule` (`Authorize`, `String`) est la manière d'écrire une règle
  d'accès. Voir [Les routes](../guide/routing#les-regles-d-acces).
- Un middleware est une fonction de `http.Handler` vers `http.Handler`,
  une interface de `net/http`.
