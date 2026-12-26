// Package mails holds the emails the product sends.
package mails

import (
	"context"
	"strings"

	"go.laravel.com/lang"
	"go.laravel.com/mail"

	"app/models"
)

// OrganizationInvitation carries the link that lets its reader in.
type OrganizationInvitation struct {
	Organization string
	AcceptURL    string
	Role         models.Role
	Inviter      string
	ExpiresAt    string
	Brand        Brand
}

// Send writes to an address that may have no account, and so no language of its own.
func (m OrganizationInvitation) Send(ctx context.Context, email, language string) error {
	return mail.To(mail.Addr(email)).Locale(strings.ReplaceAll(language, "-", "_")).Queue(ctx, m)
}

func (m OrganizationInvitation) Build(ctx context.Context) mail.Message {
	role := lang.Get(ctx, "viewer")
	switch m.Role {
	case models.Admin:
		role = lang.Get(ctx, "administrator")
	case models.Editor:
		role = lang.Get(ctx, "editor")
	}
	text := lang.Get(ctx, "You were invited to join :organization on :product. Your role: :role.",
		"organization", m.Organization, "product", m.Brand.Title(), "role", role)
	if m.Inviter != "" {
		text = lang.Get(ctx, ":name invited you to join :organization on :product. Your role: :role.",
			"name", m.Inviter, "organization", m.Organization, "product", m.Brand.Title(), "role", role)
	}
	subject := lang.Get(ctx, "You were invited to :organization on :product", "organization", m.Organization, "product", m.Brand.Title())

	return m.Brand.on(mail.Message{
		Subject: subject,
		View:    "mails.organization-invitation",
		Data: struct {
			OrganizationInvitation
			Subject, Text string
		}{m, subject, text},
	})
}
