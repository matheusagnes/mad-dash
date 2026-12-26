package notifications

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/deliveries"
	"app/engine/schedule"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

type subscription struct {
	ULID              string                  `json:"ulid"`
	Mode              string                  `json:"mode"`
	Insight           models.InsightOptions   `json:"insight"`
	Recipients        []string                `json:"recipients"`
	Channels          []string                `json:"channels"`
	Attachments       []string                `json:"attachments"`
	ScheduleKind      string                  `json:"scheduleKind"`
	Hour              int64                   `json:"hour"`
	Weekday           *int64                  `json:"weekday"`
	Monthday          *int64                  `json:"monthday"`
	Timezone          string                  `json:"timezone"`
	Enabled           bool                    `json:"enabled"`
	NeedsAccessReview bool                    `json:"needsAccessReview"` // whoever saved it can no longer have it sent
	LastSentAt        *string                 `json:"lastSentAt"`
	Delivery          *models.DeliveryOutcome `json:"delivery"`
	NextRunAt         *string                 `json:"nextRunAt"`
	CreatedAt         *string                 `json:"createdAt"`
	UpdatedAt         *string                 `json:"updatedAt"`
}

func presentSubscriptions(ctx context.Context, rows ...models.DashboardSubscription) ([]subscription, error) {
	var ids, people []int64
	for i := range rows {
		ids = append(ids, rows[i].ID)
		if user := rows[i].RunAsUserID; user != nil {
			people = append(people, *user)
		}
	}
	channels, err := subscriptionChannels.of(ctx, ids...)
	if err != nil {
		return nil, err
	}
	owners, err := deliveries.Owners(ctx, people)
	if err != nil {
		return nil, err
	}
	enforced, err := rowaccess.Enforced(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]subscription, len(rows))
	for i := range rows {
		row := &rows[i]
		to := destinations{channels: channels[row.ID]}
		next, err := deliveries.ScheduleOf(row).Next(date.Now(ctx))
		if err != nil {
			return nil, err
		}
		shown[i] = subscription{
			ULID: row.ULID, Mode: row.Mode, Insight: insightOf(row),
			Recipients: append([]string{}, row.Recipients.V...), Channels: to.ulids(), Attachments: attachmentsOf(row),
			ScheduleKind: row.ScheduleKind, Hour: row.Hour, Weekday: row.Weekday, Monthday: row.Monthday, Timezone: row.Timezone,
			Enabled: row.Enabled, NeedsAccessReview: orphan(owners, row.RunAsUserID, row.ExecutionBound),
			LastSentAt: api.Time(row.LastSentAt), Delivery: deliveries.ShowSubscription(ctx, enforced, row), NextRunAt: api.Time(&next),
			CreatedAt: api.Time(&row.CreatedAt), UpdatedAt: api.Time(&row.UpdatedAt),
		}
	}

	return shown, nil
}

func insightOf(row *models.DashboardSubscription) models.InsightOptions {
	if row.Insight == nil {
		return models.InsightOptions{Drill: true}
	}

	return row.Insight.V
}

func attachmentsOf(row *models.DashboardSubscription) []string {
	if row.Attachments == nil {
		return []string{}
	}

	return append([]string{}, row.Attachments.V...)
}

