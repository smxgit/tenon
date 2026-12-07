// Package mail sends e-mail: one wiring line, templates with ready-made
// blocks, and every message captured in the Dev UI while developing.
//
// Install it in the wiring function, with the templates embedded from the
// mail directory:
//
//	//go:embed mail
//	var mailFiles embed.FS
//
//	a.Install(mail.Module(mailFiles))
//	mailer := a.Need[*mail.Mailer]()
//
// A template is mail/<name>.html, an html/template that defines "subject"
// and "content"; mail/<name>.txt, a text/template, gives the text part,
// which is otherwise derived from the HTML. Blocks lay out the content in
// HTML that mail clients render: {{template "button" args "Label" "Confirm"
// "URL" .URL}}, and header, paragraph, image, divider, columns, footer.
// mail/<name>.sample.json holds the data the Dev UI previews it with.
//
// The mailer sends with SMTP, configured under mail.smtp, from mail.from.
// Under tenon dev with the dev profile it sends nothing: each message,
// exactly the bytes it would send, appears in the Mail page of the Dev UI.
package mail
