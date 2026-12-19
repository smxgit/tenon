# 4. Un formulaire, la validation, les erreurs dans la page

Nous ajoutons un formulaire pour poser un livre sur l'étagère. Quand
quelque chose ne va pas, le formulaire revient avec ce qui a été saisi
et un message à côté du champ.

## Ajouter à l'étagère

Dans `books.go`, ajoutez une méthode qui pose un livre sur l'étagère avec
le numéro suivant :

<<< @/code/tutorial/step04/books.go#add

`append` ajoute un élément à la fin d'une slice et renvoie la slice.

## Ce qu'envoie le formulaire

Dans `pages.go`, décrivez ce qu'envoie le formulaire, et ce qui le rend
valide :

<<< @/code/tutorial/step04/pages.go#input

Les tags `form` nomment les champs du formulaire HTML ; `validate:"trim"`
retire les espaces autour du texte avant que votre code ne le voie.
`problems` renvoie une **map** qui associe au nom d'un champ son
problème : une map vide signifie que le formulaire est valide.

::: tip Côté Go
Une **map** associe des clés à des valeurs : `map[string]string{}` est
une map vide de texte vers texte, `p["title"] = "is required"` donne une
valeur, et `problems["title"]` en lit une (un texte vide s'il n'y en a
pas). `len(m)` est son nombre d'entrées.

`utf8.RuneCountInString` compte des caractères, et non des octets : un
« é » est un caractère, mais deux octets.
:::

::: info Pourquoi ne pas valider dans les tags ?
Tenon sait aussi vérifier les champs à partir des tags
(`validate:"required,max=200"`). Il répond alors lui-même à une requête
invalide, par une erreur 422, avant que votre méthode ne s'exécute :
c'est ce qu'il faut pour une API JSON, mais un formulaire doit se
réafficher avec ce qui a été saisi. Le formulaire vérifie donc dans une
méthode à lui.
:::

## Afficher le formulaire et le recevoir

Dans `pages.go`, en dessous, deux méthodes : l'une affiche le formulaire
vide, l'autre le reçoit :

<<< @/code/tutorial/step04/pages.go#form

Quand le formulaire a des problèmes, `Create` le réaffiche avec le statut
422 (la requête a été comprise, mais son contenu n'est pas valide).
Sinon, elle ajoute le livre et répond par `web.Redirect("/")` : le
navigateur revient à la liste. Grâce à cette redirection, recharger la
liste n'envoie pas le formulaire une seconde fois.

## Le HTML du formulaire

Dans `views.templ`, ajoutez le lien dans l'en-tête :

<<< @/code/tutorial/step04/views.templ#layout

et le formulaire à la fin du fichier :

<<< @/code/tutorial/step04/views.templ#form

`value={ in.Title }` remet ce qui a été saisi, et `@problem(…)` affiche le
message d'un champ quand il en a un.

## Essayer

Enregistrez et cliquez sur **Add a book**. Le navigateur vérifie
d'abord, grâce à `required`, `min` et `max` : un titre vide ou une année
comme 1200 affiche son propre message, et le formulaire n'est pas
envoyé. Le serveur vérifie à nouveau, pour les requêtes qui contournent
le navigateur : tapez un titre fait d'espaces, que le navigateur accepte
et que `trim` vide, et le formulaire revient avec « is required », avec
ce que vous avez tapé encore dans les autres champs. Remplissez-le
correctement : vous revenez sur la liste, avec votre livre à la fin.

## Code complet de cette étape

::: details books.go
<<< @/code/tutorial/step04/books.go
:::

::: details pages.go
<<< @/code/tutorial/step04/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step04/views.templ
:::
