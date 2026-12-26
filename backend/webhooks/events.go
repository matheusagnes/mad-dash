// Package webhooks tells other systems what happens in an organization: who published a
// dashboard, that a file is ready, that an alert went off. A message has names and never a
// value of the data. It is signed, tried again for a day, and its history is kept for a while.
package webhooks

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/models"
	"app/services"
	"app/tenant"
)

// The events. Others know them by these names, so they do not change.
const (
	DashboardCreated   = "dashboard.created"
	DashboardPublished = "dashboard.published"
	DashboardViewed    = "dashboard.viewed"
	DashboardDeleted   = "dashboard.deleted"
	LinkOpened         = "dashboard.link_opened"
	LinkClosed         = "dashboard.link_closed"
	FileReady          = "file.ready"
	FileFailed         = "file.failed"
	FileDownloaded     = "file.downloaded"
	SubscriptionSent   = "subscription.sent"
	AlertTriggered     = "alert.triggered"
	AccountConnected   = "account.connected"
	MemberAdded        = "member.added"
	MemberRemoved      = "member.removed"
	PostCreated        = "post.created"
	PostChanged        = "post.changed"
	PostApproved       = "post.approved"
	PostScheduled      = "post.scheduled"
	PostPublished      = "post.published"
	PostFailed         = "post.failed" // or nobody knows whether it is out
	PostDeleted        = "post.deleted"

	// Tested is only sent when somebody asks for it, whatever the events of the webhook.
	Tested = "webhook.test"
)

// Events are the ones to choose from, in the order that people read them.
var Events = []string{
	DashboardCreated, DashboardPublished, DashboardViewed, DashboardDeleted, LinkOpened, LinkClosed,
	FileReady, FileFailed, FileDownloaded, SubscriptionSent, AlertTriggered, AccountConnected, MemberAdded, MemberRemoved,
	PostCreated, PostChanged, PostApproved, PostScheduled, PostPublished, PostFailed, PostDeleted,
}

var resources = map[string]string{
	DashboardCreated: models.DashboardsResource, DashboardPublished: models.DashboardsResource,
	DashboardViewed: models.DashboardsResource, DashboardDeleted: models.DashboardsResource,
	LinkOpened: models.SharingResource, LinkClosed: models.SharingResource,
	FileReady: models.FilesResource, FileFailed: models.FilesResource, FileDownloaded: models.FilesResource,
	SubscriptionSent: models.DeliveriesResource, AlertTriggered: models.DeliveriesResource,
	AccountConnected: models.SourcesResource,
	MemberAdded:      models.OrganizationResource, MemberRemoved: models.OrganizationResource,
	PostCreated: models.PostsResource, PostChanged: models.PostsResource, PostApproved: models.PostsResource, PostScheduled: models.PostsResource,
	PostPublished: models.PostsResource, PostFailed: models.PostsResource, PostDeleted: models.PostsResource,
}

// Missing is what a key has to have been given to hear about some events, and was not, or "".
// Without it, a key for webhooks alone would read what happens in every other part.
func Missing(user *models.User, events []string) string {
	for _, event := range events {
		if scope := resources[event] + models.ReadsScope; !user.MayUse(scope) {
			return scope
		}
	}

	return ""
}

// trail are the lines of the audit trail that are events too. The ones about a dashboard say
// so, because the trail has the same action for other kinds.
var trail = map[models.AuditAction]struct{ event, only string }{
	models.ViewedAction:     {DashboardViewed, "dashboard"},
	models.PublishedAction:  {DashboardPublished, "dashboard"},
	models.LinkOpened:       {LinkOpened, "dashboard"},
	models.LinkClosed:       {LinkClosed, "dashboard"},
	models.DownloadedAction: {FileDownloaded, ""},
	models.SentAction:       {SubscriptionSent, ""},
	models.MemberAdded:      {MemberAdded, ""},
	models.MemberRemoved:    {MemberRemoved, ""},
}

// Of is the event of a line of the audit trail, or "".
func Of(action models.AuditAction, kind string) string {
	if found, ok := trail[action]; ok && (found.only == "" || found.only == kind) {
		return found.event
	}

	return ""
}

// Subject is what an event is about.
type Subject struct {
	Kind string `json:"kind"`
	ULID string `json:"ulid"`
	Name string `json:"name"`
	// URL opens it in the studio, or gives the file.
	URL string `json:"url,omitzero"`
}

type message struct {
	ID           string         `json:"id"` // the same each time that it is tried
	Event        string         `json:"event"`
	CreatedAt    time.Time      `json:"createdAt"`
	Organization thing          `json:"organization"`
	By           *actor         `json:"by"` // null for a visitor, or for the server
	Subject      Subject        `json:"subject"`
	Customer     *thing         `json:"customer"` // whose the subject is, or null for the organization
	Details      map[string]any `json:"details"`
}

type thing struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type actor struct {
	Kind string `json:"kind"` // person or key
	thing
}

// Emit tells the webhooks that wait for an event. What happened already happened, so a
// problem here is only written in the log. It is often inside the transaction of what
// happened, which PostgreSQL would refuse to finish after an error of one of its queries: this
// has a transaction inside of that one, which goes away alone. The queue hears of the
// messages when the one outside ends.
func Emit(ctx context.Context, event string, subject Subject, details map[string]any) {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		found, err := tenant.Query[models.Webhook](ctx).WhereEq("enabled", true).Get(ctx)
		if err != nil {
			return err
		}
		found = slices.DeleteFunc(found, func(w models.Webhook) bool { return !slices.Contains(w.Events.V, event) })
		if len(found) == 0 {
			return nil
		}
		by, err := author(ctx)
		if err != nil {
			return err
		}
		customer, err := customerOf(ctx, subject)
		if err != nil {
			return err
		}
		for i := range found {
			if err := send(ctx, &found[i], event, by, subject, customer, details); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "A webhook was not told of an event.", "event", event, "error", err)
	}
}

func author(ctx context.Context) (*actor, error) {
	id := tenant.Author(ctx)
	if id == nil {
		return nil, nil
	}
	user, err := model.Query[models.User]().WhereEq("id", *id).First(ctx)
	if err != nil {
		return nil, err
	}
	by := &actor{"person", thing{user.ULID, user.Name}}
	if user.Service {
		by.Kind = "key"
	}

	return by, nil
}

// send leaves the message of an event for the queue.
func send(ctx context.Context, webhook *models.Webhook, event string, by *actor, subject Subject, customer *thing, details map[string]any) error {
	delivery, err := write(ctx, webhook, event, by, subject, customer, details)
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, Deliver{delivery.ID})

	return err
}

func write(ctx context.Context, webhook *models.Webhook, event string, by *actor, subject Subject, customer *thing, details map[string]any) (*models.WebhookDelivery, error) {
	home, now := tenant.Organization(ctx), date.Now(ctx)
	if details == nil {
		details = map[string]any{}
	}
	// Whole seconds, or a database that rounds them could say that its time has not come.
	delivery := &models.WebhookDelivery{WebhookID: webhook.ID, Event: event, Status: models.DeliveryWaiting, NextAttemptAt: new(now.Truncate(time.Second))}
	if err := tenant.Create(ctx, delivery); err != nil {
		return nil, err
	}
	body, err := json.Marshal(message{
		delivery.ULID, event, now.UTC().Truncate(time.Second), thing{home.ULID, home.Name}, by, subject, customer, details,
	}, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	delivery.Body = string(body)

	return delivery, model.Save(ctx, delivery)
}

// Page is the address of something in the studio.
func Page(ctx context.Context, path string) string {
	return services.From(ctx).Settings.StudioURL + path
}
