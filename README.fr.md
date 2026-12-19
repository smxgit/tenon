# Tenon

[English](README.md) · **Français** ·
**[Documentation](https://smxgit.github.io/tenon/fr/)**

Tenon est un framework web Go pour des applications HTML (htmx,
`html/template` ou templ) et des API JSON. Son cœur n'importe que la
bibliothèque standard de Go, et il fonctionne de la même façon en binaire
seul, en conteneur ou sur Kubernetes, derrière un proxy ou exposé
directement sur Internet.

> **État :** avant la 1.0, l'API évolue encore. v0.5.1 est taguée ; la
> v0.6 (build et distribution) est en cours. Voir la
> [feuille de route](#feuille-de-route).

## Principes

- **Aucune dépendance dans le cœur.** Le `go.mod` racine n'a aucun
  `require`. Tout ce qui a besoin d'une bibliothèque (drivers SQL, templ,
  x/crypto) est un starter dans `starters/`, avec son propre module.
- **Câblage explicite.** `main` se lit de haut en bas : pas d'injection de
  dépendances, pas d'annotations lues à l'exécution. Le code généré est du
  Go ordinaire, versionné et lisible.
- **Pas de réflexion sur le chemin des requêtes.** Les types passent par
  les génériques et par `tenon generate` ; la réflexion ne sert qu'au
  démarrage.
- **Sécurisé par défaut.** Désactiver une protection est une valeur de
  configuration visible.
- **Toujours un `http.Handler`.** Tout middleware `net/http` fonctionne
  tel quel.
- **Neutre vis-à-vis de l'environnement.** Aucun proxy, cloud,
  orchestrateur ni système d'exploitation n'est supposé.

## Prérequis

Go 1.27 ou plus récent.

## Aperçu

Une application entière tient dans une fonction `wire`. Les contrôleurs
déclarent leurs routes à côté de leurs méthodes ; le type de sortie
décide entre HTML et JSON.

```go
func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

func wire(a *tenon.App) error {
	a.Access(security.LoggedIn()) // deny by default
	db := a.Database(pg.Driver())  // from datasource.url, health-checked
	a.Migrations(migrations)       // embedded 0001_notes.up.sql...
	a.Mount(&NoteAPI{notes: NewNoteRepo(db)})
	return nil
}

// Note is a row of table notes, and the JSON of the API.
type Note struct {
	ID        uuid.UUID `json:"id" db:",pk"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at" db:",created"`
}

// NoteRepo is implemented by tenon generate, queries included.
//
//tenon:repository notes
type NoteRepo interface {
	data.CRUD[Note, uuid.UUID]
	FindByTitleContainingIgnoreCase(ctx context.Context, s string) ([]Note, error)
}

// NoteAPI is the JSON controller.
//
//tenon:controller /api/notes
type NoteAPI struct{ notes NoteRepo }

// NoteID is filled from the path by the generated Bind method.
type NoteID struct {
	ID uuid.UUID `path:"id"`
}

