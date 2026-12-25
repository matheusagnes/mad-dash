package bootstrap

import (
	"context"
	"errors"

	"go.laravel.com/mail"
)

// unportedMailer accepts the settings of an installation that sends through SMTP,
// which the framework does not speak. Nothing here sends mail yet; anything that
// starts to must fail until this is replaced.
type unportedMailer struct{}

func (unportedMailer) Send(context.Context, *mail.Email) error {
	return errors.New("sending mail through SMTP is not ported yet")
}
