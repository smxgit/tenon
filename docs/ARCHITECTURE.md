# Tenon — framework web Go : architecture

5 décembre 2026

## Vision et principes

Tenon est un framework web Go pour des applications HTML (templ + htmx + Tailwind) et des API JSON, qui tourne partout : binaire seul sur un serveur, conteneur, Kubernetes, derrière un proxy ou exposé directement sur Internet. Son cœur n'importe que la bibliothèque standard de Go 1.27, et il fait au build ce que Spring fait au démarrage. Le chemin de module est provisoire.

Sept principes guident chaque décision :

1. **Un cœur sans dépendance.** Le `go.mod` du module principal n'a aucun `require`, et la CI le vérifie. Les dépendances (drivers SQL, templ, x/crypto) vivent dans des starters optionnels, chacun dans son propre module.
2. **Neutre vis-à-vis de l'environnement.** Le framework ne suppose ni proxy, ni cloud, ni orchestrateur, ni forge, ni plateforme de CI, ni système d'exploitation. Chaque intégration est optionnelle et interchangeable.
3. **Pas de réflexion sur le chemin chaud.** Ce qui dépend des types est résolu à la compilation (génériques) ou au build (génération de code). La réflexion reste tolérée au démarrage seulement.
4. **Sécurisé par défaut.** Chaque protection est active sans configuration, HTTPS compris. La désactiver demande une ligne explicite, visible en revue de code.
5. **Explicite plutôt que magique.** On lit `main.go` et on suit toute l'application. Le code généré est versionné, lisible et facultatif.
6. **Toujours un `http.Handler`.** Tout middleware ou outil compatible `net/http` fonctionne sans adaptateur.
7. **Mesuré, pas supposé.** Des benchmarks en CI comparent Tenon à `net/http` nu et suivent la taille du binaire. Objectif : moins de 5 % de surcoût par requête.

Ce que Tenon refuse : l'injection de dépendances par réflexion, les ORM, les annotations lues à l'exécution et toute configuration conditionnelle silencieuse.

## Ce qu'on reprend aux autres frameworks

Tenon ne copie aucun framework. Il reprend une idée précise à chacun et la traduit dans les idiomes de Go.

