# Les tests

Les tests de Go sont du code Go : des fonctions dans des fichiers qui se
terminent par `_test.go`, lancées par `go test`. Aucun framework à
installer.

## Un test

<<< @/code/examples/gofor/tests/price.go#code

<<< @/code/examples/gofor/tests/price_test.go#test

Un test est une fonction `TestXxx(t *testing.T)`. `t.Errorf` signale un
échec et continue ; `t.Fatalf` signale et arrête le test. Celui-ci est un
**test en table** : les cas forment une liste, et une seule boucle les
vérifie tous. Ajouter un cas tient en une ligne.

## Les lancer

| Commande | Lance |
| --- | --- |
| `go test ./...` | tous les tests du module |
| `go test -run TestEuros ./...` | les tests dont le nom correspond |
| `go test -race ./...` | avec le détecteur de concurrence, qui trouve les accès non synchronisés entre goroutines |
| `go test -cover ./...` | et affiche la part du code que les tests exécutent |

## Des exemples qui se vérifient

Une fonction `Example…` dans un fichier de test montre comment utiliser
un paquet, et son commentaire `// Output:` est vérifié au lancement des
tests : les exemples de ces pages sont des tests.

## Où Tenon s'en sert

- Un handler est une fonction : testez-le en l'appelant, avec un `ctx` et
  une entrée, et vérifiez son résultat et son erreur.
- `main_test.go`, écrit par `tenon new`, démarre toute l'application sur
  un port libre et lui envoie des requêtes ; le
  [tutoriel](../tutorial/10-ship) en ajoute un qui s'inscrit et ajoute un
  livre.
- `tenon dev` lance les tests que concerne une modification après
  chaque enregistrement, et la Dev UI affiche leur résultat et leur
  couverture.
