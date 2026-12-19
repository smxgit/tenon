# La chaîne d'approvisionnement

Qui installe votre application doit pouvoir vérifier que ce qu'il
exécute est bien ce que vous avez publié, construit à partir de vos
sources. Tenon signe les versions, décrit leur contenu, et vérifie les
deux.

## La clé de signature

```sh
go tool tenon keys generate
```

```text
wrote tenon.key (private) and tenon.pub, key fab4d03f6324a37d

Next:
  1. commit tenon.pub, and add to tenon.yaml:
       release: { signing: { public-key: tenon.pub } }
  2. store the content of tenon.key as the RELEASE_SIGNING_KEY secret of your
     CI, for tag pipelines only, and keep a copy offline;
  3. delete tenon.key from this machine.
```

Une signature est une paire : Ed25519 et ML-DSA-65, un algorithme
post-quantique. Les deux doivent être valides : la version reste sûre
si l'un des deux est cassé. `tenon.key` est ajouté au `.gitignore` ;
`tenon.pub`, le **trousseau**, est commité.

`tenon keys rotate` retire les clés de `tenon.pub` et en ajoute une
nouvelle : les versions signées avant restent vérifiables, les
nouvelles utilisent la nouvelle clé. `generate` ne remplace jamais une
clé existante.

## Ce que contient une version

Avec `release.signing` dans `tenon.yaml`, `tenon release` (voir
[Compiler et publier](./build#tenon-release)) ajoute :

| Fichier | |
| --- | --- |
| `SHA256SUMS` | la somme de chaque fichier de la version |
| `SHA256SUMS.sig` | sa signature : une signature couvre tous les fichiers |
| `*.cdx.json`, `*.spdx.json` | les SBOM : chaque module de chaque binaire, avec sa version |
| `*.intoto.json` | la provenance : les fichiers produits, le tag, l'empreinte de `tenon.yaml`, les versions de Go et de Tenon |
| `*_image.sig` | la signature de l'image, poussée à côté d'elle |

`release.signing.sigstore: true` signe aussi avec cosign, pour qui
vérifie avec les outils de Sigstore.

## tenon verify

Sur une version téléchargée :

```sh
tenon verify --key tenon.pub shop-0.1.0/
```

```text
info keyring tenon.pub: keys 761566318bfde2d5
ok   signature of SHA256SUMS (key 761566318bfde2d5)
ok   shop_0.1.0.intoto.json
ok   shop_0.1.0_linux_amd64.tar.gz
…
ok   SBOM shop_0.1.0_linux_amd64.cdx.json: binary in shop_0.1.0_linux_amd64.tar.gz
ok   provenance shop_0.1.0.intoto.json: 9 subjects match SHA256SUMS
verify: 14 checks passed
```

Elle vérifie la signature de `SHA256SUMS`, chaque fichier par rapport à
sa somme, chaque SBOM par rapport au binaire de son archive, et la
provenance par rapport aux sommes.
`--image registry.example.com/shop:v0.1.0` vérifie aussi la signature
de l'image et le SBOM de chaque plateforme par rapport à son binaire.
Le code de sortie n'est pas nul quand une vérification échoue : un
script de déploiement peut s'arrêter là.

Le trousseau doit venir d'un endroit de confiance : votre dépôt, ou une
copie que vous avez gardée. Un `tenon.pub` livré avec la version n'est
jamais pris en compte : qui pourrait modifier la version pourrait aussi
le modifier.

## Avant la version

`tenon audit` (voir [L'audit](./audit)) vérifie les vulnérabilités
connues et les licences des dépendances, et `tenon release` le lance en
premier. Des vulnérabilités se découvrent aussi après une version :
`tenon audit --binary` vérifie un binaire livré avec la base de
vulnérabilités du jour, et les SBOM permettent à tout autre outil d'en
faire autant.
