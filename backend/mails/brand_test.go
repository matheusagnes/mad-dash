package mails

import (
	"testing"

	"go.laravel.com/mail"
)

func TestANameEndsNoLineOfTheSubject(t *testing.T) {
	invitation := OrganizationInvitation{Organization: "Acme\r\nBcc: eve@evil.example", Brand: Brand{Name: "In\nsights"}}
	if got, want := invitation.Build(t.Context()).Subject, "You were invited to Acme Bcc: eve@evil.example on In sights"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := (Brand{}).on(mail.Message{Subject: "As it was"}).Subject; got != "As it was" {
		t.Errorf("got %q", got)
	}
}
