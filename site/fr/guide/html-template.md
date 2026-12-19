# Des pages avec html/template

Les guides utilisent [templ](./pages), mais `tenon new app` sans
`--with templ` écrit ses pages avec le paquet `html/template` de Go :
aucun outil à installer, des templates qu'on modifie sans générer de
code. Tout le reste est identique : les handlers renvoient une
`web.View`, la mise en page enveloppe les pages, htmx reçoit le fragment
seul.

## Les templates

::: v-pre
Un template est du HTML avec des actions entre `{{` et `}}`. Chacun est
nommé avec `define` :
:::

<<< @/code/examples/htmltemplate/templates/products.html#products{html}

::: v-pre
`{{range .}}` répète son contenu pour chaque élément des données, et
`{{.Name}}` écrit un champ. `html/template` échappe ce qu'il écrit selon
l'endroit où il l'écrit : un produit nommé `<b>Espresso</b>` s'affiche
comme du texte.
:::

## Les analyser une seule fois

<<< @/code/examples/htmltemplate/main.go#parse

`//go:embed` met les fichiers dans le binaire, et `template.Must` arrête
le programme au démarrage si un template ne s'analyse pas.

## La mise en page

<<< @/code/examples/htmltemplate/templates/layout.html#layout{html}

`web.TemplateLayout(templates, "layout")` en fait une mise en page : le
template reçoit `.Head`, qui contient le script htmx, les feuilles de
style et le favicon, comme le fait `web.Head()` avec templ, et
`.Content`, la page.

## Répondre par un template

<<< @/code/examples/htmltemplate/main.go#wire

`web.Template(templates, "products", list)` est une vue : elle rend le
template `products` avec `list` comme données (le `.` du template). Sous
htmx, la réponse est le template seul, sans la mise en page.

## templ ou html/template ?

| | templ | html/template |
| --- | --- | --- |
| Erreurs dans une page | trouvées à la compilation, avec la ligne | trouvées au rendu de la page, ou au démarrage |
| Données d'une page | des paramètres typés | une valeur, `.` |
| Éditeur | complétion et vérifications avec l'extension de templ | du HTML avec des actions Go |
| Outils | `templ generate`, lancé par `tenon dev` | aucun |

Les deux échappent ce qu'ils écrivent. Choisissez templ pour une
application qui grandit ; `html/template` convient à quelques pages, et
reste dans la bibliothèque standard.

## Code complet

::: details main.go
<<< @/code/examples/htmltemplate/main.go
:::

::: details templates/layout.html
<<< @/code/examples/htmltemplate/templates/layout.html
:::

::: details templates/products.html
<<< @/code/examples/htmltemplate/templates/products.html
:::
