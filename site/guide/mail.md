# Mail

The `mail` module sends e-mail through an SMTP server. Messages are
written as templates with ready-made blocks that mail clients display
well, and while you develop, every message lands in the Dev UI instead
of a real inbox.

## Install and configure

<<< @/code/examples/mail/main.go#wire

<<< @/code/examples/mail/config/application.yaml#config{yaml}

| Key | Default | |
| --- | --- | --- |
| `mail.from` | required | the sender of every message |
| `mail.smtp.host` | required outside `dev` | the SMTP server |
| `mail.smtp.port` | 587, or 465 with `tls` | |
| `mail.smtp.tls` | `starttls` | `starttls`, `tls` (implicit), or `none`, accepted only in the `dev` profile |
| `mail.smtp.username`, `password` | | sent over TLS only; keep the password a [secret](./configuration#secrets) |
| `mail.theme.color`, `background`, `text` | `#2563eb`, `#f4f4f5`, `#18181b` | the colours of the blocks |
| `mail.theme.logo`, `name` | `name`: the name of `mail.from` | the header of the messages |

## Templates

A message is a file of the `mail/` folder, a Go `html/template` that
defines the subject and the content:

<<< @/code/examples/mail/mail/order.html{html}

The blocks lay out the content in the table-based HTML that mail clients
render:

| Block | Arguments |
| --- | --- |
| `header` | `Title` |
| `paragraph` | `Text` |
| `button` | `Label`, `URL` |
| `image` | `Src`, `Alt` |
| `columns` | `Left`, `Right` |
| `divider` | |
| `footer` | `Text` |

Each message also gets a text part, for clients that show no HTML:
derived from the HTML, or written in `mail/order.txt`. A file
`mail/order.sample.json` holds the data the Dev UI previews the
template with.

## Send

<<< @/code/examples/mail/main.go#send

`Send` renders the template with `Data` and returns once the server has
accepted the message. Without a template, give the content yourself:

<<< @/code/examples/mail/main.go#plain

`Cc`, `Bcc` and `Attachments` complete a message.

## While developing

Under `tenon dev`, with the `dev` profile, nothing is sent: each message,
exactly as it would be sent, appears in the Mail page of the Dev UI,
which also previews every template with its sample data. Without
`tenon dev`, the `dev` profile starts without `mail.smtp.host`, and only
`Send` fails.

## Send reliably

`Send` waits for the SMTP server: if it is slow or down, the request
waits or fails. For a message that must not be lost, such as an order
confirmation, send it from a [background job](./jobs), which retries,
and enqueue the job in the same transaction as the order, so that a
rolled-back order sends nothing.

## Full code

::: details main.go
<<< @/code/examples/mail/main.go
:::