| Framework ou outil | Idée reprise | Traduction dans Tenon |
| --- | --- | --- |
| Quarkus (Java) | Traitement au build, `quarkus dev`, Dev UI, tests continus | Génération de code avec `go/ast`, `tenon dev`, page `/_tenon`, tests relancés à chaque sauvegarde |
| Spring Boot (Java) | Starters, `application.yaml`, profils, Actuator | Starters en modules Go séparés, configuration typée par profil, port de management |
| Axum (Rust) | Handlers = fonctions typées, extracteurs | `func(ctx, In) (Out, error)` avec méthodes génériques |
| FastAPI (Python) | Validation et OpenAPI déduites des types | Validateurs et spec OpenAPI 3.1 générés depuis les types `In`/`Out` |
| Phoenix (Elixir) | Générateurs, contextes métier | `tenon gen resource`, découpage controller / service / store |
| Rails / Laravel | Conventions, migrations versionnées | Arborescence fixe, migrations SQL embarquées |
| NestJS (TS) | Modules avec cycle de vie | Interface `Module` avec `Start` / `Stop` ordonnés |
| ASP.NET Core (C#) | Pipeline de middlewares, Data Protection | Chaînage `http.Handler`, trousseau de clés avec rotation |
| Django (Python) | Sécurité active par défaut | CSRF, en-têtes, refus par défaut sans configuration |
| Caddy (Go) | HTTPS automatique par défaut | Client ACME intégré, renouvellement sans outil externe |
| GoReleaser (Go) | Matrice de build et release déclarées dans un fichier | Section `build` de `tenon.yaml`, `tenon release` |
| ko (Go) | Images OCI construites sans Docker | `tenon build --image`, image multi-architecture poussée vers n'importe quel registre |

## Architecture du dépôt

Un seul dépôt, plusieurs modules Go : le cœur ne dépend que de la stdlib, et chaque starter qui a besoin d'une bibliothèque externe a son propre `go.mod`. Un projet qui n'importe pas le starter PostgreSQL ne télécharge jamais pgx.

```
tenon/
├── go.mod              module principal, aucun require
├── app/                cycle de vie, modules, arrêt propre
├── config/             sources, profils, binding typé, secrets
├── web/                routeur, groupes Page et API, handlers typés, htmx
├── server/             HTTP/1.1 et HTTP/2, TLS, ACME, proxys de confiance
├── security/           sessions, CSRF, en-têtes, rate limit, OIDC, passkeys, clés
├── data/               transactions et migrations sur database/sql
├── jobs/               tâches de fond et planification
├── mail/               envoi SMTP et gabarits d'e-mails
├── cache/              cache mémoire, ETag, en-têtes de cache
├── observe/            slog, métriques, santé, pprof
├── devmode/            proxy et rechargement (build tag tenondev)
├── internal/           tout ce qui n'est pas une API publique
├── cmd/tenon/        la CLI : dev, build, audit, release
├── starters/           un go.mod chacun
│   ├── pg/ mysql/ sqlite/      drivers SQL
│   ├── templ/                  moteur de vues
│   ├── argon2/                 golang.org/x/crypto
│   ├── redis/ s3/              sessions, cache, fichiers
│   ├── otel/                   OpenTelemetry
│   └── http3/                  HTTP/3 en attendant la stdlib
├── examples/
└── docs/adr/           décisions d'architecture
```

Deux règles tiennent l'ensemble :

- Le cœur définit des interfaces (`data.DB`, `web.View`, `security.PasswordHasher`). Les starters les implémentent, jamais l'inverse.
- Une tâche CI échoue si `go list -m all` sur le module principal renvoie autre chose que lui-même.

La dépendance à templ ou pgx devient ainsi un choix du projet, pas du framework. Pour ne dépendre de personne, un projet peut aussi faire `go mod vendor` et miroiter les starters sur sa propre forge.

> Schéma « architecture · cœur, starters, dépendances » : voir le document en ligne.

La flèche horizontale indique que les starters implémentent les interfaces du cœur. Seuls les starters choisis par le projet tirent une dépendance externe.

## Cycle de vie et starters

L'injection de dépendances est un simple appel de fonction dans `main`. Un starter est une fonction qui lit sa section de configuration, construit son composant et l'inscrit dans le cycle de vie.

```go
func main() {
    tenon.Run(func(a *tenon.App) error {
        db := pg.Module(a)                    // lit "datasource", ouvre le pool, ajoute un health check
        users := user.NewService(db)          // injection = appel de fonction
        a.Use(security.Sessions(db))          // sessions stockées en base
        user.Routes(a, user.NewController(users))
        return nil
    })
}
```

Un composant peut implémenter trois interfaces facultatives : `Starter` (`Start(ctx) error`), `Stopper` (`Stop(ctx) error`) et `HealthChecker`. Le cycle est toujours le même :

1. Charger et valider la configuration du profil actif.
2. Exécuter la fonction de câblage ; toute erreur arrête le démarrage avec un message clair.
3. Appeler les `Start` dans l'ordre d'inscription.
4. Servir les requêtes et passer `/readyz` au vert.
5. Sur SIGTERM : `/readyz` passe au rouge, les requêtes en cours se terminent, puis les `Stop` s'exécutent dans l'ordre inverse.

L'auto-configuration de Spring devient un choix explicite. Un starter appelé sans sa configuration fait échouer le démarrage au lieu de se désactiver en silence.

Pour partager un composant entre starters sans tout passer en paramètre, un registre typé sert au démarrage seulement, grâce aux méthodes génériques de Go 1.27 : `a.Provide(db)` puis `a.Need[*pg.Pool]()`. Aucune requête HTTP ne le consulte.

## Couche web : Controller et RestController

Le routeur enveloppe `http.ServeMux` (motifs `GET /users/{id}` depuis Go 1.22) et ajoute des groupes avec leurs middlewares. Il existe deux sortes de groupes, équivalents des deux stéréotypes de Spring :

| Groupe | Équivalent Spring | Sortie | Erreurs |
| --- | --- | --- | --- |
| `a.Pages("/")` | `@Controller` | `web.View` (templ ou `html/template`), page complète ou fragment htmx | Page ou fragment d'erreur |
| `a.API("/api")` | `@RestController` | JSON via `encoding/json/v2` | `application/problem+json` (RFC 9457) |

Moteur de vues : templ par défaut, via le starter `templ` qu'ajoute `tenon new`. `html/template` reste disponible pour un projet qui veut zéro dépendance.

Les handlers sont des fonctions typées. Go 1.27 autorise les méthodes génériques, ce qui permet d'écrire l'enregistrement directement sur le groupe :

```go
// Dans le framework
func (g *APIGroup) GET[In any, PIn interface{ *In; Binder }, Out any](
    pattern string, h func(context.Context, In) (Out, error), opts ...RouteOption)

// Dans l'application : In et Out sont inférés depuis users.Get
type GetUser struct {
    ID     uuid.UUID `path:"id"`
    Expand bool      `query:"expand"`
}

api := a.API("/api/users", security.RequireRole("admin"))
api.GET("/{id}", users.Get)   // func(ctx, GetUser) (UserDTO, error)
```

La contrainte `Binder` est implémentée par du code généré (section suivante) : lire `path`, `query`, formulaire ou JSON ne coûte aucune réflexion. Limite à connaître : une méthode générique ne peut pas implémenter une interface. Les contrôleurs restent donc des types concrets, enregistrés par une fonction.

Spécificités htmx intégrées aux groupes Page :

- Page complète ou fragment selon l'en-tête `HX-Request`, avec `Vary: HX-Request` pour ne pas polluer les caches.
- Helpers `web.Redirect` (`HX-Redirect` ou 303), `web.Trigger`, `web.Retarget` et rendus hors bande (`hx-swap-oob`).
- htmx embarqué avec `embed`, servi avec un hash dans l'URL et un cache d'un an.

Les erreurs passent toutes par un point unique. Une erreur métier (`web.NotFound`, `web.Invalid(fields)`) part au client ; toute autre erreur est journalisée avec l'identifiant de requête et le client reçoit un message générique.

## Génération au build

Go n'a pas d'annotations : Tenon lit des directives en commentaire avec `go/ast` et `go/types` (stdlib) et génère du Go ordinaire. C'est l'approche de Quarkus : le travail que Spring fait au démarrage par réflexion est fait une fois, au build.

```go
//tenon:controller /users
type UserController struct{ svc *UserService }

//tenon:get /{id}
func (c *UserController) Show(ctx context.Context, in ShowUser) (web.View, error) { ... }

//tenon:post / role=admin
func (c *UserController) Create(ctx context.Context, in CreateUser) (web.View, error) { ... }

type CreateUser struct {
    Email string `form:"email" validate:"required,email,max=254"`
    Name  string `form:"name"  validate:"required,max=120"`
}
```

`tenon generate` (ou `go generate`) produit un fichier `zz_tenon_gen.go` par package :

- l'enregistrement des routes, avec leur règle d'accès ;
- une méthode `Bind` par type d'entrée (chemin, query, formulaire, JSON) ;
- une méthode `Validate` par type, issue des tags `validate` ;
- la spec OpenAPI 3.1 des groupes API ;
- la table des routes affichée par `tenon routes` et la Dev UI.

Le code généré est commité et relu comme le reste. Tout reste faisable à la main sans génération : c'est du sucre, pas une obligation. En mode dev, la génération se relance à chaque sauvegarde.

## Configuration et secrets

La configuration fusionne plusieurs sources dans un ordre fixe, comme Spring Boot. Le profil actif vient de `TENON_PROFILE` (par exemple `dev,local`).

1. Valeurs par défaut déclarées dans le code
2. `application.yaml`
3. `application-{profil}.yaml`
4. `.env`, puis `.env.{profil}` (chargés seulement si le profil `dev` est actif, sauf option contraire)
5. Variables d'environnement : `TENON_DATASOURCE_URL` devient `datasource.url`
6. Fichiers de secrets montés (`/run/secrets/...`, volumes de Secret Kubernetes)
7. Options de ligne de commande

La dernière source gagne. Les valeurs acceptent l'interpolation `${VAR:defaut}`.

```go
type DataSource struct {
    URL      config.Secret[string] `cfg:"url" validate:"required"`
    MaxConns int                   `cfg:"max-conns" default:"10"`
}

ds := config.Bind[DataSource](a.Config(), "datasource")
```

`config.Secret[T]` s'affiche `******` dans les logs, `fmt` et `slog`. Une clé inconnue ou mal typée arrête le démarrage avec le nom du fichier qui l'a fournie. `tenon config --profile prod` affiche la configuration résolue, avec la source de chaque clé et les secrets masqués.

**YAML sans dépendance.** La stdlib n'a pas de parseur YAML. Tenon en embarque un pour un sous-ensemble strict : objets, listes, scalaires, commentaires. Pas d'ancres, de tags ni de multi-documents. Le parseur est petit et testé par fuzzing. `application.json` est lu en plus via `encoding/json/v2`.

**Secrets.** Tenon ne dépend d'aucun gestionnaire de secrets. Il lit ce que l'environnement lui donne, quelle que soit la plateforme :

- Variables d'environnement, injectées par l'orchestrateur ou par n'importe quel outil (fnox, Doppler, 1Password CLI, Vault Agent, SOPS).
- Fichiers montés : Docker et Compose (`/run/secrets`), volumes de Secret Kubernetes, credentials systemd (`$CREDENTIALS_DIRECTORY`).
- Fournisseurs distants (Vault, AWS Secrets Manager, GCP Secret Manager, Azure Key Vault) via des starters qui implémentent `config.Source`.
- En dev, `tenon dev` peut lancer l'application à travers une commande configurable, par exemple `dev.wrap: [fnox, exec, --]`.

## Sécurité

Toute route refuse l'accès par défaut. Chacune doit déclarer `Public()` ou une règle d'accès, sinon la génération échoue.

| Menace | Protection active par défaut | S'appuie sur |
| --- | --- | --- |
| Vol de mot de passe en base | argon2id via le starter `argon2` ; sinon PBKDF2-SHA256 à 600 000 itérations. Format PHC, rehachage au login si les paramètres ont changé | `golang.org/x/crypto/argon2`, `crypto/pbkdf2` |
| Vol ou fixation de session | Sessions côté serveur. Jeton de 256 bits, seul son SHA-256 est stocké. Cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`. Nouveau jeton au login, expirations d'inactivité et absolue | `crypto/rand`, `crypto/sha256` |
| CSRF | Vérification `Sec-Fetch-Site` / `Origin`, compatible htmx sans jeton | `http.CrossOriginProtection` |
| Force brute, énumération | Limite par IP et par compte avec délai croissant. Même temps de réponse que le compte existe ou non | `crypto/subtle` |
| XSS | Échappement automatique des templates, CSP avec nonce, htmx configuré sans `eval` | templ / `html/template` |
| Clickjacking, MIME sniffing | `frame-ancestors 'none'`, `X-Content-Type-Options`, `Referrer-Policy` | middleware d'en-têtes |
| Slowloris, requêtes géantes | `ReadHeaderTimeout` et autres délais, taille de corps limitée, nombre de valeurs d'en-tête plafonné | `http.Server`, `MaxBytesReader`, `MaxHeaderValueCount` |
| Traversée de répertoires | Tout accès fichier issu d'une entrée utilisateur passe par une racine confinée | `os.Root` |
| Usurpation d'IP | `X-Forwarded-For` lu seulement si la requête vient d'une plage d'adresses déclarée de confiance. Formats lus : Forwarded (RFC 7239), X-Forwarded-\*, PROXY protocol v1 et v2 | configuration `server.trusted-proxies` |
| Deuxième facteur | TOTP (RFC 6238) ; passkeys WebAuthn, avec décodeur CBOR et vérification des attestations écrits en stdlib | `crypto/hmac` |

**Le post-quantique, là où il sert vraiment.** La menace quantique touche la cryptographie asymétrique. Le symétrique (AES-256-GCM, HMAC-SHA256) reste sûr. Tenon l'applique donc à trois endroits :

- **TLS.** Go négocie déjà des échanges de clés hybrides post-quantiques par défaut, et refuse en dessous de TLS 1.2 depuis Go 1.27. Si un proxy ou un load balancer termine le TLS devant l'application, c'est sa configuration qui compte pour le trafic public.
- **Signatures entre services.** Jetons de service, webhooks signés, fichiers de licence : `security/sign` utilise ML-DSA-65 (`crypto/mldsa`, Go 1.27), en hybride avec Ed25519 pendant la transition.
- **Chiffrement vers une clé publique.** Exports chiffrés et données destinées à un autre service : HPKE avec KEM hybride ML-KEM (`crypto/hpke`, Go 1.26).

Les sessions utilisent des jetons opaques aléatoires, pas des signatures : elles ne sont pas concernées. Les clés applicatives vivent dans un trousseau avec rotation, comme Data Protection d'ASP.NET. Chaque chiffré porte l'identifiant de sa clé.

## HTTPS et réseau

Tenon sert du HTTPS lui-même, sans proxy ni outil externe. Passer derrière un proxy reste possible, mais c'est un mode parmi d'autres.

| Mode TLS | Pour quel cas | Comportement |
| --- | --- | --- |
| `acme` | Application exposée directement sur Internet | Certificats obtenus et renouvelés automatiquement auprès de Let's Encrypt, ZeroSSL ou toute CA ACME, y compris interne |
| `files` | Certificats fournis par l'entreprise ou par un outil comme cert-manager | Fichiers rechargés à chaud dès qu'ils changent, sans redémarrage |
| `local` | Développement, réseau interne | `tenon cert install` crée une CA locale et l'ajoute au magasin de confiance de l'OS, comme mkcert |
| `off` | Un proxy ou un load balancer termine le TLS | Exige la déclaration des proxys de confiance |

Le mode `acme` est choisi par défaut en prod dès que `server.domains` est renseigné. Le TLS mutuel entre services s'active en plus de n'importe quel mode (`server.tls.client-auth`).

**Client ACME intégré, en stdlib.** Il implémente la RFC 8555 avec des comptes signés en ECDSA P-256 :

- **Défis.** HTTP-01 et TLS-ALPN-01, qui fonctionne même quand seul le port 443 est ouvert. DNS-01 pour les wildcards, via une interface `acme.DNSProvider` implémentée dès la v1 pour Cloudflare, OVHcloud, AWS Route 53 et RFC 2136 (DNS dynamique signé TSIG). Ces fournisseurs ne demandent que des appels HTTP ou le protocole DNS : ils sont écrits en stdlib, chacun dans son package, lié seulement s'il est importé.
- **Renouvellement.** Suivi des recommandations de la CA via ARI (ACME Renewal Information) et choix du profil de certificat. Les durées raccourcissent : Let's Encrypt passera à 64 jours en février 2027, puis à 45 jours en février 2028 ([annonce](https://letsencrypt.org/ca/upcoming-features/)).
- **Plusieurs instances.** Certificats et clés dans un `Store` partagé (disque chiffré par défaut, SQL ou Redis), avec un verrou pour qu'une seule instance contacte la CA.
- **Surveillance.** Métrique de date d'expiration, et `/readyz` en alerte si un certificat n'a pas été renouvelé à temps.
- **Tests.** CA de staging en dev et en CI pour ne jamais consommer les quotas de production.

**Serveur HTTP.**

- HTTP/1.1 et HTTP/2 par défaut. Le port 80 redirige vers HTTPS et sert les défis HTTP-01. HSTS est envoyé une fois le premier certificat obtenu ; le preload reste un choix explicite.
- TLS 1.2 minimum, 1.3 recommandé. Échange de clés hybride post-quantique par défaut, hérité de Go.
- HTTP/3 : `net/http` prépare un point d'accroche que l'implémentation de `golang.org/x/net` viendra remplir ([source](https://go.googlesource.com/go/+/master/src/net/http/http3.go)). En attendant, le starter `http3` s'appuie sur quic-go dès la v1 ; il sera remplacé par la stdlib sans changer l'API de Tenon.
- Écoute sur TCP, socket Unix ou socket transmise par systemd (activation par socket), avec PROXY protocol en option.
- Ports 80 et 443 sans root : capacité `CAP_NET_BIND_SERVICE`, activation par socket, ou ports 8080/8443 derrière une redirection.

## Données

Le cœur fournit les mécanismes sur `database/sql`, et les starters `pg`, `mysql` et `sqlite` apportent les drivers. Pas d'ORM : ni relations, ni chargement paresseux, ni suivi des modifications, ni langage de requête. Le SQL s'écrit à la main, avec `?` pour toutes les bases, ou il est généré par `tenon generate` :

- **Repositories générés.** Une interface marquée `//tenon:repository table` reçoit une implémentation en Go lisible et commitée, comme Spring Data mais sans proxy ni réflexion. `data.CRUD[T, ID]` apporte les opérations de base ; le nom des méthodes décrit les requêtes (`FindByStatusAndDueBefore`, `CountBy…`, `OrderBy…`, pagination avec `data.Page`) ; `//tenon:query` donne le SQL des autres. Une structure correspond à une table ; colonnes `pk`, `created`, `updated` et `version` (verrou optimiste). Voir l'ADR 0012.

- **Transactions.** `db.Tx(ctx, func(ctx context.Context) error)` valide ou annule selon l'erreur, et rejoue en cas de conflit de sérialisation ou d'interblocage. La transaction voyage dans le contexte : les requêtes et les repositories appelés avec ce contexte en font partie.
- **Migrations.** Fichiers `0001_init.up.sql` / `.down.sql` embarqués avec `embed`, suivis dans une table `tenon_migrations`. Un verrou propre à chaque base (verrou consultatif PostgreSQL, `GET_LOCK` MySQL, transaction exclusive SQLite) empêche deux instances de migrer en même temps.
- **Exécution des migrations.** `tenon migrate up` en commande séparée, ou au démarrage si `data.migrate-on-start` est activé. La commande s'intègre à tout déploiement : Job ou initContainer Kubernetes, service ponctuel Compose, `ExecStartPre` systemd.
- **Identifiants.** UUID v7 avec le nouveau package `uuid` de Go 1.27 : triables dans le temps, donc efficaces dans les index.
- **Starters SQL.** Pool configuré depuis `datasource.*`, health check, métriques du pool, fermeture propre. Le starter `sqlite` utilise un driver en Go pur pour garder `CGO_ENABLED=0` et la compilation croisée.

Les sessions, le cache et les compteurs de rate limit passent par une interface `Store` : mémoire pour une seule instance, base SQL ou Redis (starter) dès qu'il y en a plusieurs.

## Fonctionnalités transverses

Le cœur couvre les besoins courants d'une application web. Un starter n'intervient que s'il faut une bibliothèque externe ou un service tiers.

| Besoin | Dans le cœur (stdlib) | Via un starter |
| --- | --- | --- |
| Authentification | Login par mot de passe, sessions, TOTP, passkeys, client OIDC (vérification des JWT avec `crypto`) | argon2id |
| Autorisation | Rôles, permissions, règles par route, refus par défaut | — |
| Tâches de fond | File de jobs persistée en SQL, planificateur type cron, reprises avec délai croissant | File Redis |
| E-mails | Client SMTP avec STARTTLS, gabarits HTML et texte, aperçu dans la Dev UI | API d'envoi (SES, Postmark…) |
| Fichiers envoyés | Stockage local confiné (`os.Root`), taille limitée, détection du type réel | S3 et compatibles |
| Temps réel | Server-Sent Events, compatibles avec l'extension SSE de htmx | WebSocket |
| Cache | Cache mémoire, ETag, `Cache-Control`, assets nommés par leur hash | Redis |
| Compression | gzip à la volée, assets précompressés au build | brotli, zstd |
| Internationalisation | Catalogues de messages, négociation `Accept-Language`, pluriels | — |
| API | OpenAPI 3.1, pagination, versionnement, erreurs `problem+json` | — |
| Feature flags | Drapeaux dans la configuration, rechargés à chaud | Fournisseur OpenFeature |
| Appels HTTP sortants | Client avec délais par défaut, reprises sur requêtes idempotentes, propagation de trace | — |
| Tests | Helpers `httptest`, base de test jetable par test, fixtures, `testing/synctest` | — |

## Mode dev : tenon dev

Go ne remplace pas du code à chaud comme la JVM. `tenon dev` recompile et redémarre, ce qui reste rapide grâce au cache de compilation, et cache le redémarrage derrière un proxy fixe.

> Schéma « tenon dev · du fichier sauvegardé au navigateur » : voir le document en ligne.

Une erreur de compilation n'interrompt pas la session : l'ancienne instance continue de servir jusqu'au prochain build réussi.

- **Surveillance.** Scrutation des fichiers avec `filepath.WalkDir` et les dates de modification, puis regroupement des changements proches. La stdlib n'a pas de watcher natif, et fsnotify serait une dépendance.
- **Action selon le fichier.** `.templ` : `templ generate`. `.go` : `tenon generate` puis `go build`. Classes Tailwind ou CSS : binaire Tailwind seul. Fichiers statiques : aucun build.
- **Proxy stable.** Le navigateur parle à `:8080`. L'application tourne sur un port aléatoire et le proxy (`httputil.ReverseProxy` avec `Rewrite`) bascule sur la nouvelle instance quand elle répond.
- **Rechargement du navigateur.** Un petit script SSE, injecté seulement en dev, recharge la page. Si seul le CSS a changé, il remplace la feuille de style sans recharger.
- **Page d'erreur.** Une erreur de compilation s'affiche dans le navigateur avec le fichier et la ligne, comme la page d'erreur de Quarkus.
- **Dev UI.** `/_tenon` liste les routes et leurs règles d'accès, la configuration résolue avec ses sources, les migrations et les modules démarrés.
- **Tests continus.** Après chaque build réussi, `go test` sur les packages modifiés ; le résultat apparaît dans la console et la Dev UI.

Tout ce code est sous le build tag `tenondev`. Une tâche CI vérifie qu'aucun symbole de `devmode` n'est présent dans le binaire de prod.

## Observabilité

Les endpoints techniques tournent sur un port de management séparé, à ne pas exposer publiquement, comme l'Actuator de Spring.

- **Logs.** `slog` en JSON avec identifiant de requête et contexte de trace W3C (`traceparent`). `slog.NewMultiHandler` (Go 1.26) envoie vers plusieurs sorties.
- **Santé.** `/livez` et `/readyz` agrègent les `HealthChecker` des modules.
- **Métriques.** `/metrics` au format texte Prometheus, écrit sans bibliothèque. OpenTelemetry passe par le starter `otel`.
- **Profilage.** `/debug/pprof`, avec le profil `goroutineleak` disponible par défaut depuis Go 1.27.
- **Arrêt propre.** SIGTERM, `/readyz` passe à 503, attente de drainage configurable, `Server.Shutdown`, puis arrêt des modules en ordre inverse.

## Build minimal

`tenon build` produit par défaut le binaire le plus petit possible, statique et reproductible. Il équivaut à :

```
CGO_ENABLED=0 go build -trimpath -buildvcs=true \
  -ldflags="-s -w -X main.version=$VERSION" ./cmd/app
```

Les leviers, du plus au moins efficace :

- **Ne lier que ce qui est importé.** Chaque fonctionnalité du cœur est un package distinct, et Go ne lie que les packages importés. Une application sans jobs ni e-mails ne paie ni l'un ni l'autre. Le mode dev est exclu par build tag.
- **Préserver l'élimination du code mort.** Le linker retire les méthodes inutilisées, sauf si du code appelle des méthodes par un nom calculé à l'exécution (`reflect.Value.MethodByName`, appels de méthodes dans `html/template`). Le cœur s'interdit ces appels et `tenon doctor` signale ceux de l'application. C'est aussi un argument pour templ, compilé en Go.
- **Retirer symboles et infos de débogage** (`-s -w`). L'audit de vulnérabilités tourne avant cette étape (section suivante), car il a besoin des symboles.
- **Assets allégés.** CSS Tailwind purgé et minifié, fichiers statiques précompressés, le tout embarqué avec `embed`.
- **Budget de taille.** `build.max-size` dans `tenon.yaml` fait échouer le build en cas de dépassement. `tenon build --size-report` affiche le poids par package.

Options désactivées par défaut : compression UPX (démarrage plus lent, mémoire accrue, faux positifs d'antivirus), niveaux de microarchitecture `GOAMD64=v3` / `GOARM64` (plus rapide, moins portable) et optimisation guidée par profil (`default.pgo`, plus rapide mais légèrement plus gros).

## Cibles et distribution

`tenon release` construit toutes les cibles déclarées dans la section `build` d'`tenon.yaml`, en parallèle. Sans cgo, la compilation croisée vers n'importe quel OS et architecture est immédiate.

```yaml
build:
  main: ./cmd/app
  max-size: 25MB
  targets: [linux/amd64, linux/arm64, linux/arm/v7, darwin/arm64,
            darwin/amd64, windows/amd64, windows/arm64, freebsd/amd64]
  outputs:
    archives:   { formats: [tar.gz, zip] }
    image:      { repository: registry.example.com/acme/app,
                  base: scratch, platforms: [linux/amd64, linux/arm64] }
    packages:   { formats: [deb, rpm, apk], service: true }
    installers: [homebrew, scoop, winget]
    deploy:     [kustomize, helm, compose, systemd, launchd]
  sign: true
```

| Sortie | Contenu | Outil externe requis |
| --- | --- | --- |
| Archives | Binaire par OS et architecture, `tar.gz` ou `zip`, fichier `SHA256SUMS` | Aucun |
| Image OCI | Image multi-architecture : binaire, certificats racine, fuseaux horaires, utilisateur non-root. Poussée vers n'importe quel registre via l'API OCI Distribution, ou exportée en archive pour `docker load` / `podman load` | Aucun |
| Dockerfile | Optionnel, pour les équipes qui gardent leur propre chaîne de build | Docker, Podman ou Buildah |
| Paquets deb, rpm, apk | Binaire, unité systemd ou script OpenRC, utilisateur système, configuration dans `/etc` | Aucun |
| Homebrew, Scoop, winget | Manifestes générés, publiés via l'API de la forge ou commités à la main | Aucun |
| Kubernetes | Base Kustomize avec overlays et chart Helm : Deployment, Service, Ingress ou Gateway API, sondes, `securityContext` durci, PodDisruptionBudget, HPA, Job de migration | Aucun |
| Docker Compose | Application et base de données optionnelle | Aucun |
| systemd, launchd | Unité durcie (`DynamicUser`, `ProtectSystem=strict`, `NoNewPrivileges`), activation par socket ; plist macOS | Aucun |
| Service Windows | Enregistrement natif auprès du gestionnaire de services | Starter `winsvc` (`golang.org/x/sys`) |

L'image et le binaire suivent les conventions des plateformes managées (variable `PORT`, logs sur la sortie standard, arrêt sur SIGTERM). Ils tournent donc tels quels sur toute plateforme qui accepte un conteneur ou un exécutable.

Les builds sont reproductibles : `-trimpath`, horodatages fixés par `SOURCE_DATE_EPOCH` dans les archives, paquets et images. Deux machines produisent les mêmes octets à partir du même commit.

## Sûreté du code et chaîne d'approvisionnement

`tenon audit` tourne avant chaque build de release et en CI. Par défaut, il bloque dès qu'une fonction vulnérable est réellement appelée par l'application ; une vulnérabilité présente mais jamais atteinte produit un avertissement.

| Contrôle | Comment | Bloquant par défaut |
| --- | --- | --- |
| Analyse de base | `go vet`, `go mod verify`, build en `-mod=readonly` | Oui |
| Règles de sécurité Tenon | Analyseurs écrits avec `go/ast` et `go/types` : SQL construit par concaténation, `InsecureSkipVerify`, `math/rand` pour des jetons, HTML brut issu d'une entrée, route sans règle d'accès, serveur sans délais, appel de méthode par nom calculé | Oui, sauf exception annotée dans le code |
| CVE des modules Go et de la toolchain | govulncheck, l'outil de l'équipe Go, lancé par `go run` à version figée : il n'entre pas dans le `go.mod` du projet | Si le code vulnérable est atteint |
| CVE des assets front | htmx et autres fichiers vendus, déclarés dans `assets.lock`, comparés à la base OSV | Oui |
| Secrets commités | Recherche de clés et jetons connus dans le dépôt et dans l'image | Oui |
| Licences | Licence de chaque dépendance, liste d'exclusion configurable | Si la liste est définie |
| Configuration de prod | `tenon doctor --profile prod` : TLS actif, cookies sécurisés, débogage coupé, pprof absent du port public | Oui |

govulncheck peut produire du texte, du JSON, du SARIF ou de l'OpenVEX ([doc](https://go.googlesource.com/vuln/+/v1.7.0/cmd/govulncheck/doc.go)). Le SARIF s'affiche dans l'onglet sécurité de la plupart des forges. Une base de vulnérabilités en miroir local permet l'audit hors ligne.

L'analyse par symboles a besoin d'un binaire non dépouillé. Tenon lance donc l'audit sur les sources, puis extrait un petit résumé du binaire avant le `-s -w` (mode `extract` de govulncheck) pour pouvoir réauditer une version déjà livrée.

**Après le build :**

- **SBOM** CycloneDX et SPDX générés depuis `debug/buildinfo`, donc depuis les versions exactes liées dans le binaire. Joints aux archives et attachés à l'image OCI.
- **Provenance** au format in-toto / SLSA : commit, toolchain, commande de build.
- **Signatures** des sommes de contrôle et de l'image, avec une clé Ed25519 ou ML-DSA ; `tenon verify` les contrôle. Si cosign est installé, les signatures Sigstore sans clé sont aussi possibles.
- **Surveillance continue.** Une tâche planifiée réaudite chaque jour les versions publiées, car une CVE peut sortir après la release.

```yaml
audit:
  vulns:    { fail-on: reachable }   # reachable | any | never
  licenses: { deny: [AGPL-3.0] }
  secrets:  true
```

## CI agnostique

Toute la logique vit dans la CLI, pas dans la CI. `tenon ci` exécute les mêmes étapes sur un poste de développeur et sur n'importe quelle plateforme. Le fichier de CI n'est qu'une coquille de quelques lignes.

1. `tenon generate --check` : le code généré est à jour.
2. `go vet` et règles Tenon.
3. Tests avec détecteur de courses et couverture.
4. `tenon audit`.
5. `tenon build` pour chaque cible, avec contrôle du budget de taille.
6. Sur un tag : `tenon release`, signatures, SBOM, publication.

`tenon ci init --platform <nom>` génère la coquille, avec le cache Go (`GOCACHE`, `GOMODCACHE`) configuré à la manière de chaque plateforme :

| Plateforme | Fichier généré |
| --- | --- |
| GitHub Actions | `.github/workflows/tenon.yml` |
| GitLab CI | `.gitlab-ci.yml` |
| Bitbucket Pipelines | `bitbucket-pipelines.yml` |
| Forgejo / Gitea Actions | `.forgejo/workflows/tenon.yml` |
| Azure Pipelines | `azure-pipelines.yml` |
| Jenkins | `Jenkinsfile` |
| CircleCI | `.circleci/config.yml` |
| Woodpecker | `.woodpecker.yml` |
| Autre | Script shell `ci.sh` appelant `tenon ci` |

La CLI lit les variables propres à chaque plateforme (branche, tag, commit) et les ramène à un seul modèle. Les rapports sortent dans des formats que toutes savent afficher : JUnit XML pour les tests, Cobertura pour la couverture, SARIF pour la sécurité. La publication passe par le registre OCI pour les images, et par l'API de release de la forge (GitHub, GitLab, Gitea / Forgejo, Bitbucket) pour les fichiers. Sans forge reconnue, tout reste dans `dist/`.

## CLI tenon

La CLI est écrite en stdlib et déclarée dans chaque projet avec la directive `tool` du `go.mod` (Go 1.24). Chaque projet fige ainsi sa version, et `go tool tenon` fonctionne sans installation globale.

| Commande | Rôle |
| --- | --- |
| `tenon new app --with pg,templ,auth` | Squelette : code, `tenon.yaml`, configuration par profil, CI de la plateforme choisie |
| `tenon dev` | Mode dev avec rechargement, Dev UI et tests continus |
| `tenon generate` | Génération des routes, binders, validateurs et spec OpenAPI |
| `tenon gen resource Article title:string body:text` | Migration pour chaque base, entité et repository, API JSON, pages et tests, comme Phoenix ou Rails |
| `tenon routes` | Table des routes avec méthode, motif et règle d'accès |
| `tenon config --profile prod` | Configuration résolue, source de chaque clé, secrets masqués |
| `tenon migrate up` / `down` / `status` | Gestion des migrations |
| `tenon cert install` | CA locale de développement, ajoutée au magasin de confiance de l'OS |
| `tenon audit` | Analyse statique, CVE, secrets, licences, configuration de prod |
| `tenon build` | Binaire minimal pour la plateforme courante, `--target` pour une autre, `--image` pour l'image OCI |
| `tenon release` | Toutes les cibles d'`tenon.yaml` : archives, image, paquets, installeurs, manifestes, SBOM, signatures |
| `tenon verify` | Contrôle des signatures, sommes et SBOM d'une release |
| `tenon ci` / `tenon ci init` | Pipeline complet en local ou en CI ; génération du fichier de CI |
| `tenon doctor` | Version de Go, appels qui désactivent l'élimination du code mort, réglages de sécurité |

## Rendre le framework partageable

Pour qu'une équipe l'adopte, le framework doit être prévisible : versions claires, API stable, sécurité documentée.

- **Licence.** Apache-2.0, dont la clause sur les brevets rassure les services juridiques.
- **Versions.** SemVer, en v0 tant que l'API bouge. Chaque module a ses tags (`v0.3.0`, `starters/pg/v0.3.0`).
- **Version de Go.** Minimum Go 1.27 pour les méthodes génériques, puis les deux dernières versions, comme la politique de Go.
- **API stable.** Tout ce qui n'est pas public va dans `internal/`. `apidiff` en CI signale les ruptures.
- **Qualité.**
  - Matrice de CI sur Linux, macOS et Windows, en amd64 et arm64.
  - Tests avec `testing/synctest` et `httptest.NewTestServer` (Go 1.27), détecteur de courses.
  - Fuzzing des parseurs : YAML, binders, cookies, en-têtes, réponses ACME.
  - Benchmarks `B.Loop` comparés à `net/http` nu, taille du binaire suivie à chaque version.
- **Sécurité du projet.** `SECURITY.md` avec une adresse de signalement. Le framework s'applique à lui-même `tenon audit` et `tenon release` : SBOM, provenance et signatures.
- **Contributions.** Guide de contribution, DCO, décision d'architecture écrite pour chaque choix structurant.
- **Documentation.** Exemples godoc exécutables, dossier `examples/` couvrant chaque mode de déploiement, décisions dans `docs/adr/`.

## Feuille de route

Chaque étape doit servir de vraies applications avant de passer à la suivante. La v1.0 arrive quand plusieurs applications tournent en production chez des utilisateurs différents, sur des environnements différents.

1. **v0.1 Noyau.** Cycle de vie, configuration (env, `.env`, YAML), groupes Page et API, handlers typés, erreurs, slog, santé. *Passage :* une app CRUD tourne en binaire seul, en conteneur et sur Kubernetes. *Fait (v0.1.0).*
2. **v0.2 Mode dev.** Watcher, proxy, rechargement, page d'erreur, `tenon new`. *Passage :* moins d'une seconde entre la sauvegarde et la page à jour sur un projet type. *Fait (v0.2.0).*
   - **Refonte de l'API (ADR 0006).** Avant la v0.3, pour que l'application ne contienne que du métier : routes en chemin complet avec HTML ou JSON déduit du type de sortie, contrôleurs par directives `//tenon:` et `a.Mount`, entrées décrites par tags avec `Bind` et `Validate` générés par `tenon generate`, règle d'accès par défaut `a.Access`, `web.Head`, `tenon.Embed`, favicon. Les groupes Page et API disparaissent. *Fait.*
3. **v0.3 Sécurité et HTTPS.** Sessions, login, passkeys, CSRF, en-têtes, rate limit, refus par défaut, client ACME. *Passage :* certificat obtenu et renouvelé seul contre une CA de staging (Pebble en local, Let's Encrypt staging en option) ; scan OWASP ZAP sans alerte haute. *Fait :* en-têtes, CSRF, proxys de confiance, mots de passe, sessions, login, rate limit et TOTP (ADR 0007) ; passkeys, client ACME, modes serveur et TLS local (ADR 0008). Certificat obtenu puis renouvelé seul contre Pebble ; scan ZAP de l'exemple sans alerte haute ni moyenne. Restent pour plus tard : verrou multi-instances et chiffrement du stockage ACME, DNS-01, EAB.
4. **v0.4 Génération.** OpenAPI, `tenon routes`, générateurs restants. Directives, binders et validation sont arrivés avec la refonte de l'API. *Passage :* zéro réflexion par requête, vérifié par benchmark. *Fait :* codecs JSON générés et zéro réflexion par requête, vérifiée par profil et benchmark (ADR 0009) ; schémas JSON générés, document OpenAPI 3.1 servi sur le port de management, mode inspection et commandes `tenon routes`, `tenon openapi`, `tenon config` (ADR 0010).
5. **v0.5 Données.** Migrations, transactions, starters SQL, `tenon gen resource`. *Passage :* la même app passe ses tests sur PostgreSQL, MySQL et SQLite.
6. **v0.6 Build et distribution.** Build minimal, cibles, image OCI, paquets, installeurs, manifestes. *Passage :* une release complète publiée depuis trois plateformes de CI différentes.
7. **v0.7 Audit et chaîne d'approvisionnement.** `tenon audit`, SBOM, provenance, signatures. *Passage :* une release vérifiable de bout en bout avec `tenon verify`.
8. **v0.8 Dev UI, tests continus, fonctionnalités transverses.** *Passage :* utilisé au quotidien par plusieurs équipes pendant un mois.

## Décisions prises

| Sujet | Décision |
| --- | --- |
| Moteur de vues | templ par défaut ; `html/template` possible sans dépendance |
| Format de configuration | YAML strict maison, plus JSON |
| Licence | Apache-2.0 |
| Client ACME | Dans le cœur, en stdlib |
| Fournisseurs DNS-01 en v1 | Cloudflare, OVHcloud, AWS Route 53, RFC 2136 |
| HTTP/3 | Starter quic-go dès la v1, remplacé par la stdlib quand elle sera prête |
| Passkeys | Dans le cœur, en stdlib |
| CVE au build | Bloquant si le code vulnérable est atteint, avertissement sinon |
| Images conteneur | Image OCI construite sans Docker ; Dockerfile en option |
| Formats de distribution v1 | Archives, deb / rpm / apk, Homebrew / Scoop / winget, Kustomize et Helm |
| Nom du framework | Tenon (projet et documentation en anglais) |

## Points ouverts

- [ ] Chemin de module de Tenon (un domaine dédié garantit un chemin d'import stable)
- [x] Moteur de vues par défaut du groupe Page : templ (rapide, typé, une dépendance) ou `html/template` (zéro dépendance)
- [x] Sous-ensemble YAML maison, ou TOML / JSON seulement
- [x] Licence : Apache-2.0 ou MIT
- [x] Passkeys (WebAuthn) : à écrire en stdlib ou starter dédié
- [x] HTTP/3 : starter quic-go dès maintenant, ou attendre l'implémentation officielle de Go
- [x] Fournisseurs DNS couverts dès la v1 pour le défi ACME DNS-01

## Sources

- [Notes de version Go 1.27](https://go.dev/doc/go1.27) : méthodes génériques, `encoding/json/v2`, `crypto/mldsa`, TLS 1.2 minimum
- [Annonce de Go 1.27](https://go.dev/blog/go1.27) : package `uuid`
- [Notes de version Go 1.26](https://go.dev/doc/go1.26) : `crypto/hpke`, échanges hybrides ML-KEM par défaut, `slog.NewMultiHandler`
- [Package crypto/mldsa](https://pkg.go.dev/crypto/mldsa)
- [Point d'accroche HTTP/3 dans net/http](https://go.googlesource.com/go/+/master/src/net/http/http3.go)
- [Let's Encrypt : évolutions à venir](https://letsencrypt.org/ca/upcoming-features/) et [réduction à 45 jours](https://letsencrypt.org/2025/12/02/from-90-to-45)
- [Documentation de govulncheck](https://go.googlesource.com/vuln/+/v1.7.0/cmd/govulncheck/doc.go)
- [fnox](https://fnox.jdx.dev/guide/what-is-fnox.html)
