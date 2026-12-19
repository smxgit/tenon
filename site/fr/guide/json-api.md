# Les API JSON et OpenAPI

Les handlers qui répondent aux pages répondent aussi en JSON : un handler
qui renvoie autre chose qu'une `web.View` l'envoie en JSON. Les erreurs
suivent le format standard des API HTTP, et Tenon décrit l'API dans un
document OpenAPI, sans annotations à entretenir.

## Les types

<<< @/code/examples/jsonapi/main.go#types

Les tags `json` nomment les champs en JSON ; `omitempty` omet une liste
vide. Les champs d'une entrée sans tag de source (`path`, `query`, `form`,
`header`, `cookie`, `file`) viennent du corps JSON ; `NewPrice` mélange les deux : `{id}` vient du chemin, le
prix du corps.

## Un contrôleur pour une ressource

<<< @/code/examples/jsonapi/main.go#api

<<< @/code/examples/jsonapi/main.go#wire

| Requête | Réponse |
| --- | --- |
| `GET /api/products/1` | 200, `{"id":1,"name":"Green tea","price_cents":450,"tags":["tea"]}` |
| `POST /api/products` | 201, le nouveau produit, et `Location: /api/products/3` |
| `PUT /api/products/3/price` | 200, le produit avec son nouveau prix |
| `DELETE /api/products/3` | 204, sans corps |

Le type de sortie choisit le statut : `web.Created[Product]` répond 201
avec sa `Value`, et `web.NoContent` répond 204 sans corps.
`web.SetHeader(ctx, …)` ajoute un en-tête, ici `Location`.

Le code qui lit et écrit ces types est généré par `tenon generate` dans
`zz_tenon_gen.go`, comme le code des entrées : il utilise
`encoding/json/v2` de Go, sans réflexion à chaque requête.

## Les erreurs : problem+json

Les erreurs d'une API utilisent le format de la RFC 9457,
`application/problem+json`, que les clients lisent d'une seule façon :

```json
{"type":"about:blank","title":"Unprocessable Entity","status":422,
 "detail":"the request has invalid fields","code":"invalid",
 "request_id":"01a28c57-8510-7fe3-8a41-71f531cb0450",
 "errors":[{"field":"name","message":"is required"},
           {"field":"price_cents","message":"at least 0"}]}
```

| Requête | Réponse |
| --- | --- |
| un produit qui n'existe pas | 404, `"detail":"no such product"` |
| des champs qui enfreignent leurs règles `validate` | 422, avec `errors` par champ |
| un champ que le type n'a pas, comme `"colour"` | 400 : JSON non valide pour cette adresse |
| un corps qui n'est pas du JSON | 400 |
| un corps de plus de 1 Mio (`server.max-body-bytes`) | 413 |

Les champs inconnus sont refusés plutôt qu'ignorés : la faute de frappe
d'un client (`"price"` pour `"price_cents"`) ne passe pas inaperçue.
`request_id` est l'identifiant de la requête dans les journaux : un
client qui signale une erreur le donne, et les journaux montrent ce qui
s'est passé. Une route qui a besoin de corps plus gros règle sa propre
limite avec `web.MaxBody(n)`.

## OpenAPI

Tenon construit un document [OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0)
à partir des routes JSON, de leurs entrées, de leurs sorties et de leurs
règles de validation, et le sert sur le port de gestion :
`/openapi.json`, sur `localhost:9090` par défaut. Il n'est pas sur le
port de l'application : la description de l'API est destinée à ses
développeurs et à leurs outils (générateurs de clients, Swagger UI,
Postman), pas à tout le monde.

`management.openapi.title`, `.version` et `.description` remplissent sa
section `info` ; `management.openapi.enabled: false` le désactive.

## Code complet

::: details main.go
<<< @/code/examples/jsonapi/main.go
:::
