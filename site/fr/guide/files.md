# Les envois et les fichiers

Le module `files` garde les fichiers que les gens envoient et ceux que
votre application fabrique : dans une zone **publique**, servie à tous à
une URL, ou une zone **privée**, envoyée seulement par un handler qui a
vérifié qui demande. Le serveur choisit chaque nom de fichier, lit le
type de chaque fichier dans son contenu, et sert les fichiers de façon à
ce qu'un navigateur ne les exécute jamais.

## Installer le module

<<< @/code/examples/files/main.go#wire

Les fichiers vont dans le dossier `files.dir` (`data/files` par défaut).
Dans un conteneur, montez-y un volume. `files.WithBackend` les garde
ailleurs, comme dans un stockage objet.

## Recevoir un fichier

<<< @/code/examples/files/main.go#upload

Un champ `web.Upload` lit un fichier d'un formulaire
`multipart/form-data`, celui qu'envoie `<form
enctype="multipart/form-data">`. `tenon generate` exige `maxsize`
et `types` dessus, et `max` sur une liste :

| Règle | Vérifie |
| --- | --- |
| `maxsize=2MB` | la plus grande taille acceptée |
| `types=image/png image/jpeg` | les types acceptés, lus dans le contenu |
| `required` | qu'un fichier a été envoyé |
| `max=5` | pour `[]web.Upload`, le nombre de fichiers |

Le type vient des premiers octets du fichier ; le nom ne fait que
distinguer les formats d'une même famille (un `.csv` est du texte, un
`.docx` un zip), et aucun nom ne change du texte en HTML ou en image.
Une page HTML nommée `photo.png` est refusée avec
`422 this type of file is not accepted`, et un fichier trop gros avec
`422 must be at most 2 MB`, ou `413` quand la requête entière dépasse
`maxsize` plus `server.max-body-bytes`. `Upload.Name`, le nom donné par le visiteur,
ne sert qu'à l'affichage.

`Save` garde le fichier sous une nouvelle clé aléatoire, comme
`ab/abq3….png`, et `store.URL(key)` donne son adresse, sous
`files.public-path` (`/files`). Gardez la clé dans votre propre table.

## Comment les fichiers sont servis

Les fichiers publics sont servis par Tenon avec :

| En-tête | Valeur |
| --- | --- |
| `Cache-Control` | `public, max-age=31536000, immutable` : une clé ne change jamais de contenu |
| `Content-Type` | d'après le type gardé |
| `X-Content-Type-Options` | `nosniff` |
| `Content-Security-Policy` | `default-src 'none'; sandbox` (sans `sandbox` pour les PDF, qu'il casse) |
| `Content-Disposition` | `inline` pour les images, l'audio, la vidéo et le PDF, `attachment` pour le reste |

Le stockage refuse les types qu'un navigateur exécuterait, comme HTML et
SVG, avec `files.ErrType`, même quand vous écrivez le fichier vous-même.
Avec un CDN devant, `files.public-url` fait renvoyer à `URL` l'adresse
du CDN.

## Écrire un fichier que fabrique l'application

<<< @/code/examples/files/main.go#write

`Write` garde ce que donne un lecteur, avec le type et le nom affiché
que vous choisissez : un export, une facture, une image redimensionnée.

## Envoyer un fichier privé

Un fichier privé n'a pas d'URL. Un handler vérifie qui demande, puis
renvoie `Download` :

<<< @/code/examples/files/main.go#download

Le propriétaire reçoit le fichier en pièce jointe nommée
`invoice-7.csv`, avec `Cache-Control: private, no-store`. Tout autre
reçoit le même `404` que pour une facture qui n'existe pas : la réponse
ne révèle rien. `files.Inline()` affiche une image ou un PDF dans le
navigateur au lieu de le télécharger. L'envoi d'un fichier peut prendre
`files.download-timeout` (30 minutes), à la place de
`server.write-timeout`, qui couperait un gros téléchargement.

## Les fichiers et les lignes de la base

L'application garde les clés dans ses propres tables. Écrivez d'abord le
fichier, puis la ligne ; si l'enregistrement de la ligne échoue,
supprimez le fichier. Quand vous supprimez la ligne, supprimez le
fichier avec `store.Delete`. Le [tutoriel](../tutorial/08-covers) le
fait pour les couvertures de livres.

## Code complet

::: details main.go
<<< @/code/examples/files/main.go
:::
