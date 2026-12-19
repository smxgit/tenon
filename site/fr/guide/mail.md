# Les mails

Le module `mail` envoie des mails à travers un serveur SMTP. Les messages
s'écrivent comme des templates, avec des blocs prêts à l'emploi que les
clients mail affichent bien, et pendant le développement, chaque message
arrive dans la Dev UI au lieu d'une vraie boîte de réception.

## Installer et configurer

<<< @/code/examples/mail/main.go#wire

<<< @/code/examples/mail/config/application.yaml#config{yaml}

| Clé | Par défaut | |
| --- | --- | --- |
| `mail.from` | obligatoire | l'expéditeur de chaque message |
| `mail.smtp.host` | obligatoire hors `dev` | le serveur SMTP |
| `mail.smtp.port` | 587, ou 465 avec `tls` | |
| `mail.smtp.tls` | `starttls` | `starttls`, `tls` (implicite), ou `none`, accepté seulement avec le profil `dev` |
| `mail.smtp.username`, `password` | | envoyés en TLS seulement ; gardez le mot de passe en [secret](./configuration#les-secrets) |
| `mail.theme.color`, `background`, `text` | `#2563eb`, `#f4f4f5`, `#18181b` | les couleurs des blocs |
| `mail.theme.logo`, `name` | `name` : le nom de `mail.from` | l'en-tête des messages |

## Les templates

Un message est un fichier du dossier `mail/`, un `html/template` de Go
qui définit le sujet et le contenu :

<<< @/code/examples/mail/mail/order.html{html}

Les blocs mettent en page le contenu dans le HTML à base de tableaux
qu'affichent les clients mail :

| Bloc | Arguments |
| --- | --- |
| `header` | `Title` |
| `paragraph` | `Text` |
| `button` | `Label`, `URL` |
| `image` | `Src`, `Alt` |
| `columns` | `Left`, `Right` |
| `divider` | |
| `footer` | `Text` |

Chaque message reçoit aussi une partie texte, pour les clients qui
n'affichent pas le HTML : tirée du HTML, ou écrite dans
`mail/order.txt`. Un fichier `mail/order.sample.json` contient les
données avec lesquelles la Dev UI prévisualise le template.

## Envoyer

<<< @/code/examples/mail/main.go#send

`Send` rend le template avec `Data` et rend la main une fois le message
accepté par le serveur. Sans template, donnez le contenu vous-même :

<<< @/code/examples/mail/main.go#plain

`Cc`, `Bcc` et `Attachments` complètent un message.

## Pendant le développement

Sous `tenon dev`, avec le profil `dev`, rien n'est envoyé : chaque
message, exactement tel qu'il serait envoyé, apparaît dans la page Mail
de la Dev UI, qui prévisualise aussi chaque template avec ses données
d'exemple. Sans `tenon dev`, le profil `dev` démarre sans
`mail.smtp.host`, et seul `Send` échoue.

## Envoyer de façon fiable

`Send` attend le serveur SMTP : s'il est lent ou en panne, la requête
attend ou échoue. Pour un message qui ne doit pas se perdre, comme une
confirmation de commande, envoyez-le depuis une
[tâche de fond](./jobs), qui réessaie, et mettez la tâche en file dans
la même transaction que la commande : si la transaction est annulée
(rollback), rien n'est envoyé.

## Code complet

::: details main.go
<<< @/code/examples/mail/main.go
:::
