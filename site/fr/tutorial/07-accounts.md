# 7. Les comptes

L'étagère est partagée, mais n'importe qui peut s'en servir, et personne
ne sait qui a ajouté quoi. Nous ajoutons des comptes : on s'inscrit avec
un email et un mot de passe, l'étagère demande un compte, chaque livre
indique qui l'a ajouté, et seule cette personne peut le supprimer.

## Fermé par défaut

Dans `main.go`, la première ligne de `wire` change : toutes les routes
demandent maintenant un compte connecté, sauf celles qui disent le
contraire.

<<< @/code/tutorial/step07/main.go#access

Tenon le vérifie avant d'appeler un handler : un visiteur qui n'est pas
connecté reçoit 401 (« login required »), et une route que vous oubliez
d'ouvrir reste fermée. La feuille de style et htmx restent publics.

## La table des comptes

Une deuxième migration, `migrations/0002_accounts.up.sql`, crée les
comptes et note qui a ajouté chaque livre :

<<< @/code/tutorial/step07/migrations/0002_accounts.up.sql

et `migrations/0002_accounts.down.sql` l'annule :

<<< @/code/tutorial/step07/migrations/0002_accounts.down.sql

`email` est `UNIQUE` : la base refuse deux comptes avec le même.

## Les comptes en Go

Créez `users.go`. D'abord la ligne du paquet et les imports :

<<< @/code/tutorial/step07/users.go#head

Puis l'entité et son dépôt, comme pour les livres :

<<< @/code/tutorial/step07/users.go#user

Puis `Users`, qui crée les comptes et en retrouve un par son email :

<<< @/code/tutorial/step07/users.go#users

Le mot de passe n'est jamais enregistré : seulement une **empreinte**
(*hash*), qui ne permet pas de le retrouver. Quand deux personnes
s'inscrivent avec le même email, la base refuse la seconde, et `Create`
en fait le message « is already registered ».

::: tip Côté Go
`security.NewAuth` a besoin de quelque chose qui possède une méthode
`Account(ctx, login) (security.Account, error)` : une interface. `Users`
la possède, on peut donc la lui donner. En Go, un type ne dit pas quelles
interfaces il implémente : avoir les méthodes suffit.

Plus dans [Les interfaces](../go/interfaces).
:::

## S'inscrire, se connecter, se déconnecter

Créez `auth.go`, un contrôleur dont les routes disent `public`. Sa
ligne de paquet et ses imports :

<<< @/code/tutorial/step07/auth.go#head

Puis le contrôleur :

<<< @/code/tutorial/step07/auth.go#controller

<<< @/code/tutorial/step07/auth.go#signup

<<< @/code/tutorial/step07/auth.go#login

`security.PBKDF2{}.Hash` calcule l'empreinte du mot de passe, lentement
exprès. `p.auth.Check` compare un mot de passe à l'empreinte, et ralentit
les échecs répétés, par compte et par adresse, contre les essais au
hasard. Son message est le même que l'email ou le mot de passe soit faux,
pour ne pas révéler quels emails ont un compte.

La session garde qui est connecté. Nous y gardons aussi l'email, pour
l'afficher :

<<< @/code/tutorial/step07/auth.go#session

`security.SetUser` donne aussi à la session un nouveau jeton : un jeton
connu avant la connexion ne vaut plus rien après.

## Qui a ajouté un livre

`Book` gagne `AddedBy` :

<<< @/code/tutorial/step07/books.go#book

Dans `pages.go`, `shelf` passe l'email connecté à la vue, `Create`
l'enregistre, et `Delete` refuse (403) un livre ajouté par quelqu'un
d'autre :

<<< @/code/tutorial/step07/pages.go#list

<<< @/code/tutorial/step07/pages.go#form

<<< @/code/tutorial/step07/pages.go#delete

## Les pages

Dans `views.templ`, les imports gagnent `net/http`
(l'éditeur n'ajoute pas les imports dans un fichier templ) :

<<< @/code/tutorial/step07/views.templ#head

L'en-tête affiche le compte et un bouton **Log out**, ou les liens pour
se connecter et s'inscrire :

<<< @/code/tutorial/step07/views.templ#layout

La liste indique qui a ajouté chaque livre, et un bouton **Delete**
seulement sur vos propres livres :

<<< @/code/tutorial/step07/views.templ#list

À la fin du fichier, les deux formulaires, et une page d'erreur qui
propose de se connecter au visiteur qui ne l'est pas :

<<< @/code/tutorial/step07/views.templ#accounts

<<< @/code/tutorial/step07/views.templ#errors

## Brancher le tout

Dans `main.go`, les sessions vont dans la base, pour qu'un redémarrage
de `tenon dev` vous garde connecté, les pages affichent leurs erreurs
avec `errorPage`, et le nouveau contrôleur est monté :

<<< @/code/tutorial/step07/main.go#routes

::: tip Côté Go
`func(e *web.Error) web.View { return errorPage(e) }` est une fonction
écrite sur place : elle fait de `errorPage`, qui renvoie un composant
templ, le genre de fonction qu'attend `web.ErrorView`.
:::

## Les tests

La page d'accueil demande maintenant un compte : `TestHome`, dans
`main_test.go`, vérifie plutôt la page de connexion, qui est publique :

<<< @/code/tutorial/step07/main_test.go#home

## Essayer

Enregistrez. L'étagère affiche « login required » : inscrivez-vous, et
l'étagère apparaît, avec votre email dans l'en-tête. Ajoutez un livre,
déconnectez-vous, inscrivez-vous avec un autre email : le livre indique
« added by » le premier, sans bouton **Delete**.

Les livres ajoutés avant cette étape n'ont pas de propriétaire
(`added_by` est vide) : personne ne peut donc les supprimer. Pour
repartir d'une étagère vide, arrêtez `tenon dev`, supprimez
`bookshelf.db` et relancez-le : les migrations recréent les tables.

## Code complet de cette étape

::: details users.go
<<< @/code/tutorial/step07/users.go
:::

::: details auth.go
<<< @/code/tutorial/step07/auth.go
:::

::: details books.go
<<< @/code/tutorial/step07/books.go
:::

::: details pages.go
<<< @/code/tutorial/step07/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step07/views.templ
:::

::: details main.go
<<< @/code/tutorial/step07/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step07/main_test.go
:::
