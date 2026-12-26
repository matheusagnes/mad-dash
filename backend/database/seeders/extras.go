package seeders

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/content"
	"app/engine/rollup"
	"app/engine/schedule"
	"app/models"
	"app/permissions"
	"app/prepared"
	"app/services"
	"app/tenant"
	"app/timelines"
)

// event is something that happened some months ago.
type event struct {
	months, day  int
	title, about string
}

// explain writes down what happened along the time that the charts show.
func explain(ctx context.Context, board *models.Dashboard, name, about string, events []event) error {
	t := &models.Timeline{
		Name: name, Description: &about, Icon: models.TimelineIcon, Color: "var(--c-3)", DashboardID: &board.ID, CreatedBy: tenant.Author(ctx),
	}
	if err := tenant.Create(ctx, t); err != nil {
		return err
	}
	today := date.Now(ctx).UTC()
	for _, e := range events {
		if err := tenant.Create(ctx, &models.TimelineEvent{
			TimelineID: t.ID, Title: e.title, Description: &e.about, AllDay: true, CreatedBy: tenant.Author(ctx),
			OccurredAt: time.Date(today.Year(), today.Month()-time.Month(e.months), e.day, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			return err
		}
	}

	return timelines.Changed(ctx)
}

// precompute gives a model a copy and a rollup, which answer its cards. They are only
// configured where the installation makes none.
func precompute(ctx context.Context, dataset, name string, definition rollup.Definition) error {
	row, err := tenant.Query[models.Dataset](ctx).WhereEq("name", dataset).OrderByDesc("id").First(ctx)
	if err != nil {
		return err
	}
	if err := prepared.Configure(ctx, &row, &schedule.Schedule{Kind: schedule.Daily, Hour: 4, Timezone: "UTC"}); err != nil {
		return err
	}
	opened, err := prepared.Open(ctx, &row)
	if err != nil {
		return err
	}
	added, err := opened.AddRollup(ctx, name, definition, schedule.Schedule{Kind: schedule.Daily, Hour: 5, Timezone: "UTC"})
	if err != nil || !services.From(ctx).Settings.Copies.Enabled {
		return err
	}
	if err := opened.Copy(ctx); err != nil {
		return err
	}

	return opened.Rollup(ctx, added)
}

// recommend gives the dashboard a badge, a star and a place in the home. The badge is for what
// is published, so it comes after.
func recommend(ctx context.Context, board *models.Dashboard, checked string) error {
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	subject, err := content.Resolve(ctx, may, models.DashboardKind, board.ULID)
	if err != nil {
		return err
	}
	if err := subject.Verify(ctx, &checked); err != nil {
		return err
	}
	now := date.Now(ctx)
	_, err = db.Table("favorites").InsertOrIgnore(ctx, db.Values{
		"organization_id": tenant.Organization(ctx).ID, "user_id": tenant.UserID(ctx),
		"subject_type": subject.Kind, "subject_id": subject.ID, "created_at": now,
	})
	if err != nil {
		return err
	}
	pinned, err := db.Table("pinned_items").WhereEq("organization_id", tenant.Organization(ctx).ID).Count(ctx)
	if err != nil {
		return err
	}

	return db.Table("pinned_items").Insert(ctx, db.Values{
		"organization_id": tenant.Organization(ctx).ID, "subject_type": subject.Kind, "subject_id": subject.ID,
		"position": pinned, "pinned_by": tenant.Author(ctx), "created_at": now, "updated_at": now,
	})
}
