# Introduction

Tenon est un framework pour construire des applications web en
[Go](https://go.dev). Il couvre ce dont la plupart des applications ont
besoin : des pages HTML, des formulaires, une API JSON, une base de
données, des comptes et des connexions, l'envoi de fichiers, les mails,
le travail en arrière-plan et des pages qui se mettent à jour en direct.
Le résultat est **un seul programme**, que l'on copie sur un serveur et
que l'on lance.

Ce guide suppose que vous savez comment fonctionne le web (HTML,
formulaires, HTTP), mais **pas Go**. Quand une page utilise quelque chose
de propre à Go, un encadré comme celui-ci l'explique.

::: tip Côté Go
Go est un langage compilé : `go build` transforme votre code en un seul
fichier exécutable, qui contient tout ce dont il a besoin. Rien à
installer sur le serveur, et beaucoup d'erreurs (un nom mal écrit, un
mauvais type) sont détectées avant même que le programme ne tourne.
:::

## Un avant-goût

Une application Tenon est un programme Go avec une fonction, appelée par
convention `Wire`, qui dit de quoi l'application est faite. Voici une
application complète avec une page :

<<< @/code/examples/taste/app.go#wire

Et la page elle-même, écrite avec [templ](https://templ.guide), un langage
pour le HTML qui devient du code Go :

<<< @/code/examples/taste/hello.templ#view

Quand quelqu'un ouvre `/`, Tenon affiche `Hello("Ada")` et envoie le
HTML. `web.Public()` dit que tout le monde peut voir la page. Chaque page
doit dire qui peut la voir : Tenon refuse de démarrer si l'une d'elles ne
le dit pas, et aucune page ne reste ouverte par erreur.

::: tip Côté Go
`func Wire(a *tenon.App) error` déclare une fonction nommée `Wire`. Elle
prend un paramètre, `a`, de type `*tenon.App` (un pointeur vers
l'application de Tenon, que la fonction peut modifier), et rend une
`error`. Rendre `nil` veut dire « pas d'erreur ». Go n'a pas d'exceptions :
une fonction qui peut échouer rend une erreur, et l'appelant la vérifie.
:::

## Ce qui distingue Tenon

- **Sûr par défaut.** La protection contre les requêtes falsifiées
  (CSRF), une Content-Security-Policy stricte, des cookies sûrs et des
  délais d'attente sont actifs dès le départ. En désactiver un est une
  ligne de configuration visible.
- **Sans magie.** Tout ce que l'application utilise est créé dans
  `Wire`, à la vue de tous. Le code que Tenon génère pour vous est du Go
  ordinaire, enregistré dans votre projet, que vous pouvez lire.
- **Du Go standard.** Chaque page et chaque API est un simple
  `http.Handler`, l'interface de la bibliothèque standard de Go : tout
  outil écrit pour elle fonctionne avec Tenon.
- **Un seul binaire.** Les pages, les fichiers statiques et la
  configuration sont compilés dans le programme. Les sondes de santé, les
  certificats TLS et les versions signées viennent avec.

## Pour la suite

1. [Installer Go et Tenon](./installation).
2. [Créer votre première application](./quick-start).
