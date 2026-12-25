// Package mails holds the emails the product sends.
package mails

import (
	"context"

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
}

func (m OrganizationInvitation) Build(context.Context) mail.Message {
	return mail.Message{
		Subject: "You were invited to " + m.Organization + " on mad-dash",
		View:    "mails.organization-invitation",
		Data:    m,
	}
}
