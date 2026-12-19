# Les génériques

Une fonction ou un type **générique** fonctionne avec plusieurs types,
écrit une seule fois. Les types sont des **paramètres de type**, entre
crochets.

## Une fonction générique

<<< @/code/examples/gofor/generics/example_test.go#func

`[T cmp.Ordered]` dit : `T` est n'importe quel type dont les valeurs se
comparent avec `<` et `>`. Cette exigence est la **contrainte** ; `any`
signifie aucune exigence.

## Un type générique

<<< @/code/examples/gofor/generics/example_test.go#type

<<< @/code/examples/gofor/generics/example_test.go#call

Go déduit en général le paramètre de type des arguments, comme pour
`Largest([]int{…})` ; un type s'écrit avec lui, `Page[string]`.

## Où Tenon s'en sert

Dans Tenon, vous utilisez les génériques plus souvent que vous n'en
écrivez :

- `a.Need[*Catalog]()` retrouve une valeur par son type :
  [L'application](../guide/app).
- `config.Bind[ShopConfig](a.Config(), "shop")` remplit une struct de
  votre type : [La configuration](../guide/configuration).
- `config.Secret[string]` et `web.Created[Product]` enveloppent une
  valeur de n'importe quel type.
- `a.GET(path, handler)` lit les types d'entrée et de sortie dans la
  signature du handler : le compilateur les vérifie.
- Un dépôt embarque `data.CRUD[Book, int64]` : l'entité et sa clé.