// Get returns one note.
//
//tenon:get /{id}
func (c *NoteAPI) Get(ctx context.Context, in NoteID) (Note, error) {
	return c.notes.FindByID(ctx, in.ID)
}
```

`tenon generate` écrit les méthodes `Bind` et `Validate` des structures
d'entrée à partir de leurs tags (`path`, `query`, `form`, `header`,
`cookie`, `json`, `default`, `validate`), les codecs JSON des types que
renvoient les handlers avec leurs schémas JSON, et l'implémentation des
interfaces de repository, SQL compris, dans `zz_tenon_gen.go` : aucune
réflexion ne s'exécute par requête. Le
document OpenAPI 3.1 des routes JSON est assemblé au démarrage et servi
sur `/openapi.json` du port de management.

`tenon routes`, `tenon openapi` et `tenon config` exécutent le câblage de
l'application en mode inspection (rien ne démarre, rien n'écoute) et
affichent ses routes avec leur règle d'accès et leurs types, son document
OpenAPI, ou sa configuration résolue avec la source de chaque valeur.

## Premiers pas

```sh
go install github.com/smxgit/tenon/cmd/tenon@latest
tenon new app myapp           # --with templ pour des vues templ
cd myapp && tenon dev         # recompile, relance et recharge le navigateur à chaque sauvegarde
```

Avec une base de données, `tenon gen resource` écrit la migration d'une
table, son entité, son repository, son API JSON, ses pages HTML et ses
tests, puis affiche la ligne qui les monte :

```sh
tenon new app blog --db sqlite   # ou pg, mysql
cd blog
go tool tenon gen resource Post title:string body:text published:bool due:time:null
# ajoutez mountPosts(a, db) à wire dans main.go
```

Ou lancez l'exemple depuis un clone de ce dépôt :

```sh
TENON_PROFILE=dev go run ./examples/crud
# http://localhost:8080 (application)
# http://localhost:9090/readyz et /openapi.json (management)
```

## Ce qui est fourni

| Domaine | Packages | Rôle |
| --- | --- | --- |
| Cycle de vie | `tenon`, `app` | Démarrage et arrêt ordonnés, arrêt propre avec délai de drainage, signaux |
| Configuration | `config` | YAML, `.env`, environnement, fichiers de secrets, options ; profils ; `Bind` typé ; `Secret[T]` jamais affiché ; clés inconnues refusées |
| HTTP | `web` | Handlers typés `func(ctx, In) (Out, error)`, contrôleurs, codecs JSON générés (aucune réflexion par requête), vues HTML et fragments htmx, erreurs RFC 9457, htmx embarqué |
| Sécurité | `security` | CSP avec nonces et en-têtes usuels, CSRF (`http.CrossOriginProtection`), sessions, connexion par mot de passe (PBKDF2, starter argon2), TOTP, passkeys (WebAuthn), limitation des tentatives, règles d'accès |
| Serveur | `server`, `acme` | Délais, proxys de confiance et protocole PROXY, TLS depuis des fichiers, une CA ACME (Let's Encrypt, TLS-ALPN-01 ou HTTP-01, renouvellement ARI) ou une CA locale |
| Données | `data`, `starters/pg`, `starters/mysql`, `starters/sqlite` | SQL sur `database/sql` avec `?` partout, repositories générés (requêtes déduites du nom des méthodes, `//tenon:query`, pagination, verrou optimiste), transactions portées par le contexte avec rejeu, migrations embarquées avec empreintes et verrou, sessions en SQL, cache en mémoire (`cache`) |
| Observabilité | `observe` | Logs `slog` JSON avec identifiants de requête et de trace, `/livez`, `/readyz` et `/openapi.json` sur un port de management séparé |
| Outils | `cmd/tenon` | `new`, `add`, `dev`, `build`, `release`, `generate`, `gen resource`, `routes`, `openapi`, `config`, `migrate`, `cert`, `audit`, `doctor`, `keys`, `verify`, `ci`, `version` |

### Compression

