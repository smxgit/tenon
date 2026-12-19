# Les modules et les paquets

Le code Go vit dans des **paquets**, et les paquets vivent dans des
**modules**.

## Un paquet

Un paquet est un dossier de fichiers `.go` qui commencent tous par la
même ligne `package` :

<<< @/code/examples/gofor/modules/shop/shop.go#package

Un nom qui commence par une majuscule, comme `Product`, `New` ou
`Label`, est **exporté** : les autres paquets peuvent s'en servir. Un nom
en minuscule, comme `price` ou `euros`, reste dans son paquet. Il n'y a
pas de mot-clé `public` ou `private` : la première lettre décide.

`package main` est le paquet qui devient un programme : sa fonction
`main` s'exécute au démarrage du programme.

## Importer un paquet

Un autre paquet l'importe par son chemin, et utilise ses noms exportés
après le nom du paquet :

<<< @/code/examples/gofor/modules/example_test.go#import

<<< @/code/examples/gofor/modules/example_test.go#use

`fmt` et `strings` viennent de la bibliothèque standard de Go ; leur
chemin est court. Un paquet d'un module a le chemin du module, puis son
dossier.

## Un module

Un module est un projet : un dossier avec un fichier `go.mod` à sa
racine. Il nomme le module et liste les modules qu'il utilise, avec
leurs versions :

```text
module bookshelf

go 1.27

require github.com/smxgit/tenon v0.7.0
```

`go.sum` contient les sommes de contrôle de ces modules : un
téléchargement qui diffère de ce qui a été enregistré arrête la
compilation. Committez les deux fichiers.

| Commande | Ce qu'elle fait |
| --- | --- |
| `go get github.com/smxgit/tenon@latest` | ajoute un module, ou change sa version |
| `go mod tidy` | ajoute ce que le code importe, retire ce qu'il n'importe plus |
| `go build ./...` | compile tous les paquets du module (`./...` : ce dossier et ceux en dessous) |

## Où Tenon s'en sert

- `tenon new` crée un module avec un seul `package main`, l'application.
- Les modules qui ont besoin de code hors de la bibliothèque standard,
  comme les pilotes de base de données, sont des modules à part
  (`github.com/smxgit/tenon/starters/sqlite`) : votre module ne les
  télécharge que si vous les utilisez.
- Le [tutoriel](../tutorial/01-create) commence là.
