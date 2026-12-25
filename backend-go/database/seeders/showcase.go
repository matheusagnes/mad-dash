package seeders

import (
	"context"
	_ "embed"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/content"
	"app/engine/rollup"
	"app/engine/schedule"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prepared"
	"app/services"
	"app/tenant"
	"app/timelines"
)

//go:embed showcase.mad-dash.json
var showcaseContent []byte

// showcase is the dashboard to show the product with. It has something of everything.
func showcase(ctx context.Context) error {
	if err := laravel.CallSeeder(ctx, "demo"); err != nil {
		return err
	}
	ctx, err := enter(ctx)
	if err != nil {
		return err
	}
	published, err := install(ctx, showcaseContent)
	if err != nil || len(published) == 0 {
		return err
	}
	board := published[0]
	if err := explain(ctx, board); err != nil {
		return err
	}
	if err := precompute(ctx, "Vendas (executivo)", "Receita por país e mês", rollup.Definition{
		Dimensions: []string{"country"}, Time: &rollup.Time{Field: "order_date", Grain: "month"}, Metrics: []string{"revenue", "orders"},
	}); err != nil {
		return err
	}
	if err := recommend(ctx, board); err != nil {
		return err
	}
	_, _, err = outside.Publicize(ctx, board, nil)

	return err
}

// explain writes down what happened along the time that the charts show.
func explain(ctx context.Context, board *models.Dashboard) error {
	t := &models.Timeline{
		Name: "Marcos do negócio", Description: new("Eventos que explicam as curvas deste dashboard."),
		Icon: models.TimelineIcon, Color: "var(--c-3)", DashboardID: &board.ID, CreatedBy: tenant.Author(ctx),
	}
	if err := tenant.Create(ctx, t); err != nil {
		return err
	}
	today := date.Now(ctx).UTC()
	for _, event := range []models.TimelineEvent{
		{
			Title: "Nova tabela de preços", Description: new("Reajuste médio de 8% na linha principal."),
			OccurredAt: time.Date(today.Year(), today.Month()-6, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			Title: "Campanha de fim de trimestre", Description: new("Duas semanas de frete grátis acima de R$ 300."),
			OccurredAt: time.Date(today.Year(), today.Month()-3, 10, 0, 0, 0, 0, time.UTC),
		},
	} {
		event.TimelineID, event.AllDay, event.CreatedBy = t.ID, true, tenant.Author(ctx)
		if err := tenant.Create(ctx, &event); err != nil {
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

// recommend gives the dashboard a badge, a star and the first place. The badge is for what
// is published, so it comes after.
func recommend(ctx context.Context, board *models.Dashboard) error {
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	subject, err := content.Resolve(ctx, may, models.DashboardKind, board.ULID)
	if err != nil {
		return err
	}
	if err := subject.Verify(ctx, new("Números conferidos com o fechamento contábil.")); err != nil {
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

	return db.Table("pinned_items").Insert(ctx, db.Values{
		"organization_id": tenant.Organization(ctx).ID, "subject_type": subject.Kind, "subject_id": subject.ID,
		"position": 0, "pinned_by": tenant.Author(ctx), "created_at": now, "updated_at": now,
	})
}
