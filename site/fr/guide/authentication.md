# La connexion

`security.Auth` vérifie un identifiant et un mot de passe ; la session
retient qui s'est connecté ; les règles d'accès le laissent passer. En
plus du mot de passe, un code d'une application d'authentification
(TOTP) ou une passkey rendent la connexion plus sûre.

## Les comptes

`security.Auth` ne sait pas où vivent les comptes. Il les demande par une
seule méthode, `Account(ctx, login)`, que votre stockage implémente :

<<< @/code/examples/auth/accounts.go#accounts

Le compte garde un **hash** du mot de passe, jamais le mot de passe
lui-même. `security.PBKDF2{}.Hash(password)` en fabrique un à
l'inscription ; `ErrNoAccount` dit que l'identifiant est inconnu.

## Se connecter et se déconnecter

<<< @/code/examples/auth/main.go#wire

<<< @/code/examples/auth/main.go#login

`Check` vérifie le mot de passe ; `SetUser` connecte l'utilisateur et
donne un nouvel identifiant à la session, pour qu'un identifiant
imposé avant la connexion ne serve à rien. `auth.Login(ctx, login,
password)` fait les deux d'un coup, pour une connexion sans second
facteur.

<<< @/code/examples/auth/main.go#me

## Ce qu'apprend un attaquant

Rien sur les comptes qui existent : un mauvais mot de passe et un
identifiant inconnu répondent tous deux `401 invalid login or password`,
en à peu près le même temps, car Tenon vérifie un faux hash pour un
identifiant inconnu.

Deviner est lent. Après 5 échecs pour un identifiant, chaque nouvel
échec le bloque pour un délai qui double, de 1 seconde jusqu'à
15 minutes, et la réponse est `429` avec `Retry-After`, même pour le bon
mot de passe. Chaque adresse de client a droit à 20 échecs avant les
mêmes délais, pour qu'une adresse ne puisse pas non plus essayer de
nombreux comptes. `AuthOptions.PerAccount` et `PerAddress` changent ces
limites. Les compteurs vivent en mémoire : chaque instance compte de son
côté.

## Les hash de mots de passe

`PBKDF2` (600 000 itérations de SHA-256) est le choix par défaut, dans la
bibliothèque standard. Le module `argon2`, `tenon add argon2`, utilise
argon2id, plus résistant aux cartes graphiques :

```go
hasher := security.Hashers(argon2.New(), security.PBKDF2{})
auth := security.NewAuth(security.AuthOptions{Accounts: accounts, Hasher: hasher})
```

`Hashers` fabrique les nouveaux hash avec le premier et lit toujours les
anciens. Quand le hash d'un compte est plus ancien ou plus faible que
celui d'aujourd'hui, `Check` hache à nouveau le mot de passe à la
prochaine connexion réussie et le passe à `UpdatePasswordHash`, si votre
stockage a cette méthode : les utilisateurs passent au nouveau schéma
sans réinitialisation. Les mots de passe sont limités à 4096 octets.

## Un second facteur : TOTP

Une application d'authentification (sur un téléphone, dans un
gestionnaire de mots de passe) affiche un code à 6 chiffres qui change
toutes les 30 secondes, calculé à partir d'un secret que votre
application partage avec elle.

Pour l'activer, donnez un secret au compte et affichez son URI en QR
code :

<<< @/code/examples/auth/main.go#enrol

À la connexion, le mot de passe seul ne connecte plus : la session
retient le compte, et une seconde requête apporte le code :

<<< @/code/examples/auth/main.go#totp

`Verify` accepte le code actuel et ceux juste avant et après, pour les
horloges qui dérivent. Il renvoie le pas du code : le garder refuse le
même code une seconde fois, même pendant ses 30 secondes. Les mauvais
codes sont comptés avec un `security.Limiter`, comme les mots de passe.

## Les passkeys

Une passkey remplace le mot de passe : l'appareil (un téléphone, un
ordinateur, une clé de sécurité) garde une clé privée et prouve qu'il la
détient, après une empreinte, un visage ou un code PIN. Rien à voler sur
le serveur, rien à taper sur un faux site : une passkey ne fonctionne
que sur le domaine pour lequel elle a été créée.

`security.Passkeys` est le côté serveur. Un enregistrement ou une
connexion prend deux requêtes :

1. le serveur fabrique des **options**, avec un défi aléatoire ;
2. le navigateur les passe à `navigator.credentials.create` (pour
   enregistrer) ou `navigator.credentials.get` (pour se connecter), et
   renvoie le résultat au serveur, qui le vérifie.

<<< @/code/examples/auth/main.go#passkey

`FinishRegistration` vérifie la réponse du navigateur et renvoie la
`Passkey` à garder avec le compte. À la connexion, `BeginLogin` et
`FinishLogin` font de même ; `FinishLogin` renvoie la passkey, à garder
de nouveau (son compteur change à chaque connexion), et son
`UserHandle`, l'identifiant d'utilisateur donné à l'enregistrement :
retrouvez le compte auquel il appartient, et connectez-le avec
`SetUser`. Le côté navigateur
tient en quelques lignes de JavaScript, avec
`PublicKeyCredential.parseCreationOptionsFromJSON` et le `toJSON()` de la
réponse.

`RPID` est votre domaine (`shop.example.com`) ; les passkeys créées pour
lui ne fonctionnent nulle part ailleurs. `Origins` liste les origines
exactes autorisées à s'en servir, `https://` + `RPID` par défaut :
ajoutez-y un sous-domaine pour l'accepter.

## Code complet

::: details main.go
<<< @/code/examples/auth/main.go
:::

::: details accounts.go
<<< @/code/examples/auth/accounts.go
:::