func IndexSubscriptions(r *web.Request) *web.Response {
	board, _, err := findDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	rows, err := tenant.Readable(r, tenant.Query[models.DashboardSubscription](r).WhereEq("dashboard_id", board.ID).OrderByDesc("created_at").OrderByDesc("id"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentSubscriptions(r, rows...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func StoreSubscription(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	row := models.DashboardSubscription{
		DashboardID: board.ID, Mode: "digest", Insight: &db.JSON[models.InsightOptions]{V: models.InsightOptions{Drill: true}},
		Attachments: &db.JSON[[]string]{V: []string{}}, Timezone: "UTC", Enabled: true, CreatedBy: tenant.Author(r),
	}

	return saveSubscription(r, &row, destinations{}, "required", api.Created)
}

func UpdateSubscription(r *web.Request) *web.Response {
	row, err := findSubscription(r)
	if err != nil {
		return web.Fail(err)
	}
	channels, err := subscriptionChannels.of(r, row.ID)
	if err != nil {
		return web.Fail(err)
	}

	return saveSubscription(r, row, destinations{row.Recipients.V, channels[row.ID]}, "sometimes", api.OK)
}

func DestroySubscription(r *web.Request) *web.Response {
	row, err := findSubscription(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, row, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.UserID(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// saveSubscription makes whoever saves it the one whose access it is sent with.
func saveSubscription(r *web.Request, row *models.DashboardSubscription, to destinations, presence string, answer func(any) *web.Response) *web.Response {
	formats := []sheet.Format{sheet.CSV, sheet.XLSX}
	data, err := read(r, append(destinationFields(r),
		input.F("attachments", "sometimes|array|max:2"),
		input.F("attachments.*", "required|string", oneOf(formats)),
		input.F("mode", "sometimes|string", input.In("digest", "insight")),
		input.F("insight", "sometimes|array"),
		input.F("insight.drill", "sometimes|boolean"),
		input.F("scheduleKind", presence+"|string", oneOf([]schedule.Kind{schedule.Daily, schedule.Weekly, schedule.Monthly})),
		input.F("hour", presence+"|integer|between:0,23"),
		input.F("weekday", "sometimes|nullable|integer|between:0,6"),
		input.F("monthday", "sometimes|nullable|integer|between:1,31"),
		input.F("timezone", "sometimes|string|max:64"),
		input.F("enabled", "sometimes|boolean"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	if err := to.change(r, data, "A subscription"); err != nil {
		return web.Fail(err)
	}
	row.Recipients.V = to.recipients
	if data.Has("attachments") {
		sent, chosen := data.Strings("attachments"), []string{}
		for _, format := range formats {
			if slices.Contains(sent, string(format)) {
				chosen = append(chosen, string(format))
			}
		}
		if len(chosen) > 0 {
			if err := permissions.MustDownload(r); err != nil {
				return web.Fail(err)
			}
		}
		row.Attachments = &db.JSON[[]string]{V: chosen}
	}
	if data.Has("mode") {
		row.Mode = data.String("mode")
	}
	if data.Has("insight") {
		row.Insight = &db.JSON[models.InsightOptions]{V: models.InsightOptions{Drill: !data.Has("insight.drill") || data.Bool("insight.drill")}}
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	if err := follow(data, row); err != nil {
		return web.Fail(err)
	}
	row.RunAsUserID, row.ExecutionBound, row.LastDelivery = tenant.Author(r), true, nil
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := saveRow(ctx, row, row.ID); err != nil {
			return err
		}

		return subscriptionChannels.store(ctx, row.ID, to.channels)
	})
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentSubscriptions(r, *row)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

// follow changes when it is sent. A day that the kind does not use is forgotten.
func follow(data input.Data, row *models.DashboardSubscription) error {
	if data.Has("scheduleKind") {
		row.ScheduleKind = data.String("scheduleKind")
	}
	if hour := data.IntOrNil("hour"); hour != nil {
		row.Hour = *hour
	}
	if data.Has("weekday") {
		row.Weekday = data.IntOrNil("weekday")
	}
	if data.Has("monthday") {
		row.Monthday = data.IntOrNil("monthday")
	}
	if data.Has("timezone") {
		row.Timezone = data.String("timezone")
	}
	when := deliveries.ScheduleOf(row)
	if err := when.Check(); err != nil {
		if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
			return api.Fail(http.StatusUnprocessableEntity, api.SubscriptionScheduleInvalid, wrong.Message, map[string]string{"field": wrong.Field})
		}

		return err
	}
	if when.Weekday == nil {
		row.Weekday = nil
	}
	if when.Monthday == nil {
		row.Monthday = nil
	}

	return nil
}

func findDashboard(r *web.Request) (*models.Dashboard, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	board, err := content.Find[models.Dashboard](r, may, r.PathValue("dashboard"))

	return board, may, err
}

func editableDashboard(r *web.Request) (*models.Dashboard, error) {
	board, may, err := findDashboard(r)
	if err != nil {
		return nil, err
	}

	return board, may.MustEditContent(permissions.Place{Collection: board.CollectionID})
}

func findSubscription(r *web.Request) (*models.DashboardSubscription, error) {
	board, err := editableDashboard(r)
	if err != nil {
		return nil, err
	}
	found, err := tenant.Query[models.DashboardSubscription](r).WhereEq("dashboard_id", board.ID).WhereEq("ulid", r.PathValue("subscription")).First(r)

	return &found, err
}
