# L'audit

`tenon audit` vérifie une application avant sa livraison.
`tenon release` le lance en premier, `tenon ci` avant de compiler ;
lancez-le vous-même, ou depuis la
page Audit de la [Dev UI](./dev-ui).

```sh
go tool tenon audit --offline
```

| Vérification | Cherche |
| --- | --- |
| `base` | que chaque paquet du module se charge et se vérifie |
| `rules` | les règles de sécurité de Tenon dans votre code, plus bas |
| `vulns` | les vulnérabilités connues, avec govulncheck : toutes sont signalées ; par défaut, seules celles que votre code atteint bloquent |
| `assets` | les fichiers front-end embarqués dans vos modules (htmx et ses extensions, inscrits dans `assets.lock`) dans la base OSV |
| `secrets` | des clés, jetons et mots de passe dans les fichiers suivis par git |
| `licenses` | les licences de vos dépendances |
| `doctor` | la configuration de production, comme `tenon doctor` |

Ici hors ligne, sans govulncheck ni OSV. Un résultat bloquant fait échouer la commande, et une CI s'arrête là :

```text
FAIL  rules     token.go:9  weak-rand  math/rand/v2.IntN is predictable: use crypto/rand for newToken
warn  vulns     skipped  not checked: --offline
warn  assets    skipped  not checked against OSV: --offline
audit: 1 blocking, 2 warnings, 0 exceptions
tenon: audit: 1 blocking findings
```

## Les règles

| Règle | Trouve |
| --- | --- |
| `sql-concat` | une requête construite à l'exécution au lieu d'arguments `?` |
| `tls-insecure` | `InsecureSkipVerify`, qui désactive la vérification du certificat d'un serveur |
| `weak-rand` | `math/rand` pour un jeton, une clé, un mot de passe ou tout ce qui porte un nom de secret |
| `raw-html` | `template.HTML` (ou `JS`, `URL`…) d'une valeur qui n'est pas une constante : insérée sans échappement |
| `server-timeouts` | un `http.Server` sans `ReadHeaderTimeout`, ou `http.ListenAndServe` |
| `method-by-name` | `MethodByName` de `reflect`, qui garde chaque méthode dans le binaire |

Les règles lisent le code typé : un résultat `weak-rand` pour
`rand.IntN` de `math/rand/v2` se corrige avec `crypto/rand`, comme
`rand.Text()` pour un jeton.

## Les exceptions

Quand un résultat des règles est un cas légitime, dites pourquoi en fin
de ligne, ou sur la ligne d'avant :

```go
//tenon:allow sql-concat the column comes from the fixed list above
q := "SELECT id, name FROM products ORDER BY " + column
```

Le résultat ne bloque plus ; le rapport le liste sous `Exceptions`, avec
votre raison, et le compte. Une exception sans raison, ou pour une règle
qui n'existe pas, est elle-même un résultat.

## Les options

| Option | |
| --- | --- |
| `--offline` | sauter govulncheck et OSV, qui ont besoin du réseau (avertissements) |
| `--format sarif` | les résultats en SARIF 2.1.0, pour la page d'analyse de code d'une forge |
| `--binary <file>` | réauditer un binaire livré pour les vulnérabilités, avec govulncheck seulement |

Dans `tenon.yaml` :

```yaml
audit:
  vulns:
    fail-on: reachable # or any, or never
  licenses:
    deny: [AGPL-3.0-only] # SPDX identifiers that block
  secrets:
    ignore: ["testdata/**"] # paths the secret scan skips
```
