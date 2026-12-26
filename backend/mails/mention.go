package mails

import (
	"context"

	"go.laravel.com/mail"
)

// Mention tells a person that somebody called them in a comment of a dashboard.
type Mention struct {
	Subject, Name, Author, Quote, URL string
	Brand                             Brand
}

func (m Mention) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.mention", Data: m})
}
