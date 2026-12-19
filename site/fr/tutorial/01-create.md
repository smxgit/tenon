# 1. Créer le projet

Nous créons l'application avec la commande `tenon` et nous la lançons.
À la fin de cette étape, une page répond sur votre ordinateur et se
recharge toute seule quand vous modifiez le code.

## La créer

Dans le dossier où vous rangez vos projets :

```sh
tenon new app bookshelf --with templ
cd bookshelf
```

`tenon new app` écrit une application complète dans le dossier
`bookshelf` : une page d'accueil avec un petit formulaire, une API JSON,
des tests et la configuration. `--with templ` écrit les pages avec
[templ](https://templ.guide), un langage pour le HTML que Go compile :
une erreur dans une page est une erreur avec un numéro de ligne, comme
dans le code Go. La commande télécharge ensuite ce dont le projet a
besoin, ce qui prend un moment la première fois.

## La lancer

```sh
go tool tenon dev
```

Ouvrez [http://localhost:8080](http://localhost:8080). Vous voyez une page
intitulée **bookshelf** avec un formulaire : tapez un nom et appuyez sur
**Greet**.

Laissez `tenon dev` tourner pendant tout le tutoriel. À chaque fois que
vous enregistrez un fichier, il régénère ce qui doit l'être, recompile le
programme, le relance et recharge la page dans le navigateur. Si le code
ne compile pas, le navigateur affiche l'erreur et la ligne.

::: tip Côté Go
`go tool tenon` lance la commande `tenon` dans la version exacte inscrite
dans le `go.mod` du projet : tous ceux qui travaillent sur le projet
utilisent la même. Le `tenon` que vous avez installé ne sert qu'à créer
des projets.
:::

## Ce que contient le dossier

| Fichier | Ce que c'est |
| --- | --- |
| `main.go` | Le programme : il démarre Tenon et dit de quoi l'application est faite |
| `views.templ` | Le HTML des pages |
| `views_templ.go` | Généré depuis `views.templ` : ne pas le modifier |
| `pages.go` | La fonction qui répond au formulaire |
| `api.go` | L'API JSON sous `/api` |
| `zz_tenon_gen.go` | Généré par Tenon à partir de vos types : ne pas le modifier |
| `config/` | La configuration, par profil (`dev` sur votre ordinateur, `prod` en production) |
| `static/` | Le CSS et les autres fichiers servis tels quels |
| `main_test.go` | Les tests : `go test ./...` les lance |
| `go.mod`, `go.sum` | Le module : son nom et ce dont il dépend |

Le cœur de l'application est `main.go` :

<<< @/code/tutorial/step01/main.go

La fonction `wire` reçoit l'application `a` et dit de quoi elle est
faite : ici, toutes les routes sont publiques, les pages partagent une
mise en page, et trois routes répondent aux requêtes. Tenon l'appelle
une fois au démarrage.

::: tip Côté Go
Un programme Go démarre dans la fonction `main` du paquet `main`. Ici,
`main` passe `wire` à `tenon.Run`, qui lit la configuration, appelle
`wire`, puis sert les requêtes jusqu'à l'arrêt du programme.

Plus dans [Les modules et les paquets](../go/modules).
:::

À l'étape suivante, nous remplaçons la page de démonstration par la liste
des livres.
