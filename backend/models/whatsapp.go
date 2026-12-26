package models

import (
	"time"

	"go.laravel.com/model"
)

// WhatsAppPerson is somebody who got a message, or who wrote one. Both identities are a digest, because
// nothing here needs the number: a channel has it, encrypted. Its row stays when the person leaves every
// channel, so that putting the number back does not send anything to who asked to stop.
type WhatsAppPerson struct {
	model.Model

	ID             int64
	OrganizationID int64
	// Phone is missing for who hides the number, and Account until the service tells it.
	Phone   *string
	Account *string
	Stopped bool
	AskedAt *time.Time // for the messages to stop or to come back
}

func (WhatsAppPerson) TableName() string { return "whatsapp_people" }

func (p *WhatsAppPerson) SetOrganization(id int64) { p.OrganizationID = id }

// WhatsAppMessage is one message that left. The ones of a day are counted.
type WhatsAppMessage struct {
	model.Model

	ID                    int64
	OrganizationID        int64
	NotificationChannelID int64
	// Message is the id that the service gave it, or nil while nobody knows whether it left.
	Message   *string
	Status    string // sent, delivered, read or failed
	Code      *int64 // of the service, when it failed
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (WhatsAppMessage) TableName() string { return "whatsapp_messages" }

func (m *WhatsAppMessage) SetOrganization(id int64) { m.OrganizationID = id }
