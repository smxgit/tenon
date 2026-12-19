# Démarrage rapide

En cinq minutes, vous allez créer une application, la lancer, et
modifier une page pendant qu'elle tourne.

## Créer l'application

```sh
tenon new app hello --with templ
```

Cette commande crée un dossier `hello` avec une application complète :
une page d'accueil, un petit formulaire, une API JSON, des tests et la
configuration. `--with templ` écrit les pages avec
[templ](https://templ.guide). La commande télécharge ensuite ce dont le
projet a besoin, ce qui prend un moment la première fois.

Le dossier contient :

| Fichier | Ce que c'est |
| --- | --- |
| `main.go` | Le programme : il démarre Tenon et dit de quoi l'application est faite |
| `views.templ` | Le HTML des pages |
| `views_templ.go` | Généré depuis `views.templ` : ne pas le modifier |
| `pages.go` | Les fonctions qui répondent aux requêtes des pages |
| `api.go` | L'API JSON sous `/api` |
| `zz_tenon_gen.go` | Généré par Tenon à partir de vos types (lecture des formulaires et du JSON) : ne pas le modifier |
| `config/` | La configuration : `application.yaml` pour tous les profils, puis un fichier par profil (`dev`, `prod`) |
| `static/` | Le CSS et les autres fichiers servis tels quels |
| `main_test.go` | Les tests |
| `go.mod`, `go.sum` | Le module : le nom du projet, ce dont il dépend, et les sommes de contrôle de ces dépendances |
| `README.md` | Les commandes du projet |

::: tip Côté Go
Un **module** est un projet Go : un dossier avec un fichier `go.mod` qui
lui donne un nom (ici `hello`) et liste les modules qu'il utilise, avec
leurs versions. Un **package** est un dossier de fichiers `.go` qui
commencent par la même ligne `package` ; `package main` est celui qui
devient un programme.
:::

## La lancer

```sh
cd hello
go tool tenon dev
```

Ouvrez [http://localhost:8080](http://localhost:8080) : la page d'accueil
affiche un formulaire. Tapez un nom et appuyez sur **Greet** ; la
salutation apparaît en dessous sans recharger la page. C'est htmx qui
travaille.

`tenon dev` surveille vos fichiers. Quand vous en enregistrez un, il
recompile le programme, le relance et recharge le navigateur.

::: tip Côté Go
`go tool tenon` lance la commande `tenon` dans la version exacte que le
projet indique dans `go.mod` : tous ceux qui travaillent sur le projet
utilisent la même.
:::

## Regarder le code

`main.go` démarre Tenon et assemble l'application :

<<< @/code/examples/hello/testdata/hello/main.go

`a.Access(web.Public())` donne à toutes les routes de l'application la
règle « tout le monde peut la voir » : les routes qui suivent n'ont pas
besoin de règle à elles ; une application avec des comptes écrit plutôt
`a.Access(security.LoggedIn())`. `a.Page("/", home())` affiche la page
`home` sur `/`, et `a.GET("/greet", greet)` répond au formulaire. Les pages elles-mêmes sont
dans `views.templ` :

<<< @/code/examples/hello/testdata/hello/views.templ

Le formulaire envoie `name` à `/greet` ; `hx-get` et `hx-target` disent à
htmx d'aller chercher la réponse et de la placer dans `#greeting`.

::: tip Côté Go
`views.templ` n'est pas du Go : `templ generate` le transforme en
`views_templ.go`, qui en est. `tenon dev` le fait pour vous à chaque
enregistrement ; ne modifiez jamais le fichier généré.
:::

## Modifier une page

Ouvrez `views.templ`, changez le texte du `<h1>` dans `home`, et
enregistrez. Le navigateur se recharge avec votre modification.

Pendant que `tenon dev` tourne,
[http://localhost:8080/_tenon/](http://localhost:8080/_tenon/) ouvre la
**Dev UI** : les routes de l'application, sa configuration avec la
provenance de chaque valeur, et le résultat de ses tests, relancés après
chaque modification.

## Ensuite

Le tutoriel construira une application complète pas à pas, et les guides
couvriront chaque partie de Tenon. En attendant, la
[référence](../reference/configuration) liste chaque clé de
configuration, chaque module et chaque commande.
