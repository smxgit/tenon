# Tutoriel : une bibliothèque partagée

Dans ce tutoriel, vous construisez pas à pas une petite application où
chacun ajoute les livres qu'il possède et voit apparaître ceux des
autres. À la fin, elle a des comptes, une base de données, des
couvertures de livres, une page qui se met à jour en direct, des tests,
et une image que vous pouvez lancer dans un conteneur.

```text
┌──────────────────────────────────────────────┐
│ Bookshelf                 Add a book  Log out│
├──────────────────────────────────────────────┤
│ Bookshelf                                    │
│  [cover] Dune — Frank Herbert, 1965   Delete │
│  [cover] Learning Go — Jon Bodner, 2024      │
│  …       (un livre ajouté par quelqu'un      │
│           d'autre apparaît ici               │
│           sans recharger)                    │
└──────────────────────────────────────────────┘
```

## Avant de commencer

Il vous faut Go et la commande `tenon` : voir
[Installation](../guide/installation). Aucune connaissance de Go n'est
supposée : les encadrés **Côté Go** expliquent chaque notion la première
fois que le tutoriel s'en sert, et les pages [Go pour Tenon](../go/modules)
vont plus loin.

Un nouveau fichier est d'abord montré depuis son début : la ligne
`package` et les imports. Dans un fichier Go que vous modifiez, les
extraits laissent les imports de côté : votre éditeur les ajoute à
l'enregistrement (VS Code avec l'extension Go, GoLand). Dans un fichier
`.templ`, il ne le fait pas : la page les montre donc quand ils
changent.

Chaque étape se termine par le code complet des fichiers qu'elle modifie.
Si quelque chose ne fonctionne pas, comparez vos fichiers avec lui.

L'application reste en anglais (ses textes, son code et ses
commentaires), comme le code de toute la documentation.

## Les étapes

1. [Créer le projet](./01-create)
2. [Une première page et une mise en page](./02-first-page)
3. [Les routes et les handlers typés](./03-routes)
4. [Un formulaire, la validation, les erreurs dans la page](./04-form)
5. [Une base de données : migration, entité, dépôt généré](./05-database)
6. [htmx : mettre à jour une partie de la page](./06-htmx)
7. [Les comptes : sessions, connexion, règles d'accès](./07-accounts)
8. [L'envoi de fichiers : une couverture de livre](./08-covers)
9. [Le temps réel : les autres voient un nouveau livre apparaître](./09-realtime)
10. [Les tests, la compilation et le déploiement en conteneur](./10-ship)
