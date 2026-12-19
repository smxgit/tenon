# Les tags de struct

Un **tag de struct** est une chaîne après un champ, entre accents
graves. Il ne fait rien par lui-même : un paquet le lit pour savoir
comment traiter le champ.

<<< @/code/examples/gofor/tags/example_test.go#struct

Un tag contient des paires `clé:"valeur"` séparées par des espaces.
Chaque paquet lit sa propre clé et ignore les autres : `json` pour
`encoding/json`, `validate` pour les vérifications de Tenon.

## Un tag au travail : JSON

<<< @/code/examples/gofor/tags/example_test.go#json

```text
{"id":1,"name":"Green tea","price_cents":450}
```

`json:"price_cents"` renomme le champ, et `json:"-"` laisse `Notes`
dehors.

## Lire un tag

Un programme lit les tags avec `reflect` :

<<< @/code/examples/gofor/tags/example_test.go#read

Une erreur dans un tag, comme `json:name` sans les guillemets, n'est pas
une erreur de compilation : `go vet` la signale. `tenon generate`
signale les erreurs dans les tags de Tenon, avec le fichier et la ligne.

## Où Tenon s'en sert

| Tag | Lu par | Voir |
| --- | --- | --- |
| `path`, `query`, `form`, `header`, `cookie`, `file` | le code d'entrée généré | [Les routes](../guide/routing#les-entrees) |
| `validate`, `default` | le code d'entrée généré | [Les routes](../guide/routing#les-entrees) |
| `json` | le code JSON généré | [Les API JSON](../guide/json-api) |
| `cfg`, `default`, `validate` | `config.Bind` | [La configuration](../guide/configuration) |
| `db` | les dépôts générés | [la base de données du tutoriel](../tutorial/05-database) |

Tenon les lit quand le code est généré, ou au démarrage pour la
configuration, jamais à chaque requête.
