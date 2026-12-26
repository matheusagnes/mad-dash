package mails

import (
	"context"

	"go.laravel.com/mail"
)

// LinkClosed tells whoever opened a dashboard to visitors that it has something of another
// customer now, and is closed until somebody says that they may see it.
type LinkClosed struct {
	Subject, Name, URL string
	Brand              Brand
}

func (m LinkClosed) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.link-closed", Data: m})
}
