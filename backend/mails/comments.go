package mails

import (
	"context"

	"go.laravel.com/mail"
)

// Comments tells a person what was written in a conversation about a dashboard.
type Comments struct {
	Subject, Why string
	Said         []Said
	URL, StopURL string
	Brand        Brand
}

type Said struct{ By, Text string }

func (m Comments) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.comments", Data: m})
}
