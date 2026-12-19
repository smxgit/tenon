# Compiler et publier

Une application Tenon se livre en **un seul binaire** : ses fichiers de
configuration, ses templates, ses fichiers statiques et ses migrations
sont embarqués. `tenon build` produit ce binaire ; `tenon release` en
tire tout ce qu'il faut pour une version.

## tenon build

```sh
go tool tenon build
```

```text
dist/darwin_arm64/shop  13.3 MB  (budget 40.0 MB)
```

Le binaire est statique (sans cgo), allégé, et **reproductible** : le
même commit donne les mêmes octets, et chacun peut vérifier qu'un
binaire vient bien de ses sources. `--target linux/arm64` compile pour
une autre plateforme depuis n'importe quelle machine.

## tenon.yaml

`tenon.yaml`, à la racine du module, dit quoi compiler et quoi en faire.
Il est facultatif pour `tenon build`.

```yaml
build:
  max-size: 40MB # tenon build fails above
  targets: [linux/amd64, linux/arm64]
  outputs:
    archives: { formats: [tar.gz] }
    image: { repository: registry.example.com/shop, platforms: [linux/amd64, linux/arm64] }
    deploy: [kustomize, compose, systemd]
release:
  url: https://example.com/shop/releases/{{version}}
  signing:
    public-key: tenon.pub
```

| Clé | |
| --- | --- |
| `build.main` | le paquet main, `.` par défaut |
| `build.targets` | `os/arch[/variant]` : linux, darwin, windows, freebsd… |
| `build.tags`, `build.tzdata` | tags de compilation ; `tzdata: true` embarque la base des fuseaux horaires |
| `outputs.archives` | des archives `tar.gz` et `zip` de chaque binaire |
| `outputs.image` | une image OCI des cibles linux, voir [Les conteneurs](./containers) |
| `outputs.dockerfile` | un Dockerfile, pour qui construit son image lui-même |
| `outputs.packages` | des paquets `deb`, `rpm` et `apk`, avec un service (`service: true`) : systemd, OpenRC pour `apk` |
| `outputs.installers` | des manifestes `homebrew`, `scoop` et `winget` |
| `outputs.deploy` | des fichiers `kustomize`, `helm`, `compose`, `systemd` et `launchd` |
| `release.signing` | la signature de la version, voir [La chaîne d'approvisionnement](./supply-chain) |

## tenon release

Sur une copie propre d'un tag :

```sh
go tool tenon release --key tenon.key
```

`--key` (ou la variable `RELEASE_SIGNING_KEY`) est nécessaire avec
`release.signing`. Elle lance d'abord `tenon audit`, puis écrit dans
`dist/` (ici une exécution avec `--offline`, qui saute les vérifications
réseau de l'audit) :

```text
dist/shop_0.1.0_linux_amd64.tar.gz  5.9 MB
dist/shop_0.1.0_linux_arm64.tar.gz  5.4 MB
dist/shop_0.1.0_image_linux_amd64.tar  6.0 MB
dist/shop_0.1.0_image_linux_arm64.tar  5.5 MB
dist/shop_0.1.0_deploy.tar.gz  2.5 KB
dist/shop_0.1.0_linux_amd64.cdx.json  8.6 KB
dist/shop_0.1.0_linux_amd64.spdx.json  12.1 KB
dist/shop_0.1.0_linux_arm64.cdx.json  8.6 KB
dist/shop_0.1.0_linux_arm64.spdx.json  12.1 KB
dist/shop_0.1.0.intoto.json  2.3 KB
dist/image/
dist/deploy/
dist/SHA256SUMS  964 B
dist/SHA256SUMS.sig  4.6 KB
dist/tenon.pub  2.7 KB
dist/shop_0.1.0_image.sig  4.7 KB
```

- une archive par cible, et les sommes de chaque fichier dans
  `SHA256SUMS` ;
- l'image, en layout OCI dans `dist/image` et en archive `docker load`
  par plateforme ;
- les fichiers de déploiement dans `dist/deploy`, aussi réunis en
  `tar.gz` ;
- un SBOM par cible, CycloneDX et SPDX : les modules exacts du binaire ;
- une provenance (`.intoto.json`) : les fichiers produits, le tag,
  l'empreinte de `tenon.yaml`, et les versions de Go et de Tenon
  utilisées ;
- avec `release.signing`, la signature de `SHA256SUMS` et de l'image.

`--push` pousse l'image vers `outputs.image.repository`, avec le SBOM de
chaque plateforme attaché (identifiants dans `OCI_USERNAME` et
`OCI_PASSWORD`, ou la configuration Docker). Docker n'est nécessaire ni
pour construire l'image ni pour la pousser.

## tenon ci

`tenon ci` est toute la chaîne, la même dans une CI et sur votre
machine : `generate --check`, `go vet`, `go test -race` avec couverture
et rapports JUnit, `tenon audit`, `tenon build` pour chaque cible ; et
sur un tag dans une CI, `tenon release`, l'image poussée et la version
publiée sur GitHub, GitLab ou Forgejo/Gitea.

```sh
go tool tenon ci init --platform <name>
```

écrit le fichier de CI d'une plateforme, qui ne fait que lancer
`go tool tenon ci` : `github`, `gitlab`, `forgejo`, `bitbucket`,
`azure`, `jenkins`, `circleci`, `woodpecker`, ou `shell` pour un simple
script. Seuls GitHub, GitLab et Forgejo/Gitea reçoivent la version
publiée ; ailleurs, elle reste dans `dist/`.
