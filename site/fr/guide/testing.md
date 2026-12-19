# Les tests

Une application Tenon se teste avec `go test`, comme tout programme Go
(voir [Les tests en Go](../go/tests) pour les bases). Deux sortes de
tests en couvrent l'essentiel.

## Un handler est une fonction

Un handler typé prend un contexte et une struct et renvoie une valeur et
une erreur : un test l'appelle directement, sans serveur.

<<< @/code/examples/testing/main.go#handler

<<< @/code/examples/testing/main_test.go#unit

## L'application entière

Pour tester ce que le handler ne voit pas (la lecture de la query, la
validation, le JSON, les règles d'accès), un test démarre l'application,
sur des ports aléatoires avec le profil `dev`, et lui envoie de vraies
requêtes. `tenon new app` écrit cette fonction dans `main_test.go` :

<<< @/code/examples/testing/main_test.go#start

- `tenon.RunContext` exécute l'application jusqu'à l'annulation du
  contexte, et renvoie ce qui a échoué au démarrage ou à l'arrêt.
- `tenon.WithConfig` remplace les sources de la configuration : ici le
  profil et les adresses (`:0` choisit un port libre).
  `SecretDirs: []string{}` tient le test à l'écart des dossiers de
  secrets de la machine.
- `tenon.OnListen` donne les adresses une fois les serveurs à l'écoute.

<<< @/code/examples/testing/main_test.go#http

Chaque test a sa propre application ; pour une base de données, donnez
aussi à chacun la sienne, comme `sqlite.TempDatabase(t)` pour
`--datasource.url`.

## Les lancer

```sh
go test ./...
go test -race ./...
```

`tenon dev` exécute les tests concernés après chaque modification, et la
page Tests de la [Dev UI](./dev-ui) montre le résultat avec la
couverture. Pour les tâches de fond, voir
[tester les tâches](./jobs#suivre-et-tester).

## Code complet

::: details main_test.go
<<< @/code/examples/testing/main_test.go
:::