Les pages, fragments htmx, JSON et autres réponses texte d'au moins
1 Kio sont compressés en gzip, sans rien câbler. Une requête avec des
cookies (ou une authentification HTTP) n'est compressée que si le navigateur indique, dans
`Sec-Fetch-Site`, que le site lui-même ou l'utilisateur l'a envoyée :
une page d'un autre site ne peut alors jamais mesurer la taille
compressée d'une réponse qui contient les secrets de l'utilisateur
(l'attaque BREACH). Les flux, les requêtes `Range` et les réponses déjà
encodées ne sont pas touchés. `web.NoCompression()` exclut une route ou
un groupe, pour une page qui affiche un secret à côté d'un texte qu'un
attaquant pourrait choisir ; les clés sont `server.compression.enabled` et
`server.compression.min-size` (ADR 0024).

### Cache HTTP

`web.ETag()` sur une route ou un groupe marque chaque réponse 200 d'une
empreinte de son corps ; quand le navigateur redemande avec cette
empreinte et que rien n'a changé, il reçoit un 304 vide. Un fragment htmx
interrogé toutes les quelques secondes ne coûte alors presque rien à
envoyer. `web.CacheControl("max-age=60")` fixe la politique de cache
d'une route. Une réponse qui pose un cookie n'est jamais marquée.

Pour économiser le travail derrière une réponse, le package `cache` garde
des valeurs en mémoire, avec expiration et un nombre maximal d'entrées ;
les absences simultanées sur une clé partagent un seul chargement :

```go
products := cache.New[int, Product](cache.Options{TTL: time.Minute, MaxEntries: 10000})
p, err := products.Get(ctx, id, func(ctx context.Context) (Product, error) {
	return repo.Find(ctx, id)
})
```

Chaque instance de l'application a son propre cache : gardez le TTL aussi
court que les données peuvent être périmées (ADR 0025).

### Envoi de fichiers

Un champ fichier se déclare comme les autres champs d'entrée :

```go
type AvatarInput struct {
	Avatar  web.Upload   `file:"avatar" validate:"required,maxsize=5MB,types=image/png image/jpeg image/webp"`
	Caption string       `form:"caption" validate:"max=200"`
	Scans   []web.Upload `file:"scans" validate:"max=5,maxsize=20MB,types=application/pdf"`
}
```

`maxsize` et `types` sont obligatoires sur chaque champ fichier, et `max`
sur une liste : `tenon generate` refuse un champ qui ne les a pas. Le type
est détecté d'après le contenu, jamais d'après le nom. Le `Content-Type`
et l'extension envoyés par le client servent seulement à distinguer un
CSV d'un autre texte, ou un .docx d'un autre zip. HTML, XML et SVG sont
toujours refusés. La limite de corps de la route devient la taille de ses
fichiers plus `server.max-body-bytes`, les autres routes gardent 1 Mio,
et `web.MaxBody(n)` la fixe à la main. Les routes d'envoi disposent de
`server.upload-timeout` (5 minutes) pour lire la requête. Un `web.Upload`
donne `Name` (nettoyé, pour l'affichage seulement), `Size`, `Type` et
`Open()`.

### Fichiers

`tenon add files` installe le module `files`. Il range les fichiers dans
deux zones sous `files.dir` (`data/files`) : `files.Public`, servie sous
`files.public-path` (`/files`), et `files.Private`, qui n'a pas d'URL.

```go
store := a.Need[*files.Store]()

f, err := store.Save(ctx, in.Avatar, files.Public) // files.ErrType pour HTML, SVG…
url := store.URL(f.Key)                            // gardez f.Key dans votre table

// Un fichier privé, une fois que le handler a vérifié qui le demande :
return store.Download(ctx, files.Private, inv.Key, files.As(inv.Name))
```

Le serveur choisit les clés et détecte à nouveau le type d'après le
contenu. `Write` range un fichier produit par l'application, `Open` en
lit un, `Delete` en supprime un. Les fichiers publics sont mis en cache un
an, les privés jamais. Les deux sont envoyés avec des en-têtes qui
empêchent le navigateur de les exécuter. Si l'enregistrement de la ligne
qui garde une clé échoue, supprimez le fichier ; supprimez un fichier
remplacé après le commit (`db.AfterCommit`). `files.public-url` fait
pointer `URL` vers un CDN. `tenon add` ajoute `/data/files/` au
`.gitignore`, et `tenon dev` ne redémarre pas quand l'application y
écrit. Un lien htmx « boosté » vers un fichier est redirigé pour que le
navigateur le charge lui-même, et `files.download-timeout` (30 minutes)
remplace `server.write-timeout` pendant l'envoi d'un fichier. Dans un
conteneur, montez un volume sur `files.dir`. `files.WithBackend` range les
fichiers ailleurs, par exemple sur S3.

### Temps réel

`tenon add sse` installe le module `sse` : des Server-Sent Events, avec
l'extension `hx-sse` de htmx embarquée et liée par `web.Head()`. Un flux
est une route de page avec sa propre règle d'accès ; son handler choisit
les canaux, jamais le navigateur :

```go
hub := a.Need[*sse.Hub]()
a.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) {
	u, _ := security.CurrentUser(ctx)
	return hub.Subscribe(ctx, "orders", sse.Topic("user", u.ID))
}, security.LoggedIn())

hub.Publish(ctx, "orders", sse.Signal("orders-changed"))            // la page recharge une partie
hub.Publish(ctx, sse.Topic("user", id), sse.HTML(views.Notice(n))) // htmx insère le fragment
```

```html
<div hx-sse:connect="/events" hx-target="#notices" hx-swap="afterbegin"></div>
<section hx-get="/orders/list" hx-trigger="orders-changed from:body">…</section>
```

Le signal est le choix le plus sûr : chaque page recharge avec les droits
de son utilisateur. Un fragment est rendu une fois et envoyé à tous les
abonnés de son canal ; un contenu propre à un utilisateur passe donc par
un canal à lui (`sse.Topic` transforme n'importe quel identifiant, même
un e-mail, en canal valide). Un flux se
ferme après `sse.max-age` (5 minutes) et le navigateur se reconnecte en
repassant par la règle d'accès : une déconnexion arrête donc les
événements. Un signal déjà en attente pour un client n'est pas mis deux fois en file,
et un client trop lent à lire est déconnecté puis se reconnecte : une
page qui ne doit manquer aucun changement recharge aussi à la reconnexion
(`hx-trigger="orders-changed from:body, htmx:sse:after:connection from:body"`) ;
`sse.max-streams` (10 000) borne les flux d'une instance ; l'arrêt les
ferme aussitôt.

Seul, le hub n'atteint que les navigateurs connectés à l'instance qui
publie, et dans une transaction on publie après le commit
(`db.AfterCommit(ctx, func() { hub.Publish(…) })`). Avec plusieurs
instances, `tenon add sse-relay` ajoute `a.Install(sse.Relay(db))` et sa
migration : chaque événement devient une ligne de `tenon_events`, écrite
dans la transaction du contexte (une annulation n'envoie rien, un commit
l'envoie), et chaque instance lit les lignes des autres toutes les
`sse.poll-interval` (1 s). Les lignes sont supprimées après
`sse.retention` (1 minute) ; une instance qui démarre ne rejoue pas les
anciens événements. Une transaction validée jusqu'à 30 secondes après
une plus récente (et avant 10 000 événements plus récents) voit quand même
ses événements livrés.

### Dev UI

Pendant que `tenon dev` tourne, `http://localhost:8080/_tenon/` montre
l'application en cours : ses routes, sa configuration avec l'origine de
chaque valeur (secrets masqués), ses migrations avec un bouton qui applique
celles en attente, ses tests, ses modules et leurs clés, et l'audit.

Après chaque modification mise en ligne, `tenon dev` lance les tests des
paquets qu'elle peut toucher (tous au démarrage et avec Run all), et montre
le résultat dans la console, la barre du haut et la page Tests : chaque
paquet avec sa couverture, jusqu'aux lignes qu'aucun test n'exécute, et
chaque échec avec sa sortie et un lien qui ouvre le fichier à la ligne.
`TENON_EDITOR` règle ce lien, une URL avec `{file}` et `{line}` (par
exemple `idea://open?file={file}&line={line}` ; VS Code par défaut).
`--test-race` ajoute le détecteur de courses, `--no-tests` coupe les tests. La barre du haut
indique si la dernière compilation a réussi. Quand l'application ne
compile pas, les pages gardent leurs dernières données.

La Dev UI ne répond qu'à cette machine, et seulement aux requêtes pour
`localhost` (ou `127.0.0.1`, `[::1]`) avec le port du proxy ; ses boutons
exigent le jeton de la page. Elle vit dans du code compilé avec le tag
`tenondev`, que seul `tenon dev` utilise : `tenon build` et
`tenon release` refusent un binaire qui le contient.

### Modules

Chaque fonctionnalité s'active par une ligne explicite dans la fonction
de câblage, et `tenon add` l'écrit : `tenon add --list` montre le
catalogue (bases de données, sécurité, web, exploitation),
`tenon add --info sqlite` ce que fait un module, ses clés de
configuration avec leurs valeurs par défaut et un exemple, et
`tenon add sqlite` montre le diff (ligne de câblage, imports, fichiers
embarqués, clés commentées dans `config/application.yaml`), demande
confirmation, lance `go get` pour un starter et écrit les fichiers. Pour
retirer un module, supprimez sa ligne : l'application refuse alors les
clés restantes, et `tenon doctor` indique à quel module elles
appartiennent. Un module à vous implémente `tenon.Module` et s'installe
avec `a.Install(m)`.

### Mail

`tenon add mail` installe le module `mail` avec un template d'exemple.
L'application envoie ensuite en un appel :

```go
mailer := a.Need[*mail.Mailer]() // dans la fonction de câblage
err := mailer.Send(ctx, mail.Message{
	To:       []string{user.Email},
	Template: "welcome", // mail/welcome.html
	Data:     map[string]any{"Name": user.Name, "ConfirmURL": url},
})
```

Un template est `mail/<nom>.html`. Il définit `subject` et `content`, mis
en page avec des blocs que les clients mail affichent, par exemple
`{{template "button" args "Label" "Confirmer" "URL" .URL}}`. Les blocs sont
header, paragraph, button, image, divider, columns et footer, colorés par
`mail.theme.*`. `mail/<nom>.txt` donne la partie texte, sinon dérivée du
HTML. Un message peut aussi porter directement `Subject`, `HTML` ou
`Text`, et des pièces jointes.

Le mailer envoie par SMTP, configuré sous `mail.smtp` : STARTTLS par
défaut, sans jamais retomber en clair, TLS direct, ou `none`, que seul le
profil `dev` accepte. L'expéditeur est `mail.from`. Sous `tenon dev`,
avec le profil `dev`, rien ne part : chaque message apparaît en direct dans la page Mail de la
Dev UI, avec son HTML en largeur bureau et téléphone, sa partie texte,
ses en-têtes et ses pièces jointes. La boîte survit aux redémarrages de
l'application. La même page prévisualise chaque template avec
`mail/<nom>.sample.json`. Pour vérifier la vraie livraison en
préproduction, pointez `mail.smtp` vers Mailpit ou tout serveur SMTP.

### Jobs

`tenon add jobs` installe le module `jobs` après la base de données et
crée sa migration pour les trois dialectes. Un job est une fonction
typée, définie au câblage et mise en file de n'importe où :

```go
q := a.Need[*jobs.Queue]()
welcome := jobs.Define(q, "welcome", func(ctx context.Context, in WelcomeArgs) error {
	return mailer.Send(ctx, mail.Message{To: []string{in.Email}, Template: "welcome"})
}, jobs.OnQueue("mail"))
jobs.Schedule(q, "purge-sessions", "0 3 * * *", purgeSessions)

// Dans un handler, dans db.Tx : le job est validé ou annulé avec le reste.
err := welcome.Enqueue(ctx, WelcomeArgs{Email: user.Email}, jobs.Unique(user.ID))
```

Les jobs vivent dans la table `tenon_jobs` de la base de l'application :
rien d'autre à déployer. Plusieurs instances partagent la file, chaque
job est pris par une seule. `jobs.In`, `jobs.At` et `jobs.Unique`
retardent ou dédoublonnent un job ; `tenon generate` encode les
arguments sans réflexion. Un job en échec est relancé avec un délai
croissant (15 s, doublé, jusqu'à 6 h, `jobs.backoff.*`), jusqu'à
`jobs.max-attempts` ; il renvoie `jobs.Cancel(err)` pour s'arrêter tout
de suite, ou `jobs.RetryIn(d, err)` pour choisir le délai. La livraison
est au moins une fois : une instance qui meurt pendant un job le laisse à
une autre après son délai, un job doit donc pouvoir tourner deux fois.

Une planification prend une spec cron à 5 champs, `@daily` et
apparentés, ou `@every 10m`, dans `jobs.timezone`. Chaque créneau tourne
une fois pour toutes les instances ; après une période sans instance,
seul le dernier créneau manqué tourne. `jobs.queues` fixe les workers par
file. `jobs.enabled: false` empêche une instance d'exécuter des jobs :
elle les met encore en file, pour un tier web séparé des workers. Les
tests exécutent les jobs en file avec `q.Drain(ctx)` et le créneau d'une
planification avec `q.Tick(ctx, now)`.

Sous `tenon dev`, la page Jobs de la Dev UI montre les compteurs par file
et par état, les derniers jobs avec leur dernière erreur, les arguments
de chaque job, et les planifications avec leurs prochain et dernier
créneaux. Elle se met à jour au fil des jobs, et propose Retry sur un job
en échec, Cancel sur un job en file, Run now sur une planification et
Delete finished jobs.

La prise de jobs utilise `FOR UPDATE SKIP LOCKED` : PostgreSQL, MySQL 8.0+
ou MariaDB 10.6+. SQLite demande la 3.35+, qu'a le starter `sqlite`.

## Commandes

La CLI est déclarée dans chaque projet par la directive `tool` du
`go.mod` : on la lance avec `go tool tenon <commande>`, et
`go tool tenon <commande> -h` donne ses options.

| Commande | Rôle |
| --- | --- |
| `new app <dir> [--db sqlite\|pg\|mysql]` | Crée une application : pages, API JSON, tests, configuration par profil |
| `add [--yes] <module>...`, `add --list`, `add --info <module>` | Ajoute un module (base de données, sécurité…) à l'application après avoir montré le diff ; liste le catalogue ; décrit un module, ses clés et un exemple |
| `dev` | Lance l'application avec recompilation, redémarrage et rechargement du navigateur ; la Dev UI sur `/_tenon/` |
| `generate [--check] [dir ...]` | Écrit `Bind`, `Validate`, les codecs JSON et les schémas à partir des types ; `--check` échoue s'ils ne sont pas à jour |
| `gen resource <Name> <champ:type>...` | Ajoute une table : migrations pour chaque base, entité et repository, API JSON, pages, tests |
| `routes` | Liste les routes : méthode, motif, règle d'accès, entrée et sortie |
| `openapi` | Affiche le document OpenAPI des routes JSON |
| `config [--profile p]` | Affiche la configuration résolue et la source de chaque valeur, secrets masqués |
| `migrate up\|down\|status` | Applique, annule ou liste les migrations de la base |
| `cert install\|uninstall\|path` | Gère la CA locale de développement (`server.tls.mode: local`) |
| `audit [--offline] [--format text\|sarif] [--binary f]` | Contrôle l'application avant sa livraison : `go.mod`, règles de sécurité de Tenon, govulncheck, assets front-end auprès d'OSV, secrets commités, licences, `doctor` ; `--binary` audite de nouveau un binaire livré ou son résumé `.vulns` |
| `doctor [--profile prod]` | Contrôle la configuration d'un déploiement : version de Go, TLS, proxys de confiance, CSRF, niveau de log ; les valeurs requises absentes sont listées comme fournies au déploiement ; une clé inconnue indique le module auquel elle appartient |
| `build [--target os/arch] [--size-report]` | Écrit un binaire statique, dépouillé et reproductible dans `dist/` et contrôle le budget de taille |
| `release [--push] [--release-url u] [--key f]` | Construit toutes les cibles de `tenon.yaml` : archives, `SHA256SUMS`, SBOM, provenance et résumés govulncheck, image OCI, paquets, manifestes d'installation et de déploiement ; signée quand `release.signing` est défini |
| `keys generate\|rotate` | Écrit la clé de signature des releases (`tenon.key`) et le trousseau public (`tenon.pub`), ou la renouvelle |
| `verify [--key tenon.pub] [--image ref] [dir]` | Vérifie une release téléchargée ou une image : signature, empreintes, SBOM face aux binaires, provenance |
| `ci` | Lance le pipeline : contrôle de la génération, vet, tests avec rapports, audit, build ; sur un tag en CI, release et publication |
| `ci init --platform <nom>` | Écrit le fichier de CI d'une plateforme (github, gitlab, forgejo, bitbucket, azure, jenkins, circleci, woodpecker, shell) |
| `version` | Affiche la version |

## Déploiement

`tenon build` écrit dans `dist/<os>_<arch>/` un binaire statique,
dépouillé et reproductible, pour cette machine ou une autre cible, et
contrôle le budget de taille de `tenon.yaml` :

```sh
go tool tenon build --target linux/arm64 --size-report
```

`tenon release` construit toutes les cibles de `tenon.yaml` depuis une
copie propre du dépôt et écrit, octet pour octet identiques d'un même
commit : les archives et `SHA256SUMS`, une image OCI `scratch`
multi-architecture (sans Docker ; archives pour `docker load` comprises,
`--push` l'envoie vers un registre), un Dockerfile pour les équipes qui
gardent leur propre chaîne Docker, des paquets deb, rpm et apk avec un
utilisateur système et une unité systemd durcie, les manifestes Homebrew,
Scoop et winget, et des manifestes de déploiement (Kustomize, Helm,
Compose, systemd, launchd). Chaque release décrit aussi sa composition :
une SBOM CycloneDX et une SBOM SPDX par cible (modules avec leur
empreinte `go.sum`, version de Go, assets front-end embarqués, licences)
et une provenance in-toto SLSA qui nomme le tag, le commit, le run de CI
et le SHA-256 de chaque fichier livré ; toutes figurent dans
`SHA256SUMS`, et `--push` rattache la SBOM de chaque plateforme à son
image comme referrer OCI.

Une release peut être signée avec une clé du projet. `tenon keys
generate` écrit `tenon.key`, la clé privée, et `tenon.pub`, le trousseau
public à commiter. La clé est hybride : Ed25519 et ML-DSA-65
(post-quantique), et les deux signatures doivent être valides (ADR 0018).
Avec `release.signing`, `tenon release` refuse de tourner sans la clé
(`--key`, ou le secret `RELEASE_SIGNING_KEY`, que les tests ne voient
jamais). Elle signe `SHA256SUMS` et l'index de l'image, et pousse la
signature de l'image à côté d'elle. Chacun peut ensuite vérifier un
téléchargement avec le trousseau du projet, jamais avec la copie livrée
dans la release :

```sh
tenon verify --key tenon.pub ./shop-v1.2.0/
tenon verify --key tenon.pub --image ghcr.io/acme/shop:v1.2.0
```

`tenon keys rotate` retire la clé courante et en ajoute une nouvelle ;
les anciennes releases restent vérifiables. `release.signing.sigstore:
true` signe aussi avec `cosign`, dont `tenon verify` signale les
signatures sans leur faire confiance.

```yaml
release:
  url: "https://github.com/acme/shop/releases/download/{{version}}"
  signing: { public-key: tenon.pub }
build:
  targets: [linux/amd64, linux/arm64, darwin/arm64, windows/amd64]
  outputs:
    archives:
    image: { repository: ghcr.io/acme/shop }
    dockerfile: true
    packages: { maintainer: "Acme <ops@acme.example>", license: Apache-2.0 }
    installers: [homebrew, scoop, winget]
    deploy: [kustomize, helm, compose, systemd, launchd]
```

`tenon ci` est le pipeline, le même sur un poste et en CI : contrôle de
la génération, `go vet`, tests avec rapports JUnit et Cobertura,
`tenon audit` avec un rapport SARIF, build avec le budget de taille. Sur un tag dans GitHub Actions, GitLab CI ou
Forgejo/Gitea Actions, il fait la release, pousse l'image dans le
registre de la forge et publie la release avec ses fichiers ;
`release.url` vaut alors par défaut l'adresse de la forge.
`tenon ci init --platform github` (ou `gitlab`, `forgejo`, `bitbucket`,
`azure`, `jenkins`, `circleci`, `woodpecker`, `shell`) écrit un fichier
de CI qui ne fait que lancer `go tool tenon ci`.

Une release continue de tourner après sa livraison, et de nouvelles
vulnérabilités sont publiées chaque jour. Chaque release livre donc un
résumé govulncheck par cible (`<name>_<ver>_<os>_<arch>.vulns`) que
`tenon audit --binary` revérifie à tout moment. Sur un pipeline
planifié, `tenon ci` ne fait qu'auditer le dernier tag `v*` ; les
fichiers GitHub et Forgejo le lancent chaque jour, et sur GitLab c'est
une planification de pipeline. La clé de signature n'atteint que les
jobs de tag : les fichiers GitHub et Forgejo ne transmettent
`RELEASE_SIGNING_KEY` que sur un tag, et sur GitLab c'est une variable
protégée limitée à l'environnement `release`, que seul le job de tag
utilise.

`tenon audit` bloque le pipeline et `tenon release` sur l'un de ces
constats :

- une requête construite à l'exécution ;
- la vérification TLS coupée ;
- `math/rand` pour un jeton ;
- du HTML non échappé ;
- un serveur sans délais ;
- une méthode appelée par son nom ;
- une vulnérabilité atteinte par le code ;
- un asset front-end vulnérable ;
- un secret commité ;
- une licence refusée ;
- une configuration de production qui ne démarrerait pas.

Un constat s'accepte dans le code avec `//tenon:allow <règle> <raison>`,
et le rapport liste chacune de ces exceptions. `tenon.yaml` règle l'audit :

```yaml
audit:
  vulns:    { fail-on: reachable, db: https://vuln.go.dev }  # reachable, any ou never
  licenses: { deny: [AGPL-3.0] }
  secrets:  { ignore: ["testdata/**"] }
```

La configuration choisit le mode TLS dans `server.tls.mode` :

- `acme` : certificats Let's Encrypt (le défaut hors dev quand
  `server.domains` est défini).
- `files` : un certificat et une clé sur disque, rechargés quand ils
  changent.
- `local` : une CA de développement restreinte par Name Constraints ; à
  approuver une fois avec `tenon cert install`.
- `off` : derrière un proxy qui termine le TLS, à déclarer dans
  `server.trusted-proxies`.

Sans mode, le serveur refuse de démarrer, sauf sous le profil `dev`, où
il sert du HTTP simple sur localhost.

La base vient de `datasource.url` (`postgres://`, `mysql://` ou
`sqlite:`). Les migrations s'exécutent comme une étape du déploiement avec
`TENON_MIGRATE=up` (initContainer, service Compose ponctuel,
`ExecStartPre`), ou au démarrage avec `data.migrate-on-start: true`.

`examples/crud` contient un `Dockerfile` (binaire statique sur `scratch`,
utilisateur non root) et un manifeste Kubernetes dans `deploy/`, avec un
initContainer de migration.

## Organisation du dépôt

```
tenon.go, app/      application et cycle de vie
config/             configuration
web/                routage, handlers, vues, erreurs
security/           en-têtes, sessions, connexion, TOTP, passkeys
server/, acme/      serveur HTTP, TLS, client ACME
observe/            logs et santé
data/               accès SQL, transactions, migrations
cmd/tenon/          outil en ligne de commande
internal/           parseurs, générateur, CA locale, mode dev
starters/           modules optionnels avec dépendances (argon2, pg, mysql, sqlite)
examples/crud/      application de notes sur SQL : API, pages, comptes, passkeys, plan ZAP
docs/               architecture et décisions (docs/adr)
```

## Développement

```sh
go build ./... && go vet ./...
go test -race ./...
go test -run='^$' -bench=. -benchmem ./...
go list -m all        # ne doit afficher que github.com/smxgit/tenon
go run ./internal/catalog/gen   # après un changement de la config, de la doc ou de l'Example d'un module

# Les starters et l'exemple sont des modules à part :
for m in starters/* examples/crud; do (cd $m && go vet ./... && go test -race ./...); done

# Tests PostgreSQL et MySQL sur compose.yaml (voir son en-tête) :
docker compose up -d
for db in sqlite pg mysql; do (cd examples/crud && TENON_TEST_DB=$db go test ./...); done
```

Les décisions structurantes sont consignées dans [`docs/adr`](docs/adr)
(en anglais). La conception complète est dans
[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Feuille de route

1. v0.1 Noyau — fait
2. v0.2 Mode dev — fait
3. v0.3 Sécurité et HTTPS — fait
4. v0.4 Génération : OpenAPI, `tenon routes` — fait
5. v0.5 Données : migrations, transactions, starters SQL, `tenon gen resource` — fait
6. v0.6 Build et distribution : builds minimaux, images OCI, paquets, `tenon ci` — en cours
7. v0.7 Audit et chaîne d'approvisionnement : `tenon audit`, SBOM, signatures
8. v0.8 Dev UI, tests continus, fonctionnalités transverses

## Licence

Apache License 2.0, voir [LICENSE](LICENSE). Le texte qui fait foi est
l'original en anglais : la fondation Apache ne publie pas de traduction
officielle.
