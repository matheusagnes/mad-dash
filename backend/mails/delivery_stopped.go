package mails

import (
	"context"

	"go.laravel.com/mail"
)

// DeliveryStopped tells whoever saved an alert or a subscription that it is not sent any more.
type DeliveryStopped struct{ Subject, Name, URL string }

func (m DeliveryStopped) Build(context.Context) mail.Message {
	return mail.Message{Subject: m.Subject, View: "mails.delivery-stopped", Data: m}
}
