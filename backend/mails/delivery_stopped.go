package mails

import (
	"context"

	"go.laravel.com/mail"
)

// DeliveryStopped tells whoever saved an alert or a subscription that it is not sent any more.
type DeliveryStopped struct {
	Subject, Name, URL string
	Brand              Brand
}

func (m DeliveryStopped) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.delivery-stopped", Data: m})
}
