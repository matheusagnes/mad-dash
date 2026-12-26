// Package usage counts what people look at. Failing to count is never a reason to refuse
// what they asked for.
package usage

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/tenant"
)

// Reader is who looks. The ones without an account are told apart by the embed token or the
// public link that they came with.
type Reader struct {
	Channel  models.Channel
	EmbedJTI string
	LinkID   int64
}

// Studio is a member. The context says which.
var Studio = Reader{Channel: models.StudioChannel}

// meta is what is known of what they looked at, by the names that it is stored with.
func (r Reader) meta(dashboard *models.Dashboard) (*string, error) {
	meta := map[string]any{}
	if r.EmbedJTI != "" {
		meta["jti"] = r.EmbedJTI
	}
	if r.LinkID != 0 {
		meta["linkId"] = r.LinkID
	}
	if dashboard != nil {
		meta["dashboardId"] = dashboard.ULID
	}
	if len(meta) == 0 {
		return nil, nil
	}
	text, err := json.Marshal(meta, json.Deterministic(true))

	return new(string(text)), err
}

// Viewed counts somebody who opened a dashboard, once for a while.
func Viewed(ctx context.Context, dashboard *models.Dashboard, reader Reader) {
	settings := services.From(ctx).Settings.Usage
	if !settings.Enabled || ctx.Value(unseen{}) != nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if settings.Window > 0 {
		visitor := fmt.Sprint(reader.EmbedJTI, reader.LinkID)
		if user := tenant.UserID(ctx); user != 0 {
			visitor = fmt.Sprint("user ", user)
		}
		first, err := cache.Add(ctx, fmt.Sprintf("views:%d:%s:%s", dashboard.ID, reader.Channel, visitor), true, settings.Window)
		if err != nil {
			slog.WarnContext(ctx, "A view may be counted twice.", "error", err)
		} else if !first {
			return
		}
	}
	record(ctx, reader, nil, models.UsageEvent{Kind: "dashboard_view", SubjectType: models.DashboardKind, SubjectID: dashboard.ID})
}

type unseen struct{}

// WithoutViews is for a program: that it read a dashboard does not mean that the person
// looked at it.
func WithoutViews(ctx context.Context) context.Context { return context.WithValue(ctx, unseen{}, true) }

// Rendered counts a widget that was drawn, by itself or on a dashboard, and whether that
// cost a query.
func Rendered(ctx context.Context, widget *models.Widget, dashboard *models.Dashboard, reader Reader, cached bool, took time.Duration) {
	channel := string(reader.Channel)
	if reader.Channel == models.StudioChannel {
		channel = "render" // a preview is of the studio too
	}
	services.From(ctx).Metrics.Rendered(channel, cached, took)
	settings := services.From(ctx).Settings.Usage
	if !settings.Enabled {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if dashboard != nil {
		if err := served(ctx, dashboard, cached, took); err != nil {
			slog.WarnContext(ctx, "A render is missing from the statistics of the cache.", "error", err)
		}
	}
	if ctx.Value(unseen{}) != nil || rand.Float64() >= settings.Renders {
		return
	}
	record(ctx, reader, dashboard, models.UsageEvent{Kind: "widget_render", SubjectType: models.WidgetKind, SubjectID: widget.ID})
}

func record(ctx context.Context, reader Reader, on *models.Dashboard, event models.UsageEvent) {
	event.Channel, event.UserID, event.OccurredAt = reader.Channel, tenant.Author(ctx), date.Now(ctx)
	var err error
	if event.Meta, err = reader.meta(on); err == nil {
		err = tenant.Create(ctx, &event)
	}
	if err != nil {
		slog.WarnContext(ctx, "Something somebody looked at was not counted.", "error", err)
	}
}

// served adds to the day of the dashboard.
func served(ctx context.Context, dashboard *models.Dashboard, cached bool, took time.Duration) error {
	now := date.Now(ctx).UTC()
	day := db.Values{
		"organization_id": tenant.Organization(ctx).ID, "dashboard_id": dashboard.ID, "day": now.Format(time.DateOnly),
		"hits": 0, "misses": 1, "render_ms": took.Milliseconds(), "created_at": now, "updated_at": now,
	}
	if cached {
		day["hits"], day["misses"] = 1, 0
	}
	more := db.Values{"updated_at": now}
	for _, column := range []string{"hits", "misses", "render_ms"} {
		more[column] = db.Raw("dashboard_cache_stats."+column+" + ?", db.Excluded(column))
	}
	_, err := db.Table("dashboard_cache_stats").UpsertSet(ctx, []db.Values{day}, []string{"organization_id", "dashboard_id", "day"}, more)

	return err
}

// Renders is how many times each of some widgets was drawn since a moment. The history of
// queries counts too, because an installation may keep only a part of the renders.
func Renders(ctx context.Context, widgets []int64, since time.Time) (map[int64]int, error) {
	seen := map[int64]int{}
	count := func(query *db.Query, id string) error {
		counts, err := query.WhereEq("organization_id", tenant.Organization(ctx).ID).WhereIn(id, widgets).
			GroupBy(id).SelectRaw(id + " AS id, COUNT(*) AS total").Get[struct {
			ID    int64
			Total int
		}](ctx)
		for _, c := range counts {
			seen[c.ID] = max(seen[c.ID], c.Total)
		}

		return err
	}
	err := count(db.Table("usage_events").WhereEq("kind", "widget_render").WhereEq("subject_type", models.WidgetKind).
		Where("occurred_at", ">=", since), "subject_id")
	if err == nil {
		err = count(db.Table("query_runs").Where("created_at", ">=", since).Where("source", "!=", "warm"), "widget_id")
	}

	return seen, err
}
