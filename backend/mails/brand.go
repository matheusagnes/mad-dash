package mails

import (
	"cmp"

	"go.laravel.com/mail"
)

// Brand is who an email is from, as its reader knows them. What is empty is of the product.
type Brand struct {
	Name     string
	Accent   string // of the button
	OnAccent string
	// Logo is a PNG or a JPEG, or nil.
	Logo                  []byte
	LogoType              string
	LogoWidth, LogoHeight int64
}

func (b Brand) Title() string { return cmp.Or(b.Name, "mad-dash") }

func (b Brand) Button() string { return cmp.Or(b.Accent, "#111827") }

func (b Brand) ButtonText() string { return cmp.Or(b.OnAccent, "#ffffff") }

// on puts the logo in a message. It goes inside of the email: many mail clients only ask for
// a picture after a click, and an address of ours would tell when each email is read.
func (b Brand) on(message mail.Message) mail.Message {
	if b.Logo != nil {
		message.Inline = map[string]mail.Attachment{"logo": mail.AttachData(b.Logo, "logo").WithMime(b.LogoType)}
	}

	return message
}
