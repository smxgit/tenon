# Le cache en mémoire

`cache.Cache` garde des valeurs en mémoire : une réponse lente (l'API
d'une autre entreprise, une requête lourde) est calculée une fois et
réutilisée. Il est typé, fait expirer ses entrées, borne sa taille, et
fait un seul appel par clé, quel que soit le nombre de requêtes qui la
demandent en même temps.

## Un cache devant un appel lent

<<< @/code/examples/cache/main.go#rates

`cache.New[K, V]` prend le type des clés et celui des valeurs : ici, une
devise et son taux. `Get` renvoie la valeur de la clé ; en cas d'absence,
il appelle la fonction, garde ce qu'elle renvoie, et le renvoie.

<<< @/code/examples/cache/main.go#wire

## Ce que le cache garantit

- **Un appel par clé.** Vingt requêtes pour `USD` au même instant font
  un seul appel au fournisseur ; les dix-neuf autres attendent sa
  réponse.
- **Les erreurs ne sont pas gardées.** Un appel qui échoue répond à
  toutes les requêtes qui l'attendaient, et la requête suivante
  redemande.
- **Les entrées expirent.** Une entrée disparaît `TTL` après avoir été
  gardée ; un `TTL` nul la garde jusqu'à ce qu'elle soit évincée.
- **La taille est bornée.** Au-delà de `MaxEntries`, l'entrée utilisée
  il y a le plus longtemps s'en va.
- **Une requête qui abandonne n'attend pas.** Chaque appelant cesse
  d'attendre quand son propre contexte se termine ; l'appel lui-même est
  annulé dès que plus personne ne l'attend.

`Set` garde une valeur, `Delete` retire une clé (après une modification
que vous connaissez), `Clear` retire tout.

## Un cache par instance

Le cache vit dans la mémoire d'une instance. Avec plusieurs instances,
chacune a le sien, et une modification faite par l'une n'est vue par les
autres qu'à l'expiration de leur entrée. Gardez le `TTL` aussi court que
la donnée peut être périmée : une minute pour des taux de change, des
secondes pour un niveau de stock, jamais pour une permission.

`tenon add --info cache` affiche l'exemple du module.

## Code complet

::: details main.go
<<< @/code/examples/cache/main.go
:::
