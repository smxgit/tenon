# TLS et certificats

Hors du profil `dev`, un serveur Tenon ne démarre pas sans TLS : vous
choisissez d'où vient le certificat avec `server.tls.mode`.

```text
server: server.tls.mode is required: acme (or set server.domains), files, or off behind a TLS-terminating proxy
```

| Mode | Le certificat |
| --- | --- |
| `acme` | obtenu et renouvelé auprès d'une autorité ACME, Let's Encrypt par défaut |
| `files` | des fichiers PEM que vous fournissez, rechargés quand ils changent |
| `local` | émis à la volée par l'autorité locale de `tenon cert install`, pour le développement et les réseaux internes |
| `off` | aucun : un proxy devant termine TLS |

Chaque mode accepte TLS 1.2 et au-delà. Sous `dev` sans mode, le serveur
écoute en HTTP simple, sur une adresse de boucle locale seulement.

## acme

```yaml
server:
  domains: [shop.example.com] # acme becomes the default mode
  tls:
    acme:
      email: ops@example.com
      agree-tos: true
```

| Clé | Par défaut | |
| --- | --- | --- |
| `server.tls.acme.challenge` | `tls-alpn-01` | le port 443 doit atteindre le serveur ; `http-01` demande le port 80 sur `server.http-addr` |
| `server.tls.acme.directory` | `letsencrypt` | `letsencrypt-staging` pour les essais, ou l'URL d'une autre autorité |
| `server.tls.acme.store-dir` | `data/acme` | la clé du compte et les certificats : à partager entre les instances des mêmes domaines |
| `server.tls.acme.ca-file` | | les racines d'une autorité interne |

`server.http-addr: ":80"` ajoute un écouteur HTTP simple qui redirige
vers HTTPS, pour les domaines seulement, et répond aux défis `http-01`.

## files

<<< @/code/examples/production/config/application-prod.yaml#prod{yaml}

Les fichiers sont vérifiés au plus toutes les
`server.tls.reload-interval` (10 s) : renouvelez-les sur place et le
serveur prend le nouveau certificat sans redémarrer.

## local

```sh
go tool tenon cert install
```

crée une autorité de certification locale et l'ajoute au magasin de
confiance du système (Firefox et Java ont le leur : ajoutez-y
`rootCA.pem`). Avec `server.tls.mode: local`, le serveur émet des
certificats à la volée, pour `localhost`, `.test`, `.internal`, `.lan`,
`home.arpa`, les adresses privées, et les domaines donnés avec `-domain`
à la création de l'autorité.

## off, derrière un proxy

Quand un répartiteur de charge ou un proxy inverse termine TLS, le
serveur ne voit l'adresse du client ni si la requête était en HTTPS
qu'à travers les en-têtes du proxy, et il ne doit faire confiance à
personne d'autre. Hors `dev`, `off` demande donc
`server.trusted-proxies` :

```text
server: server.tls.mode off outside the dev profile needs server.trusted-proxies, the address ranges of the proxy that terminates TLS
```

```yaml
server:
  tls:
    mode: "off"
  trusted-proxies: [10.0.0.0/8]
  proxy-headers: x-forwarded # or forwarded (RFC 7239), or none
```

Seuls les proxys de ces plages peuvent poser les en-têtes de transfert,
et seul le format choisi est lu. `server.proxy-protocol: true` attend
plutôt un en-tête PROXY protocol sur chaque connexion.

## HSTS

En TLS, ou derrière un proxy de confiance qui indique que la requête
était en HTTPS, les réponses portent
`Strict-Transport-Security: max-age=31536000` : les navigateurs refusent
alors le HTTP simple vers le site pendant un an. Il n'est jamais envoyé
pour `localhost` ni pour une adresse IP.
`security.hsts.include-subdomains` et `preload` l'étendent ; voir
[Les protections par défaut](./security).
