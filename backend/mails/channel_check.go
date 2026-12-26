package mails

import (
	"context"

	"go.laravel.com/mail"
)

// ChannelCheck only proves that messages arrive.
type ChannelCheck struct{ Subject, URL, At string }

func (m ChannelCheck) Build(context.Context) mail.Message {
	return mail.Message{Subject: m.Subject, View: "mails.channel-check", Data: m}
}
