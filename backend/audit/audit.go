// Package audit is the trail of what people did in an organization: who saw, downloaded,
// published, signed in, and changed what others may do. It is only added to. A line has names
// and counts, and never a value of the data, a password, a token or SQL.
package audit

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

// Subject is what something was done to.
type Subject struct {
	Kind string
	Ref  string // its public id
	Name string
}

// Details are names, counts and choices from a list. What the customers have in their
// databases does not go here, and neither does what somebody wrote in a filter.
type Details map[string]any

type origin struct {
	channel models.Channel
	address string
}

type key struct{}

// From returns the context of a request that came through a channel.
func From(ctx context.Context, channel models.Channel, address string) context.Context {
	return context.WithValue(ctx, key{}, origin{channel, address})
}

// Channel is the way that a request came in, or empty.
func Channel(ctx context.Context) models.Channel {
	from, _ := ctx.Value(key{}).(origin)

	return from.channel
}

// ByAssistant is for what the chat does for a person. A program that came through MCP is
// already known to be one.
func ByAssistant(ctx context.Context) context.Context {
	from, _ := ctx.Value(key{}).(origin)
	if from.channel != models.StudioChannel {
		return ctx
	}

	return From(ctx, models.AssistantChannel, from.address)
}

// ByPersonInStudio tells whether somebody is asking in the studio itself: not a program, the assistant,
// a key or the server.
func ByPersonInStudio(ctx context.Context) bool {
	from, known := ctx.Value(key{}).(origin)

	return known && from.channel == models.StudioChannel
}

// Record adds a line. The error matters: a change that cannot be written down is not made,
// so it belongs in the transaction of the change.
func Record(ctx context.Context, action models.AuditAction, subject Subject, details Details) error {
	from, known := ctx.Value(key{}).(origin)
	if !known {
		from.channel = models.ServerChannel
	}
	event := &models.AuditEvent{
		UserID: tenant.Author(ctx), Channel: from.channel, Action: action, CreatedAt: date.Now(ctx),
		SubjectKind: text(subject.Kind, 24), SubjectRef: text(subject.Ref, 64), SubjectName: text(subject.Name, 255),
		IPAddress: text(from.address, 45),
	}
	if event.UserID != nil {
		user, err := model.Query[models.User]().WhereEq("id", *event.UserID).First(ctx)
		if err != nil {
			return err
		}
		event.UserName = text(user.Name, 255)
		if user.Service && from.channel == models.StudioChannel {
			event.Channel = models.KeyChannel
		}
	}
	if len(details) > 0 {
		written, err := json.Marshal(details, json.Deterministic(true))
		if err != nil {
			return err
		}
		event.Details = new(string(written))
	}
	if err := tenant.Create(ctx, event); err != nil {
		return err
	}
	if told := webhooks.Of(action, subject.Kind); told != "" {
		about := webhooks.Subject{Kind: subject.Kind, ULID: subject.Ref, Name: subject.Name}
		if subject.Kind == Dashboard {
			about.URL = webhooks.Page(ctx, "/dashboards/"+subject.Ref)
		}
		webhooks.Emit(ctx, told, about, details)
	}

	return nil
}

// Change makes a change and writes it down, or does neither.
func Change(ctx context.Context, action models.AuditAction, subject Subject, details Details, change func(ctx context.Context) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}

		return Record(ctx, action, subject, details)
	})
}

// Viewed adds that somebody saw something, once for a while. Visitor tells apart the ones
// without an account. Not being able to is no reason to refuse what they came to see.
func Viewed(ctx context.Context, subject Subject, visitor string, details Details) {
	ctx = context.WithoutCancel(ctx)
	from, _ := ctx.Value(key{}).(origin)
	if window := services.From(ctx).Settings.Usage.Window; window > 0 {
		who := fmt.Sprintf("audit:%d:%s:%t:%s:%d:%s", tenant.Organization(ctx).ID, subject.Ref, details != nil, from.channel, tenant.UserID(ctx), visitor)
		if first, err := cache.Add(ctx, who, true, window); err == nil && !first {
			return
		}
	}
	if err := Record(ctx, models.ViewedAction, subject, details); err != nil {
		slog.ErrorContext(ctx, "Something somebody saw is missing from the audit trail.", "error", err)
	}
}

func text(value string, most int) *string {
	if value == "" {
		return nil
	}
	letters := []rune(value)

	return new(string(letters[:min(len(letters), most)]))
}

// The kinds of subject.
const (
	Dashboard  = "dashboard"
	Widget     = "widget"
	Dataset    = "dataset"
	DataSource = "data_source"
	Collection = "collection"
	Member     = "member"
	Group      = "group"
	Key        = "key"
	Webhook    = "webhook"
	Trail      = "audit"
	Theme      = "theme"
	Customer   = "customer"
	LakeTable  = "lake_table"
	Post       = "post"
	Profile    = "post_profile"
	AdAccount  = "ad_account"
	AdChange   = "ad_change"
	PostLink   = "post_link"
	LakePlan   = "lake_plan"
	Transform  = "transform"

	TransformPlan = "transform_plan"
	Home          = "organization"
	Study         = "study"
	Writing       = "writing"
	Snippet       = "snippet"
	Timeline      = "timeline"
)

func OfDashboard(d *models.Dashboard) Subject   { return Subject{Dashboard, d.ULID, d.Name} }
func OfWidget(w *models.Widget) Subject         { return Subject{Widget, w.ULID, w.Name} }
func OfDataset(d *models.Dataset) Subject       { return Subject{Dataset, d.ULID, d.Name} }
func OfDataSource(s *models.DataSource) Subject { return Subject{DataSource, s.ULID, s.Name} }
func OfCollection(c *models.Collection) Subject { return Subject{Collection, c.ULID, c.Name} }
func OfSnippet(s *models.SQLSnippet) Subject    { return Subject{Snippet, s.ULID, s.Name} }
func OfTimeline(t *models.Timeline) Subject     { return Subject{Timeline, t.ULID, t.Name} }
func OfUser(u *models.User) Subject             { return Subject{Member, u.ULID, u.Name} }
func OfGroup(g *models.AccessGroup) Subject     { return Subject{Group, g.ULID, g.Name} }
func OfCustomer(c *models.Customer) Subject     { return Subject{Customer, c.ULID, c.Name} }
func OfTheme(t *models.Theme) Subject           { return Subject{Theme, t.ULID, t.Name} }
func OfLakeTable(t *models.LakeTable) Subject   { return Subject{LakeTable, t.ULID, t.Label} }
func OfLakePlan(p *models.LakePlan) Subject     { return Subject{LakePlan, p.ULID, p.Choice.V.Label} }

func OfTransformPlan(p *models.TransformPlan) Subject {
	return Subject{TransformPlan, p.ULID, p.Wish.V.Label}
}

func OfTransform(t *models.Transform) Subject { return Subject{Transform, t.ULID, t.Label} }

func OfWriting(t *models.WriteTarget) Subject { return Subject{Writing, t.ULID, t.Name} }

func OfOrganization(ctx context.Context) Subject {
	home := tenant.Organization(ctx)

	return Subject{Home, home.ULID, home.Name}
}
