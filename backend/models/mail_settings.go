package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// The ways in which the people of one delivery get it.
const (
	OneEach   = "separate" // nobody knows of the others
	SeeEach   = "cc"
	HideOther = "bcc" // one email, to the sender, with a hidden copy for each one
)

var MailStyles = []string{OneEach, SeeEach, HideOther}

// How the connection to a server of email is protected.
const (
	MailTLS      = "tls"      // from the start
	MailStartTLS = "starttls" // asked for, and required
	MailOpen     = "none"     // for a relay inside of a company, that asks for no password
)

// MailSettings are of the reports, alerts and warnings of an organization. The emails about
// accounts always leave by the server of the installation: nothing here locks anybody out.
type MailSettings struct {
	model.Model

	ID             int64
	OrganizationID int64
	SenderName     *string
	ReplyTo        *string
	Style          string
	// Domains are the only ones that may receive, beside the members. It is nil for any.
	Domains *db.JSON[[]string]

	// Host is nil for the server of the installation.
	Host          *string
	Port          *int64
	Encryption    *string
	Username      *string
	Password      *string // encrypted
	SenderAddress *string // only with a server of theirs: the one of the installation is not
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (MailSettings) TableName() string { return "mail_settings" }

func (m *MailSettings) SetOrganization(id int64) { m.OrganizationID = id }

func (m *MailSettings) Approved() []string {
	if m.Domains == nil {
		return []string{}
	}

	return m.Domains.V
}
