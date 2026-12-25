package history

import (
	"context"
	"math"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/tenant"
)

type dayOfUse struct {
	Date    string `json:"date"`
	Views   int64  `json:"views"`
	Renders int64  `json:"renders"`
}

// viewed is a dashboard. One that was erased has no name left, only its numbers.
type viewed struct {
	ULID         *string `json:"ulid"`
	Name         *string `json:"name"`
	Views        int64   `json:"views"`
	LastViewedAt *string `json:"lastViewedAt"`
	Deleted      bool    `json:"deleted"`
}

type reader struct {
	ULID  *string `json:"ulid"`
	Name  *string `json:"name"`
	Views int64   `json:"views"`
}

type cached struct {
	ULID        *string `json:"ulid"`
	Name        *string `json:"name"`
	Hits        int64   `json:"hits"`
	Misses      int64   `json:"misses"`
	HitRate     float64 `json:"hitRate"`
	AvgRenderMS int64   `json:"avgRenderMs"`
	Deleted     bool    `json:"deleted"`
}

type usageTotals struct {
	DashboardViews int64 `json:"dashboardViews"`
	WidgetRenders  int64 `json:"widgetRenders"`
	ActiveUsers    int64 `json:"activeUsers"`
}

type usageSummary struct {
	Totals        usageTotals `json:"totals"`
	ByDay         []dayOfUse  `json:"byDay"`
	TopDashboards []viewed    `json:"topDashboards"`
	TopUsers      []reader    `json:"topUsers"`
	Channels      struct {
		Studio int64 `json:"studio"`
		Embed  int64 `json:"embed"`
		Public int64 `json:"public"`
	} `json:"channels"`
	CacheHealth []cached `json:"cacheHealth"`
}

// ShowUsage tells administrators what people looked at in the last days, which are the
// ones of UTC.
func ShowUsage(r *web.Request) *web.Response {
	data, err := read(r, input.F("days", "sometimes|integer|between:1,365"))
	if err != nil {
		return web.Fail(err)
	}
	days, from := window(r, data, 30)
	summary, err := summarize(r, days, from)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(summary)
}

