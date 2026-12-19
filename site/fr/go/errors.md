# Les erreurs

Go n'a pas d'exceptions. Une fonction qui peut échouer renvoie une
`error` comme dernier résultat, et l'appelant la vérifie.

## Renvoyer et vérifier

<<< @/code/examples/gofor/errors/example_test.go#sentinel

<<< @/code/examples/gofor/errors/example_test.go#handle

`err != nil` signifie l'échec. Les autres résultats ne doivent alors pas
servir. Chaque appelant décide : traiter l'erreur, ou la renvoyer à son
propre appelant, souvent avec plus de contexte.

## Ajouter du contexte : envelopper

<<< @/code/examples/gofor/errors/example_test.go#wrap

`fmt.Errorf` avec `%w` **enveloppe** l'erreur : le message dit où elle
s'est produite (`invoice of order 7: not found`), et l'erreur d'origine
est toujours à l'intérieur.

## Regarder dedans : errors.Is et errors.As

- `errors.Is(err, ErrNotFound)` dit si `ErrNotFound` est l'erreur ou est
  enveloppée dedans, à n'importe quelle profondeur.
- `errors.As(err, &target)` retrouve une erreur d'un type donné et donne
  accès à ses champs :

<<< @/code/examples/gofor/errors/example_test.go#as

Comparez les erreurs avec ces deux fonctions, pas avec `==` ni par leur
message : une erreur enveloppée n'est pas `==` à l'originale, et les
messages changent.

## Où Tenon s'en sert

- Un handler renvoie `(Out, error)`. Une `*web.Error` est pour le
  client ; toute autre erreur donne un 500 dont la cause va dans les
  journaux : [Les erreurs](../guide/errors).
- `errors.As(err, &e)` retrouve une `*web.Error` dans un test.
- `wire` renvoie une `error` : en renvoyer une arrête le démarrage avec
  ce message.
