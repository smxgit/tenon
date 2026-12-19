# 10. Les tests, la compilation et le déploiement en conteneur

L'étagère fonctionne. Nous la testons comme le ferait un visiteur, nous
compilons un binaire, puis une image qui tourne dans un conteneur, avec
la configuration de production.

## Un test de tout le parcours

`main_test.go` démarre l'application, comme `go test` le fait pour chaque
test. Ajoutez, à la fin, un test qui s'inscrit, ajoute un livre, et le
retrouve sur l'étagère et dans l'API :

<<< @/code/tutorial/step10/main_test.go#addbook

Le `http.Client` garde le cookie de session dans sa **boîte à cookies**
(*cookie jar*), et suit les redirections comme un navigateur : après
l'inscription, il est sur `/`. Le formulaire du livre contient un champ
de fichier : il est donc envoyé en `multipart/form-data`, comme le fait le
navigateur.

```sh
go test ./...
```

`tenon dev` lance aussi les tests que concerne une modification, après
chaque enregistrement, et la Dev UI affiche leur résultat sur
[http://localhost:8080/_tenon/](http://localhost:8080/_tenon/).

::: tip Côté Go
Un test est une fonction `TestXxx(t *testing.T)` dans un fichier qui se
termine par `_test.go`. `t.Fatalf` l'arrête avec un message, `t.Errorf`
note un échec et continue. `go test ./...` lance les tests de tous les
paquets du module.

Plus dans [Les tests](../go/tests).
:::

## Un binaire

```sh
go tool tenon build
```

écrit un binaire dans `dist/<os>_<arch>/bookshelf` : un seul fichier qui
contient toute l'application, ses pages, sa configuration, ses
migrations, son CSS et htmx. Il tourne sans Go et sans le dossier du
projet.

Créez `tenon.yaml` à la racine du projet, pour dire quoi produire pour la
production :

<<< @/code/tutorial/step10/tenon.yaml

`tenon build` vérifie maintenant la taille du binaire par rapport à
`max-size`.

## Une image

Mettez le projet dans un dépôt Git, faites un commit et posez le tag de la version :

```sh
git init
git add -A
git commit -m "Bookshelf"
git tag v0.1.0
go tool tenon release
```

La version vient du tag : `tenon release` demande donc un commit qui
contient tous les fichiers. Avec un fichier modifié ou pas encore
ajouté, il refuse de compiler. Le `.gitignore` laisse déjà la base et
les fichiers envoyés en dehors.

`tenon release` vérifie le projet (`tenon audit`), compile les binaires
de `targets`, et écrit dans `dist/` une image par plateforme, sous forme
d'archive que `docker` ou `podman` chargent :

```sh
docker load -i dist/bookshelf_0.1.0_image_linux_amd64.tar
# ou : podman load -i dist/bookshelf_0.1.0_image_linux_amd64.tar
```

L'image est `registry.example.com/bookshelf:v0.1.0`. Elle contient le
binaire, tourne sous un utilisateur qui n'est pas root, utilise le profil
`prod`, travaille dans `/data` et écoute sur le port 8080.

## La production

Le profil `prod` (`config/application-prod.yaml`, écrit par `tenon new`)
attend un proxy devant l'application qui s'occupe du HTTPS :
`server.tls.mode: "off"`, et les adresses de ce proxy dans
`server.trusted-proxies`. Pour un TLS géré par l'application elle-même,
voir la référence de la [configuration](../reference/configuration).

L'adresse de la base vient de l'environnement, et non d'un fichier du
projet : `TENON_DATASOURCE_URL`. Les migrations sont une étape à part,
avant le démarrage de l'application : `TENON_MIGRATE=up` les applique et
s'arrête. Avec un volume pour `/data` :

```sh
docker volume create bookshelf
docker run --rm -v bookshelf:/data \
  -e TENON_DATASOURCE_URL=sqlite:bookshelf.db -e TENON_MIGRATE=up \
  registry.example.com/bookshelf:v0.1.0
docker run -d -p 8080:8080 -v bookshelf:/data \
  -e TENON_DATASOURCE_URL=sqlite:bookshelf.db \
  registry.example.com/bookshelf:v0.1.0
```

`podman` accepte les mêmes commandes. Le fichier de la base et les
couvertures (`data/files`) vivent dans le volume : ils survivent au
conteneur. Votre proxy HTTPS envoie ensuite ses requêtes sur le port
8080.

::: tip Et ensuite
Vous avez utilisé l'essentiel de ce que propose Tenon. La référence liste
chaque clé de la [configuration](../reference/configuration), chaque
[module](../reference/modules) et chaque [commande](../reference/cli).
:::

## Code complet de cette étape

::: details main_test.go
<<< @/code/tutorial/step10/main_test.go
:::

::: details tenon.yaml
<<< @/code/tutorial/step10/tenon.yaml
:::
