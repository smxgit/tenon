# Login

`security.Auth` checks a login and a password; the session remembers
who logged in; the access rules let them through. On top of the
password, a code from an authenticator app (TOTP) or a passkey makes a
stronger login.

## Accounts

`security.Auth` does not know where accounts live. It asks for them
through one method, `Account(ctx, login)`, which your store implements:

<<< @/code/examples/auth/accounts.go#accounts

The account holds a **hash** of the password, never the password
itself. `security.PBKDF2{}.Hash(password)` makes one at sign-up;
`ErrNoAccount` says the login is unknown.

## Log in and out

<<< @/code/examples/auth/main.go#wire

<<< @/code/examples/auth/main.go#login

`Check` verifies the password; `SetUser` logs the user in and gives the
session a new identifier, so that one planted before the login is
worthless. `auth.Login(ctx, login, password)` does both at once, for a
login without a second factor.

<<< @/code/examples/auth/main.go#me

## What an attacker learns

Nothing about which accounts exist: a wrong password and an unknown
login both answer `401 invalid login or password`, in about the same
time, as Tenon checks a dummy hash for an unknown login.

Guessing is slow. After 5 failures for one login, each new failure
blocks it for a delay that doubles from 1 second up to 15 minutes, and
the answer is `429` with `Retry-After`, even for the right password.
Each client address gets 20 failures before the same delays, so that
one address cannot try many accounts either. `AuthOptions.PerAccount`
and `PerAddress` change these limits. The counts live in memory: each
instance counts on its own.

## Password hashes

`PBKDF2` (600,000 iterations of SHA-256) is the default, in the standard
library. The `argon2` module, `tenon add argon2`, hashes with argon2id,
more resistant to graphics cards:

```go
hasher := security.Hashers(argon2.New(), security.PBKDF2{})
auth := security.NewAuth(security.AuthOptions{Accounts: accounts, Hasher: hasher})
```

`Hashers` makes new hashes with the first and still reads the older
ones. When an account's hash is older or weaker than today's, `Check`
hashes the password again at the next successful login and hands it to
`UpdatePasswordHash`, if your store has that method: users move to the
new scheme without a reset. Passwords are limited to 4096 bytes.

## A second factor: TOTP

An authenticator app (on a phone, in a password manager) shows a 6-digit
code that changes every 30 seconds, computed from a secret your
application shares with it.

To set it up, give the account a secret and show its URI as a QR code:

<<< @/code/examples/auth/main.go#enrol

At login, the password alone no longer logs in: the session remembers
the account, and a second request brings the code:

<<< @/code/examples/auth/main.go#totp

`Verify` accepts the current code and the ones just before and after,
for clocks that drift. It returns the code's step: storing it refuses
the same code a second time, even within its 30 seconds. Wrong codes
are counted with a `security.Limiter`, as passwords are.

## Passkeys

A passkey replaces the password: the device (a phone, a laptop, a
security key) keeps a private key and proves it holds it, after a
fingerprint, a face or a PIN. Nothing to steal on the server, nothing
to type into a fake site: a passkey only works on the domain it was
made for.

`security.Passkeys` is the server side. A registration or a login takes
two requests:

1. the server makes **options**, with a random challenge;
2. the browser passes them to `navigator.credentials.create` (to
   register) or `navigator.credentials.get` (to log in), and posts the
   result back to the server, which checks it.

<<< @/code/examples/auth/main.go#passkey

`FinishRegistration` checks the browser's answer and returns the
`Passkey` to store with the account. At login, `BeginLogin` and
`FinishLogin` do the same; `FinishLogin` returns the passkey, to store
again (its counter changes at each login), and its `UserHandle`, the
user ID given at registration: find the account it belongs to, and log
it in with `SetUser`. The browser side is
a few lines of JavaScript, with `PublicKeyCredential.parseCreationOptionsFromJSON`
and the credential's `toJSON()`.

`RPID` is your domain (`shop.example.com`); passkeys made for it work
nowhere else. `Origins` lists the exact origins allowed to use them,
`https://` + `RPID` by default: add a subdomain there to accept it.

## Full code

::: details main.go
<<< @/code/examples/auth/main.go
:::

::: details accounts.go
<<< @/code/examples/auth/accounts.go
:::
