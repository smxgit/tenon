# La compression et le cache HTTP

Tenon rend les réponses petites et laisse les navigateurs garder ce qui
ne change pas. La compression et le cache des fichiers statiques
marchent sans rien écrire ; deux options de route permettent de garder
ou de revalider une réponse.

## La compression

Chaque réponse texte (HTML, CSS, JavaScript, JSON, XML, SVG…) d'au
moins 1 Kio est compressée en gzip pour les navigateurs qui l'acceptent.
Chacune reçoit `Vary: Accept-Encoding`, pour qu'un cache sépare les
deux versions.

| Clé | Par défaut | |
| --- | --- | --- |
| `server.compression.enabled` | `true` | |
| `server.compression.min-size` | `1024` | le plus petit corps, en octets, qui vaut la peine d'être compressé |

Une requête avec des cookies ou un en-tête `Authorization` n'est
compressée que si le navigateur indique, dans `Sec-Fetch-Site`, que le
site lui-même ou l'utilisateur l'a envoyée. Sinon, un autre site pourrait
mesurer la taille compressée d'une page contenant les secrets de
l'utilisateur et les deviner (l'attaque BREACH). Les navigateurs actuels
envoient cet en-tête : vos propres pages restent compressées.

Un cas reste : une page de votre propre site qui affiche un secret à côté
d'un texte choisi par le visiteur, comme un terme de recherche tiré de
l'URL. Donnez à une telle route `web.NoCompression()`.

Les événements serveur (SSE), les requêtes `HEAD` et `Range` et les
réponses déjà encodées ne sont jamais compressés.

## Les options de route

<<< @/code/examples/httpcache/main.go#wire

| Option | Effet |
| --- | --- |
| `web.CacheControl("public, max-age=60")` | pose `Cache-Control` sur les réponses réussies (2xx et 304) ; les erreurs gardent `no-store` |
| `web.ETag()` | ajoute un `ETag` aux réponses `GET` ; un navigateur qui le renvoie dans `If-None-Match` reçoit `304 Not Modified` sans corps |
| `web.NoCompression()` | jamais compressée |

`CacheControl` et `ETag` s'appliquent à une route ou, donnés à un groupe, à chacune de ses
routes.

### CacheControl

`max-age` est le nombre de secondes pendant lesquelles le navigateur
réutilise la réponse sans demander. `public` permet aussi aux caches
partagés (un CDN, un proxy) de la garder : réservez-le à une réponse
identique pour tout le monde. Pour une réponse qui dépend de
l'utilisateur, écrivez `private, max-age=60`.

### ETag

Avec `web.ETag()`, le navigateur demande à chaque fois, mais tant que la
réponse ne change pas, il reçoit un `304` vide. Un fragment htmx
interrogé toutes les quelques secondes ne coûte alors presque rien. Sans
son propre `Cache-Control`, la route reçoit `no-cache` : garder la
réponse, mais la vérifier avant de s'en servir.

`web.ETag` calcule l'étiquette à partir du corps, qu'il retient, jusqu'à
1 Mio. Il laisse de côté les réponses qui posent un cookie, marquées
`no-store`, plus grandes, ou envoyées en flux.

## Les fichiers statiques

Les fichiers de `static/` sont servis sous `/static` avec une
**empreinte**, une partie du hachage de leur contenu, dans le nom :
`web.Asset(ctx, "app.css")` donne `/static/app.3f2a9c1b7d0e.css`, et
`web.Head()` relie à la page les fichiers `.css` à la racine de
`static/`.

| URL | `Cache-Control` |
| --- | --- |
| nom avec empreinte | `public, max-age=31536000, immutable` : gardé un an, jamais redemandé |
| nom simple `/static/app.css` | `no-cache` |
| une ancienne empreinte | une redirection `307` vers le fichier actuel |

Modifier le fichier change son nom : les navigateurs n'utilisent jamais
une ancienne version, et une page rendue avant un déploiement retrouve
toujours ses fichiers. Reliez toujours les fichiers statiques avec
`web.Asset`.

## Code complet

::: details main.go
<<< @/code/examples/httpcache/main.go
:::
