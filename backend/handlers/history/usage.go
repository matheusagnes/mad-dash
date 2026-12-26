package history

import (
	"context"
	"io"
	"math"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/monitoring"
	"app/permissions"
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

// drawn is a card. The people are the ones with an account.
type drawn struct {
	ULID    *string `json:"ulid"`
	Name    *string `json:"name"`
	Renders int64   `json:"renders"`
	People  int64   `json:"people"`
	Deleted bool    `json:"deleted"`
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
	TopWidgets    []drawn     `json:"topWidgets"`
	// QuietMembers looked at nothing in these days, whatever else was asked.
	QuietMembers quietMembers `json:"quietMembers"`
	Channels     struct {
		Studio int64 `json:"studio"`
		Embed  int64 `json:"embed"`
		Public int64 `json:"public"`
	} `json:"channels"`
	CacheHealth []cached `json:"cacheHealth"`
}

// ShowUsage tells what people looked at in the last days, which are the
// ones of UTC.
func ShowUsage(r *web.Request) *web.Response {
	about, err := lookingAt(r)
	if err != nil {
		return web.Fail(err)
	}
	summary, err := summarize(r, about)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(summary)
}

// looking is the part of the use that somebody asks about.
type looking struct {
	days                    int
	from                    time.Time
	dashboard, user, widget *int64
	channel                 string
	may                     *permissions.Permissions
}

// sees tells whether the name of a dashboard is for who asks. What it counts goes on counting.
func (l *looking) sees(board *models.Dashboard) bool {
	return l.may.SeeContent(permissions.Place{Collection: board.CollectionID})
}

func (l *looking) seesCard(card *models.Widget) bool {
	return l.may.SeeContent(permissions.Place{Collection: card.CollectionID, Source: &card.DataSourceID})
}

func lookingAt(r *web.Request) (*looking, error) {
	data, err := read(r,
		input.F("days", "sometimes|integer|between:1,365"),
		input.F("dashboard", "sometimes|nullable|string|max:26"), input.F("widget", "sometimes|nullable|string|max:26"),
		input.F("user", "sometimes|nullable|string|max:26"),
		input.F("channel", "sometimes|nullable", input.In(string(models.StudioChannel), string(models.EmbedChannel), string(models.PublicChannel))),
	)
	if err != nil {
		return nil, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}
	about := &looking{channel: data.String("channel"), may: may}
	about.days, about.from = window(r, data, 30)
	if ulid := data.String("dashboard"); ulid != "" {
		board, err := tenant.WithTrash[models.Dashboard](r).WhereEq("ulid", ulid).First(r)
		if err == nil && !about.sees(&board) {
			err = api.NotFound()
		}
		if err != nil {
			return nil, err
		}
		about.dashboard = &board.ID
	}
	if ulid := data.String("widget"); ulid != "" {
		card, err := tenant.WithTrash[models.Widget](r).WhereEq("ulid", ulid).First(r)
		if err == nil && !about.seesCard(&card) {
			err = api.NotFound()
		}
		if err != nil {
			return nil, err
		}
		about.widget = &card.ID
	}
	if ulid := data.String("user"); ulid != "" {
		// Of the organization, or their ULID would tell that somebody has an account.
		member, err := tenant.Query[models.Membership](r).WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id")).First(r)
		if err != nil {
			return nil, err
		}
		about.user = &member.UserID
	}

	return about, nil
}

func (l *looking) events(ctx context.Context) *db.Query {
	query := db.Table("usage_events").WhereEq("organization_id", tenant.Organization(ctx).ID).Where("occurred_at", ">=", l.from)
	if l.dashboard != nil {
		query = query.WhereEq("subject_type", models.DashboardKind).WhereEq("subject_id", *l.dashboard)
	}
	if l.widget != nil {
		query = query.WhereEq("subject_type", models.WidgetKind).WhereEq("subject_id", *l.widget)
	}
	if l.user != nil {
		query = query.WhereEq("user_id", *l.user)
	}
	if l.channel != "" {
		query = query.WhereEq("channel", l.channel)
	}

	return query
}

func summarize(ctx context.Context, about *looking) (*usageSummary, error) {
	organization, days, from := tenant.Organization(ctx).ID, about.days, about.from
	events := func() *db.Query { return about.events(ctx) }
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
	perCard, err := events().WhereEq("kind", "widget_render").WhereEq("subject_type", models.WidgetKind).Select("subject_id").
		SelectRaw("COUNT(*) AS renders").SelectRaw("COUNT(DISTINCT user_id) AS people").GroupBy("subject_id").
		OrderByDesc("renders").OrderBy("subject_id").Limit(most).Get[struct{ SubjectID, Renders, People int64 }](ctx)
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
			one.Deleted = d.DeletedAt != nil
			if about.sees(d) {
				one.ULID, one.Name = &d.ULID, &d.Name
			}
		}
	}
	ofCards := make([]int64, len(perCard))
	for i, found := range perCard {
		ofCards[i] = found.SubjectID
	}
	cards, err := byID(ctx, tenant.WithTrash[models.Widget](ctx), ofCards, func(w *models.Widget) int64 { return w.ID })
	if err != nil {
		return nil, err
	}
	summary.TopWidgets = make([]drawn, len(perCard))
	for i, found := range perCard {
		one := &summary.TopWidgets[i]
		one.Renders, one.People, one.Deleted = found.Renders, found.People, true
		if w := cards[found.SubjectID]; w != nil {
			one.Deleted = w.DeletedAt != nil
			if about.seesCard(w) {
				one.ULID, one.Name = &w.ULID, &w.Name
			}
		}
	}
	if summary.QuietMembers, err = quiet(ctx, from); err != nil {
		return nil, err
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
			one.Deleted = d.DeletedAt != nil
			if about.sees(d) {
				one.ULID, one.Name = &d.ULID, &d.Name
			}
		}
	}

	return summary, nil
}

