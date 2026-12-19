# Pages, mises en page et htmx

Tenon écrit le HTML côté serveur. Les pages sont des composants
[templ](https://templ.guide) : des fonctions qui prennent des valeurs Go
et écrivent du HTML, vérifiées à la compilation du programme.
[htmx](https://htmx.org) les rend ensuite interactives : quelques
attributs demandent au navigateur d'envoyer une requête en arrière-plan
et de remplacer une partie de la page par la réponse, sans écrire de
JavaScript.

## Les composants

Un fichier `.templ` contient des composants. Un composant ressemble à
une fonction Go dont le corps est du HTML :

<<< @/code/examples/pages/views.templ#components

`{ name }` écrit une valeur, échappée : un nom qui contient `<script>`
s'affiche comme du texte, et ne s'exécute pas. `tenon dev` lance
`templ generate` à chaque enregistrement, ce qui transforme chaque
composant en une fonction Go dans `views_templ.go` ; une erreur, comme
un paramètre manquant, arrête la compilation avec le fichier et la ligne.

## Répondre par une page

Un handler qui renvoie une `web.View` répond en HTML. Un composant templ
en est une :

<<< @/code/examples/pages/main.go#hello

Une page qui ne prend pas d'entrée se déclare avec `a.Page`, comme `/`
et `/thanks` ici :

<<< @/code/examples/pages/main.go#wire

## La mise en page

`a.Layout(layout)` enveloppe chaque page dans le même HTML : le
`<head>`, la navigation, le pied de page.

<<< @/code/examples/pages/views.templ#layout

`@web.Head()` écrit ce dont la page a besoin dans son `<head>` : le
script htmx, un lien de feuille de style pour chaque fichier `.css` de
`static/`, et le favicon. `hx-boost:inherited="true"` sur `<body>` fait
charger les liens et les formulaires de la page en arrière-plan, sans
flash blanc entre les pages. Une route ou un groupe peut avoir sa propre
mise en page avec `web.Layout(...)`.

## Une partie de la page avec htmx

<<< @/code/examples/pages/views.templ#counter

Le bouton envoie `POST /count` en arrière-plan (`hx-post`), et met la
réponse à la place de l'élément `#counter` (`hx-target`), l'élément
entier (`hx-swap="outerHTML"`). Le handler répond par le compteur seul :

<<< @/code/examples/pages/main.go#count

Tenon sait qu'une requête vient de htmx par son en-tête `HX-Request` :

- la réponse est le composant seul, sans la mise en page ; une requête
  qui remplace toute la page, comme un lien « boosté », reçoit la mise
  en page ;
- `web.IsHTMX(ctx)` le dit au handler, qui peut répondre autrement à un
  navigateur sans JavaScript ;
- `web.Trigger(ctx, "counted")` ajoute un évènement que htmx déclenche
  dans la page (`HX-Trigger`), qu'une autre partie peut écouter :
  `hx-trigger="counted from:body"` ;
- `web.Retarget(ctx, "#other")` envoie la réponse vers un autre élément.

Tenon ajoute `Vary: HX-Request` à ces réponses : un cache ne donne
jamais le fragment à une requête qui voulait la page entière.

## Les formulaires

Un formulaire qui n'est pas valide revient avec ses problèmes et ce qui
a été tapé, avec le statut 422 :

<<< @/code/examples/pages/views.templ#form

<<< @/code/examples/pages/main.go#subscribe

`web.WithStatus(view, 422)` change le statut ; htmx 4 échange quand même
une réponse 422, et le formulaire affiche son problème sur place.
`web.Redirect("/thanks")` répond `303 See Other` à un navigateur, et
`HX-Redirect` à htmx, qui charge alors la page lui-même. Il n'accepte
que des chemins locaux (`/…`) : une adresse venue de la requête ne peut
pas envoyer les gens vers un autre site.

## Les fichiers statiques

`static/` est servi sous `/static`, depuis les fichiers embarqués dans le
binaire (`//go:embed static` dans `main.go`). `web.Asset(ctx, "logo.svg")`
donne une URL **avec empreinte**, comme
`/static/logo.3f9a2c1b8e7d.svg` : l'empreinte change avec le fichier ;
le navigateur le garde donc un an (`Cache-Control: public,
max-age=31536000, immutable`) et demande le nouveau après un
déploiement. Le chemin simple, `/static/logo.svg`, est revalidé à chaque
fois (`no-cache`).

## Code complet

::: details views.templ
<<< @/code/examples/pages/views.templ
:::

::: details main.go
<<< @/code/examples/pages/main.go
:::
