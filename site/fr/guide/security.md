# Les protections par défaut

Une application Tenon est protégée avant que vous n'écriviez une ligne de
code de sécurité : chaque réponse porte des en-têtes de sécurité, une
Content Security Policy bloque les scripts injectés, les formulaires
envoyés depuis d'autres sites sont refusés, et la session vit dans un
cookie que les scripts ne peuvent pas lire. Chaque protection est une
valeur de configuration ; en désactiver une s'écrit, à la vue de tous.

## Les en-têtes

Chaque réponse, pages, API et erreurs comprises, porte :

| En-tête | Valeur | Contre |
| --- | --- | --- |
| `Content-Security-Policy` | voir plus bas | les scripts injectés (XSS) |
| `X-Content-Type-Options` | `nosniff` | un fichier lu comme un autre type |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | des URL qui fuient vers d'autres sites |
| `Cross-Origin-Opener-Policy` | `same-origin` | d'autres fenêtres qui atteignent la vôtre |
| `X-Frame-Options` | `DENY` | vos pages encadrées par un autre site (clickjacking) |
| `Strict-Transport-Security` | `max-age=31536000` | un retour au HTTP non chiffré |

`Strict-Transport-Security` n'est envoyé que sur les requêtes HTTPS,
directes ou à travers un [proxy de confiance](../reference/configuration),
et jamais pour `localhost` ou une adresse IP.

## La Content Security Policy

La politique dit au navigateur ce que la page peut charger et exécuter.
Celle de Tenon autorise les scripts, les styles et les images de votre
propre site, et rien d'autre :

<<< @/code/examples/security/config/application.yaml#security{yaml}

htmx, servi par votre site, fonctionne tel quel. Un `<script>` ou un
`<style>` dans la page ne s'exécute que s'il porte le **nonce** de la
réponse, une valeur aléatoire qui change à chaque requête :

<<< @/code/examples/security/views.templ#nonce

Un attaquant qui glisse un `<script>` dans une page ne peut pas deviner
le nonce : le navigateur refuse de l'exécuter. La politique interdit
`eval` : les attributs `hx-on` et les expressions `js:` de htmx ne
s'exécutent pas ; utilisez plutôt un script avec le nonce.

Modifiez `security.csp` pour autoriser davantage, comme des images d'un
CDN (`img-src 'self' https://cdn.example.com`). `security.csp: "off"`
n'envoie aucune politique.

## Les requêtes venues d'autres sites

Une page d'un autre site peut faire envoyer à votre application un
formulaire par le navigateur de votre visiteur, avec ses cookies (CSRF).
Tenon refuse un `POST`, `PUT`, `PATCH` ou `DELETE` que le navigateur
marque comme venant d'une autre origine, un sous-domaine voisin compris
(`Sec-Fetch-Site`, ou `Origin` pour les navigateurs anciens), avec un
403 :

| Requête | Réponse |
| --- | --- |
| un formulaire de vos propres pages | passe |
| un formulaire ou un `fetch` d'un autre site | 403 |
| d'une origine listée dans `security.csrf.trusted-origins` | passe |
| d'un programme, comme `curl`, qui n'envoie aucun des deux en-têtes | passe |

Il n'y a pas de jeton à mettre dans vos formulaires : htmx fonctionne
sans réglage. Un programme n'est pas un navigateur : il n'a pas les
cookies d'un visiteur à détourner, et une API vérifie ses appelants
autrement.

`security.csrf.off: true` désactive la vérification, pour une
application qui a une autre défense.

## Les sessions

Chaque navigateur reçoit une session, gardée sur le serveur ; le
navigateur ne garde que son identifiant aléatoire, dans un cookie :

<<< @/code/examples/security/main.go#session

`security.SetValue` et `security.GetValue` enregistrent et lisent toute
valeur qui s'encode en JSON. Le cookie est :

- `__Host-session`, `Secure` : envoyé en HTTPS seulement, pour votre
  domaine seulement (`session` en HTTP non chiffré, avec le profil
  `dev`) ;
- `HttpOnly` : les scripts ne peuvent pas le lire ;
- `SameSite=Lax` : le navigateur ne l'envoie avec des requêtes venues
  d'autres sites que quand le visiteur suit un lien vers le vôtre.

Une session se termine après `security.session.idle-timeout` (2 heures)
sans requête, et `security.session.absolute-timeout` (7 jours) après son
début. Une réponse qui pose le cookie n'est jamais mise en cache
(`Cache-Control: no-store`).

Les sessions vivent en mémoire par défaut, ce qui convient à une seule
instance. Avec plusieurs instances, ou pour garder les sessions après un
redémarrage, gardez-les dans la base de données :

```go
a.SessionStore(security.NewSQLStore(db))
```

La connexion et la déconnexion sont dans [La connexion](./authentication).

## Désactiver une protection

| Pour | Réglez |
| --- | --- |
| n'envoyer aucune CSP | `security.csp: "off"` |
| accepter les formulaires d'autres sites | `security.csrf.off: true` |
| n'envoyer aucun HSTS | `security.hsts.max-age: 0` |

Chacune est une ligne de `config/application.yaml`, visible en revue et
dans `tenon config`.

## Code complet

::: details main.go
<<< @/code/examples/security/main.go
:::

::: details views.templ
<<< @/code/examples/security/views.templ
:::

::: details config/application.yaml
<<< @/code/examples/security/config/application.yaml
:::