type quietMembers struct {
	Total int      `json:"total"`
	Items []person `json:"items"` // the first ones
}

func quiet(ctx context.Context, from time.Time) (quietMembers, error) {
	const listed = 50

	seen := db.Table("usage_events").WhereEq("organization_id", tenant.Organization(ctx).ID).Where("occurred_at", ">=", from).
		WhereNotNull("user_id").Select("user_id")
	members, err := tenant.People(ctx).WhereNull("deactivated_at").WhereNotIn("user_id", seen).With("user").OrderBy("id").Get(ctx)
	all := quietMembers{Total: len(members), Items: []person{}}
	for i := range members {
		if user := members[i].User; user != nil && len(all.Items) < listed {
			all.Items = append(all.Items, person{user.ULID, user.Name})
		}
	}

	return all, err
}

// UsageFile has each time that somebody looked at something, for whoever wants to count it in
// another way. It says who, and nothing of what they read.
func UsageFile(r *web.Request) *web.Response {
	const batch = 1000

	about, err := lookingAt(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := audit.Record(r, models.DownloadedAction, audit.Subject{Kind: "usage"}, audit.Details{"format": string(sheet.CSV)}); err != nil {
		return web.Fail(err)
	}
	name := sheet.FileName("usage-"+date.Now(r).UTC().Format(time.DateOnly), sheet.CSV)

	return web.StreamDownload(name, func(w io.Writer) error {
		to := sheet.NewWriter(w, sheet.CSV, "usage", nil)
		if err := to.Header([]string{"at", "kind", "name", "ulid", "channel", "person", "email"}); err != nil {
			return err
		}
		for after := int64(0); ; {
			some, err := about.events(r).Where("id", ">", after).OrderBy("id").Limit(batch).Get[models.UsageEvent](r)
			if err != nil {
				return err
			}
			names, people := monitoring.Names{}, []int64{}
			for i := range some {
				names.Want(some[i].SubjectType, some[i].SubjectID)
				if some[i].UserID != nil {
					people = append(people, *some[i].UserID)
				}
			}
			if err := names.Find(r); err != nil {
				return err
			}
			users, err := byID(r, model.Query[models.User](), people, func(u *models.User) int64 { return u.ID })
			if err != nil {
				return err
			}
			for i := range some {
				one, line := &some[i], make([]sheet.Cell, 7)
				line[0].Value, line[1].Value, line[4].Value = *api.Time(&one.OccurredAt), one.Kind, string(one.Channel)
				if about := names.Of(one.SubjectType, one.SubjectID); about != nil {
					line[2].Value, line[3].Value = about.Name, about.ULID
				}
				if one.UserID != nil && users[*one.UserID] != nil {
					line[5].Value, line[6].Value = users[*one.UserID].Name, users[*one.UserID].Email
				}
				if err := to.Row(line); err != nil {
					return err
				}
				after = one.ID
			}
			if len(some) < batch {
				return to.Close()
			}
		}
	}).WithHeader("Cache-Control", "private, no-store")
}
