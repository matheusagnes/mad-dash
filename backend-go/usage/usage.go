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

// Viewed counts somebody who opened a dashboard, once for a while. The visitor tells apart
// the ones who have no account.
func Viewed(ctx context.Context, dashboard *models.Dashboard, channel models.Channel, visitor string) {
	settings := services.From(ctx).Settings.Usage
	if !settings.Enabled {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if settings.Window > 0 {
		if user := tenant.UserID(ctx); user != 0 {
			visitor = fmt.Sprint("user ", user)
		}
		first, err := cache.Add(ctx, fmt.Sprintf("views:%d:%s:%s", dashboard.ID, channel, visitor), true, settings.Window)
		if err != nil {
			slog.WarnContext(ctx, "A view may be counted twice.", "error", err)
		} else if !first {
			return
		}
	}
	record(ctx, models.UsageEvent{
		Channel: channel, Kind: "dashboard_view", SubjectType: models.DashboardKind, SubjectID: dashboard.ID,
	})
}

// Rendered counts a widget that was drawn, by itself or on a dashboard, and whether that
// cost a query.
func Rendered(ctx context.Context, widget *models.Widget, dashboard *models.Dashboard, channel models.Channel, cached bool, took time.Duration) {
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
	if rand.Float64() >= settings.Renders {
		return
	}
	event := models.UsageEvent{Channel: channel, Kind: "widget_render", SubjectType: models.WidgetKind, SubjectID: widget.ID}
	if dashboard != nil {
		meta, err := json.Marshal(map[string]string{"dashboardId": dashboard.ULID})
		if err != nil {
			slog.WarnContext(ctx, "A render was not counted.", "error", err)

			return
		}
		event.Meta = new(string(meta))
	}
	record(ctx, event)
}

func record(ctx context.Context, event models.UsageEvent) {
	event.UserID, event.OccurredAt = tenant.Author(ctx), date.Now(ctx)
	if err := tenant.Create(ctx, &event); err != nil {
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