func summarize(ctx context.Context, days int, from time.Time) (*usageSummary, error) {
	organization := tenant.Organization(ctx).ID
	events := func() *db.Query {
		return db.Table("usage_events").WhereEq("organization_id", organization).Where("occurred_at", ">=", from)
	}
	views := func() *db.Query { return events().WhereEq("kind", "dashboard_view") }
	summary := &usageSummary{ByDay: make([]dayOfUse, days)}

	perDay, err := events().SelectRaw(day(ctx, "occurred_at")+" AS day").Select("kind").SelectRaw("COUNT(*) AS amount").
		GroupBy("day", "kind").Get[struct {
		Day, Kind string
		Amount    int64
	}](ctx)
	if err != nil {
		return nil, err
	}
	at := map[string]*dayOfUse{}
	for i := range summary.ByDay {
		one := &summary.ByDay[i]
		one.Date = from.AddDate(0, 0, i).Format(time.DateOnly)
		at[one.Date] = one
	}
	for _, found := range perDay {
		one := at[found.Day]
		if one == nil {
			continue
		}
		if found.Kind == "dashboard_view" {
			one.Views, summary.Totals.DashboardViews = found.Amount, summary.Totals.DashboardViews+found.Amount
		} else {
			one.Renders, summary.Totals.WidgetRenders = found.Amount, summary.Totals.WidgetRenders+found.Amount
		}
	}

	people, err := events().WhereNotNull("user_id").SelectRaw("COUNT(DISTINCT user_id) AS amount").First[struct{ Amount int64 }](ctx)
	if err != nil {
		return nil, err
	}
	summary.Totals.ActiveUsers = people.Amount

	perChannel, err := events().Select("channel").SelectRaw("COUNT(*) AS amount").GroupBy("channel").Get[struct {
		Channel models.Channel
		Amount  int64
	}](ctx)
	if err != nil {
		return nil, err
	}
	for _, found := range perChannel {
		switch found.Channel {
		case models.StudioChannel:
			summary.Channels.Studio = found.Amount
		case models.EmbedChannel:
			summary.Channels.Embed = found.Amount
		case models.PublicChannel:
			summary.Channels.Public = found.Amount
		}
	}

	perDashboard, err := views().WhereEq("subject_type", models.DashboardKind).Select("subject_id").
		SelectRaw("COUNT(*) AS views").SelectRaw("MAX(occurred_at) AS latest").GroupBy("subject_id").
		OrderByDesc("views").OrderBy("subject_id").Limit(most).Get[struct {
		SubjectID, Views int64
		Latest           time.Time
	}](ctx)
	if err != nil {
		return nil, err
	}
	perUser, err := views().WhereNotNull("user_id").Select("user_id").SelectRaw("COUNT(*) AS views").GroupBy("user_id").
		OrderByDesc("views").OrderBy("user_id").Limit(most).Get[struct{ UserID, Views int64 }](ctx)
	if err != nil {
		return nil, err
	}
	perCache, err := db.Table("dashboard_cache_stats").WhereEq("organization_id", organization).
		Where("day", ">=", from.Format(time.DateOnly)).Select("dashboard_id").
		SelectRaw("SUM(hits) AS hits").SelectRaw("SUM(misses) AS misses").SelectRaw("SUM(render_ms) AS spent").GroupBy("dashboard_id").
		OrderByRaw("SUM(hits) + SUM(misses) DESC").OrderBy("dashboard_id").Limit(most).Get[struct {
		DashboardID, Hits, Misses, Spent int64
	}](ctx)
	if err != nil {
		return nil, err
	}

	var ofDashboards, ofUsers []int64
	for _, found := range perDashboard {
		ofDashboards = append(ofDashboards, found.SubjectID)
	}
	for _, found := range perCache {
		ofDashboards = append(ofDashboards, found.DashboardID)
	}
	for _, found := range perUser {
		ofUsers = append(ofUsers, found.UserID)
	}
	dashboards, err := byID(ctx, tenant.WithTrash[models.Dashboard](ctx), ofDashboards, func(d *models.Dashboard) int64 { return d.ID })
	if err != nil {
		return nil, err
	}
	users, err := byID(ctx, model.Query[models.User](), ofUsers, func(u *models.User) int64 { return u.ID })
	if err != nil {
		return nil, err
	}

	// What was erased still counts: only its name is lost.
	summary.TopDashboards = make([]viewed, len(perDashboard))
	for i, found := range perDashboard {
		one := &summary.TopDashboards[i]
		one.Views, one.LastViewedAt, one.Deleted = found.Views, api.Time(&found.Latest), true
		if d := dashboards[found.SubjectID]; d != nil {
			one.ULID, one.Name, one.Deleted = &d.ULID, &d.Name, d.DeletedAt != nil
		}
	}
	summary.TopUsers = make([]reader, len(perUser))
	for i, found := range perUser {
		summary.TopUsers[i].Views = found.Views
		if u := users[found.UserID]; u != nil {
			summary.TopUsers[i].ULID, summary.TopUsers[i].Name = &u.ULID, &u.Name
		}
	}
	summary.CacheHealth = make([]cached, len(perCache))
	for i, found := range perCache {
		one, all := &summary.CacheHealth[i], found.Hits+found.Misses
		one.Hits, one.Misses, one.HitRate, one.Deleted = found.Hits, found.Misses, share(found.Hits, all), true
		if all > 0 {
			one.AvgRenderMS = int64(math.Round(float64(found.Spent) / float64(all)))
		}
		if d := dashboards[found.DashboardID]; d != nil {
			one.ULID, one.Name, one.Deleted = &d.ULID, &d.Name, d.DeletedAt != nil
		}
	}

	return summary, nil
}
