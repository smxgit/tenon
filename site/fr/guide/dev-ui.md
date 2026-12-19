# La Dev UI

`go tool tenon dev` est la façon de travailler sur une application :

```sh
go tool tenon dev
```

- Elle compile et démarre l'application derrière une adresse stable,
  `http://localhost:8080`, avec le profil `dev` (sauf si
  `TENON_PROFILE` dit autre chose).
- À chaque modification enregistrée, elle lance `tenon generate` (et
  `templ generate` pour un projet templ), recompile, redémarre et
  recharge le navigateur.
- Une erreur de compilation s'affiche dans la page, avec des liens vers
  les lignes.
- Après chaque modification mise en ligne, les tests qu'elle peut
  toucher s'exécutent.

| Option | |
| --- | --- |
| `-addr localhost:3000` | une autre adresse pour le proxy |
| `-tailwind "tailwindcss -i in.css -o static/app.css"` | reconstruire la feuille de style à chaque modification |
| `-no-tests`, `-test-race` | pas de tests après une modification ; tests avec le détecteur de courses |
| `-- KEY=value …` | des variables ajoutées à l'environnement de l'application |

`TENON_EDITOR` règle le lien qui ouvre un fichier à une ligne, comme
`idea://open?file={file}&line={line}` ; VS Code par défaut.

## Les pages

La Dev UI est à `/_tenon/` sur la même adresse. Elle ne répond qu'à
cette machine : les requêtes d'une autre adresse, ou avec un `Host` qui
n'est pas un nom de boucle locale, sont refusées.

| Page | Montre |
| --- | --- |
| Overview | l'application, son profil, l'état de la compilation |
| Routes | chaque route avec sa règle d'accès, son entrée et sa sortie, comme `tenon routes` |
| Configuration | chaque clé, sa valeur (secrets masqués) et son origine, comme `tenon config` |
| Database | les migrations, appliquées ou non, et un bouton qui les applique |
| Modules | les modules installés et ceux qu'on peut ajouter |
| Tests | la dernière exécution, les échecs avec leur sortie, et la couverture ligne par ligne |
| Audit | les résultats de `tenon audit`, lancé à la demande |
| Mail | avec le module `mail`, chaque message envoyé, tel qu'il serait envoyé, et un aperçu de chaque template |
| Jobs | avec le module `jobs`, les tâches par état, à relancer ou annuler, et les planifications, à lancer tout de suite |

## Les tests en continu

Après chaque modification, `tenon dev` exécute les tests des paquets des
fichiers modifiés et de chaque paquet qui les importe, directement ou
non. Une modification d'un fichier de test n'exécute que son paquet ;
une modification de `go.mod` exécute tout. La page Tests montre le
résultat, et son badge reste dans la navigation de chaque page.

Les tests s'exécutent sans les variables que `tenon dev` ne donne qu'à
l'application : ils démarrent l'application eux-mêmes, voir
[Les tests](./testing).
