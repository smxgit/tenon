# Installation

Il vous faut deux choses : **Go** lui-même, et la **commande `tenon`**,
qui crée les applications et les fait tourner pendant que vous
travaillez.

## Installer Go

Tenon demande Go **1.27 ou plus récent**. Téléchargez l'installateur pour
votre système sur [go.dev/dl](https://go.dev/dl/) et suivez les étapes ;
ouvrez ensuite un nouveau terminal et vérifiez :

```sh
go version
```

La commande doit afficher quelque chose comme
`go version go1.27.0 darwin/arm64`.

## Installer la commande tenon

<<< @/code/snippets/install.sh#install

::: info Depuis la v0.8
Ce guide suit la version en développement de Tenon : jusqu'à la sortie de
la v0.8.0, la commande s'installe depuis `main`, comme ci-dessus. Le jour
où la v0.8.0 sortira, cette page indiquera `@latest`.
:::

Vérifiez qu'elle fonctionne :

```sh
tenon version
```

::: tip Côté Go
`go install` télécharge un programme Go, le compile et range l'exécutable
dans le dossier `bin` de votre espace de travail Go (`go env GOPATH`
indique où, en général `~/go`). Si votre terminal répond
`tenon: command not found`, ajoutez ce dossier à votre `PATH` : sous
macOS et Linux, ajoutez `export PATH="$PATH:$(go env GOPATH)/bin"` au
profil de votre shell (`~/.zshrc` ou `~/.bashrc`) et ouvrez un nouveau
terminal.
:::

## Un éditeur

N'importe quel éditeur convient. [Visual Studio Code](https://code.visualstudio.com)
avec l'extension **Go** et l'extension **templ** vous donne la
complétion, les erreurs pendant la frappe et la mise en forme à
l'enregistrement, pour les fichiers Go comme pour les fichiers `.templ`.

Ensuite : [créer votre première application](./quick-start).
