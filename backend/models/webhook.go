package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
)

// Webhook is an address of another system that is told of what happens in the organization.
// URL and Secret hold what is stored, which is encrypted: package webhooks opens them.
type Webhook struct {
	model.Model

	ID             int64
	ULID           string `db:"ulid"`
	OrganizationID int64
	CreatedBy      *int64
	Name           string
	URL            string `db:"url"`
	Host           string // all that is shown of the address
	Secret         string
	// OldSecret also signs until OldSecretUntil, for a system to change it without losing a message.
	OldSecret      *string
	OldSecretUntil *time.Time
	Events         db.JSON[[]string]
	Enabled        bool
	// GivenUp counts the deliveries that were given up, one after the other.
	GivenUp         int64
	LastDeliveredAt *time.Time
	LastError       *string
	// StoppedFor is why the server turned it off, or nil when nobody did or a person did.
	StoppedFor *string
	CreatedAt  time.Time
	UpdatedAt  time.Time

	Creator *User `model:"belongs_to,foreign_key=created_by"`
}

func (w *Webhook) SetOrganization(id int64) { w.OrganizationID = id }

func (w *Webhook) Creating(ctx context.Context) error {
	w.ULID = newULID(ctx)

	return nil
}

// The states of a WebhookDelivery.
const (
	DeliveryWaiting   = "waiting"
	DeliveryDelivered = "delivered"
	DeliveryGivenUp   = "failed"
)

// WebhookDelivery is one event on its way to a webhook.
type WebhookDelivery struct {
	model.Model

	ID             int64
	ULID           string `db:"ulid"`
	OrganizationID int64
	WebhookID      int64
	Event          string
	Body           string // as it is sent
	Status         string
	Attempts       int64
	HTTPStatus     *int64 `db:"http_status"`
	Error          *string
	NextAttemptAt  *time.Time
	DeliveredAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	Webhook *Webhook `model:"belongs_to"`
}

func (d *WebhookDelivery) SetOrganization(id int64) { d.OrganizationID = id }

func (d *WebhookDelivery) Creating(ctx context.Context) error {
	d.ULID = newULID(ctx)

	return nil
}

type WebhookSummary struct {
	ULID    string   `json:"ulid"`
	Name    string   `json:"name"`
	Host    string   `json:"host"` // the rest of the address may be a secret
	Events  []string `json:"events"`
	Enabled bool     `json:"enabled"`
	// StoppedFor says why the server turned it off: gone, or failing.
	StoppedFor      *string `json:"stoppedFor"`
	LastDeliveredAt *string `json:"lastDeliveredAt"`
	LastError       *string `json:"lastError"`
	// OldSecretUntil is until when the secret before this one signs too.
	OldSecretUntil *string `json:"oldSecretUntil"`
	CreatedAt      *string `json:"createdAt"`
	CreatedBy      *string `json:"createdBy"`
}

// Summary needs the creator loaded.
func (w *Webhook) Summary() WebhookSummary {
	summary := WebhookSummary{
		ULID: w.ULID, Name: w.Name, Host: w.Host, Events: w.Events.V, Enabled: w.Enabled, StoppedFor: w.StoppedFor,
		LastDeliveredAt: api.Time(w.LastDeliveredAt), LastError: w.LastError, OldSecretUntil: api.Time(w.OldSecretUntil), CreatedAt: api.Time(&w.CreatedAt),
	}
	if w.Creator != nil {
		summary.CreatedBy = &w.Creator.Name
	}

	return summary
}

type WebhookDeliverySummary struct {
	ULID          string  `json:"ulid"`
	Event         string  `json:"event"`
	Status        string  `json:"status"`
	Attempts      int64   `json:"attempts"`
	HTTPStatus    *int64  `json:"httpStatus"`
	Error         *string `json:"error"`
	NextAttemptAt *string `json:"nextAttemptAt"`
	DeliveredAt   *string `json:"deliveredAt"`
	CreatedAt     *string `json:"createdAt"`
	Body          string  `json:"body"`
}

func (d *WebhookDelivery) Summary() WebhookDeliverySummary {
	return WebhookDeliverySummary{
		d.ULID, d.Event, d.Status, d.Attempts, d.HTTPStatus, d.Error, api.Time(d.NextAttemptAt), api.Time(d.DeliveredAt),
		api.Time(&d.CreatedAt), d.Body,
	}
}
