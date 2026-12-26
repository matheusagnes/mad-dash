// Package timelines finds the events that explain a chart, and who may see and change them.
package timelines

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/content"
	"app/customers"
	"app/engine/block"
	"app/engine/timeline"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

// Create stores a new timeline. Without a slug, it gets one of its name.
func Create(ctx context.Context, t *models.Timeline) error {
	if t.Slug != "" {
		return tenant.Create(ctx, t)
	}

	return tenant.CreateWithSlug(ctx, "timelines", t.Name, "timeline", func(ctx context.Context, slug string) error {
		t.Slug = slug

		return tenant.Create(ctx, t)
	})
}

// Query reads the timelines that the member may know of. One that is about a dashboard or
// a model is as secret as it is, and waits in the dark while that is in the trash.
func Query(ctx context.Context, may *permissions.Permissions) *model.Builder[models.Timeline] {
	return about[models.Dataset](ctx, may, "dataset_id", about[models.Dashboard](ctx, may, "dashboard_id", tenant.Query[models.Timeline](ctx)))
}

func about[M any](ctx context.Context, may *permissions.Permissions, column string, query *model.Builder[models.Timeline]) *model.Builder[models.Timeline] {
	return query.WhereGroup(func(q *model.Builder[models.Timeline]) *model.Builder[models.Timeline] {
		return q.WhereNull(column).OrWhereGroup(func(q *model.Builder[models.Timeline]) *model.Builder[models.Timeline] {
			return q.WhereIn(column, content.Query[M](ctx, may).Select("id"))
		})
	})
}

// Events reads the events of the timelines that the member may know of.
func Events(ctx context.Context, may *permissions.Permissions) *model.Builder[models.TimelineEvent] {
	return tenant.Query[models.TimelineEvent](ctx).WhereIn("timeline_id", Query(ctx, may).Select("id"))
}

// MustEdit refuses whoever may not change what the timeline is about. It needs the
// dashboard and the model loaded.
func MustEdit(may *permissions.Permissions, t *models.Timeline) error {
	if t.Dashboard != nil {
		if err := may.MustEditContent(permissions.Place{Collection: t.Dashboard.CollectionID}); err != nil {
			return err
		}
	}
	if t.Dataset != nil {
		return may.MustEditContent(permissions.Place{Collection: t.Dataset.CollectionID, Source: &t.Dataset.DataSourceID})
	}

	return nil
}

// Changed marks that there is something new to draw. It goes in the same transaction.
func Changed(ctx context.Context) error {
	_, err := model.Query[models.Organization]().WhereEq("id", tenant.Organization(ctx).ID).
		Update(ctx, db.Values{"timelines_epoch": db.Raw("COALESCE(timelines_epoch, 0) + 1")})

	return err
}

// most events are read for one chart. It may not show all of them.
const most = 5000

// Annotate returns the block with the events that happened along its time axis. The
// dashboard it is shown in and the model it reads are nil when there is none. The events
// are the ones of now, so they go on what is about to be shown, never on what is kept.
func Annotate(ctx context.Context, b block.Block, dashboard *models.Dashboard, dataset *int64) (block.Block, error) {
	organization := tenant.Organization(ctx)
	if organization.TimelinesEpoch == nil {
		return b, nil
	}
	axis := timeline.AxisOf(b)
	if axis == nil {
		return b, nil
	}

	var customer *models.Customer
	if dashboard != nil && dashboard.Timelines == nil {
		var err error
		if customer, err = customers.Of(ctx, dashboard.CollectionID); err != nil {
			return nil, err
		}
	}
	drawn := tenant.Query[models.Timeline](ctx).WhereEq("archived", false).
		WhereGroup(func(q *model.Builder[models.Timeline]) *model.Builder[models.Timeline] {
			if customer != nil {
				// What happened to the organization, or to another customer, is not for this one
				// unless somebody chose it for the dashboard.
				return q.WhereEq("dashboard_id", dashboard.ID)
			}
			q = q.WhereRaw("(dashboard_id IS NULL AND dataset_id IS NULL)")
			if dashboard != nil {
				q = q.OrWhereEq("dashboard_id", dashboard.ID)
			}
			if dataset != nil {
				q = q.OrWhereEq("dataset_id", *dataset)
			}

			return q
		})
	if dashboard != nil && dashboard.Timelines != nil {
		var chosen []string // nil, from null, is for all of them
		if err := json.Unmarshal([]byte(*dashboard.Timelines), &chosen); err != nil {
			return nil, fmt.Errorf("the timelines of dashboard %d: %w", dashboard.ID, err)
		}
		if chosen != nil {
			drawn = drawn.WhereIn("ulid", chosen)
		}
	}
	from, to := axis.Between()
	found, err := tenant.Query[models.TimelineEvent](ctx).
		WhereIn("timeline_id", drawn.Select("id")).WhereBetween("occurred_at", from, to).
		With("timeline").OrderBy("occurred_at").OrderBy("id").Limit(most).Get(ctx)
	if err != nil {
		return nil, err
	}
	zone, err := organization.Clock()
	if err != nil {
		return nil, err
	}

	events := make([]timeline.Event, len(found))
	for i, e := range found {
		events[i] = timeline.Event{At: e.OccurredAt, Event: block.Event{
			ID: e.ULID, Title: e.Title, AllDay: e.AllDay, Timeline: e.Timeline.Name,
			Icon: cmp.Or(value(e.Icon), e.Timeline.Icon), Color: cmp.Or(value(e.Color), e.Timeline.Color), Description: value(e.Description),
		}}
	}

	return axis.Mark(b, events, zone, services.From(ctx).Settings.TimelineEvents), nil
}

func value(text *string) string {
	if text == nil {
		return ""
	}

	return *text
}
