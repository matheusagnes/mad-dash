// Package samples makes the example of a small business: a real database, with models and a
// dashboard that people may change like any other.
package samples

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/catalog"
	"app/engine/kit"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/sources"
	"app/tenant"
)

type Sample struct {
	Source    *models.DataSource
	Dataset   *models.Dataset
	Dashboard *models.Dashboard
	Created   bool
}

// registered are the ids of an example, in the settings of the organization. Names and
// addresses would not do: people change them, and may have others like them.
type registered struct {
	Source    int64 `json:"source"`
	Dataset   int64 `json:"model"`
	Dashboard int64 `json:"dashboard"`
	// Areas are the dashboards of the kits, by their names.
	Areas map[string]int64 `json:"areas,omitzero"`
}

const setting = "business_sample"

// Find gives the example of the organization when it has one and all of it is open to the
// member, and nil otherwise.
func Find(ctx context.Context, may *permissions.Permissions) (*Sample, error) {
	sample, err := find(ctx, tenant.Organization(ctx))
	if err != nil || sample == nil || !sample.open(may) {
		return nil, err
	}

	return sample, nil
}

func find(ctx context.Context, organization *models.Organization) (*Sample, error) {
	ids, err := registeredIn(organization)
	if err != nil {
		return nil, err
	}
	source, err := sourceOf(ctx, ids)
	if source == nil {
		return nil, err
	}
	dataset, err := one(tenant.Query[models.Dataset](ctx).WhereEq("id", ids.Dataset).WhereEq("data_source_id", ids.Source).First(ctx))
	if dataset == nil {
		return nil, err
	}
	board, err := one(tenant.Query[models.Dashboard](ctx).WhereEq("id", ids.Dashboard).First(ctx))
	if board == nil {
		return nil, err
	}

	return &Sample{Source: source, Dataset: dataset, Dashboard: board}, nil
}

func registeredIn(organization *models.Organization) (registered, error) {
	var ids registered
	settings, err := settingsOf(organization)
	if err != nil {
		return ids, err
	}
	written, _ := settings.Get(setting)
	text, err := json.Marshal(written)
	if err != nil {
		return ids, err
	}
	if json.Unmarshal(text, &ids) != nil {
		return registered{}, nil
	}

	return ids, nil
}

func sourceOf(ctx context.Context, ids registered) (*models.DataSource, error) {
	return one(tenant.Query[models.DataSource](ctx).WhereEq("id", ids.Source).First(ctx))
}

func settingsOf(organization *models.Organization) (*ordered.Map, error) {
	if organization.Settings == nil {
		return &ordered.Map{}, nil
	}
	written, err := ordered.Decode([]byte(*organization.Settings))
	if settings, ok := written.(*ordered.Map); ok {
		return settings, nil
	}

	return &ordered.Map{}, err
}

func one[M any](found M, err error) (*M, error) {
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

func (s *Sample) open(may *permissions.Permissions) bool {
	return may.SeeContent(permissions.Place{Collection: s.Dataset.CollectionID, Source: &s.Dataset.DataSourceID}) &&
		may.SeeContent(permissions.Place{Collection: s.Dashboard.CollectionID})
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return !errors.Is(err, fs.ErrNotExist)
}

// Install makes the example, or gives the one that is there, as people left it.
func Install(ctx context.Context, databases *sources.Databases, may *permissions.Permissions, locale string) (*Sample, error) {
	var sample *Sample
	var written *string
	err := db.Transaction(ctx, func(ctx context.Context) (err error) {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Another request may have made one since the organization was read.
		organization, err := model.Query[models.Organization]().WhereEq("id", tenant.Organization(ctx).ID).First(ctx)
		if err != nil {
			return err
		}
		if sample, err = find(ctx, &organization); err != nil {
			return err
		}
		if sample != nil {
			if !sample.open(may) {
				return api.NotFound()
			}

			return databases.Check(ctx, sample.Source)
		}
		ids, err := registeredIn(&organization)
		if err != nil {
			return err
		}
		source, undo, err := open(ctx, databases, may, ids, locale)
		if err != nil {
			return err
		}
		defer func() {
			if err != nil {
				undo()
			}
		}()
		if sample, err = build(ctx, source, locale); err != nil {
			return err
		}
		ids.Source, ids.Dataset, ids.Dashboard = sample.Source.ID, sample.Dataset.ID, sample.Dashboard.ID
		written, err = register(ctx, &organization, ids)

		return err
	})
	if err == nil && written != nil {
		tenant.Organization(ctx).Settings = written // for whoever looks for it in this request
	}

	return sample, err
}

// open gives the database of the example, and makes it when there is none. If what comes next fails,
// undo takes away the file that was made.
func open(ctx context.Context, databases *sources.Databases, may *permissions.Permissions, ids registered, locale string) (_ *models.DataSource, undo func(), err error) {
	undo = func() {}
	source, err := sourceOf(ctx, ids)
	if err != nil {
		return nil, undo, err
	}
	if source != nil {
		if !may.See(models.DataSourceSubject, source.ID) {
			return nil, undo, api.NotFound()
		}

		return source, undo, databases.Check(ctx, source)
	}
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return nil, undo, err
	}
	path := databases.SampleFile(ctx)
	source = &models.DataSource{
		Name: textsOf(locale).source, Engine: "sqlite", Mode: "direct", Database: &path, ReadOnly: true, Status: "ok", CreatedBy: tenant.Author(ctx),
	}
	if !exists(path) {
		if err := Write(ctx, path, example); err != nil {
			return nil, undo, err
		}
		undo = func() { os.Remove(path) }
		defer func() {
			if err != nil {
				undo()
			}
		}()
	}
	if err := databases.Check(ctx, source); err != nil {
		return nil, undo, err
	}
	if err := tenant.Create(ctx, source); err != nil {
		return nil, undo, err
	}
	_, err = databases.Schema(ctx, source, true)

	return source, undo, err
}

func register(ctx context.Context, organization *models.Organization, ids registered) (*string, error) {
	settings, err := settingsOf(organization)
	if err != nil {
		return nil, err
	}
	settings.Set(setting, ids)
	written, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}

	return new(string(written)), model.Update(ctx, organization, db.Values{"settings": string(written)})
}

func textsOf(locale string) labels {
	if text, ok := languages[locale]; ok {
		return text
	}

	return languages["en"]
}

func build(ctx context.Context, source *models.DataSource, locale string) (*Sample, error) {
	text := textsOf(locale)
	sales, salesPlan, err := kitOver(ctx, source, "orders", text.salesModel, text.salesAbout, kit.Choices{
		Kit: kit.Sales, Date: "order_date", Value: "total", Group: "seller", Status: "status", StatusValue: "paid",
		Currency: "BRL", Locale: locale, Labels: text.sales,
	})
	if err != nil {
		return nil, err
	}
	receivables, receivablesPlan, err := kitOver(ctx, source, "receivables", text.receivablesModel, text.receivableAbout, kit.Choices{
		Kit: kit.Receivables, Date: "due_date", Value: "balance", Group: "customer", Currency: "BRL", Locale: locale, Labels: text.receivables,
	})
	if err != nil {
		return nil, err
	}

	// The dates do not move, so that the numbers are always the ones that the texts say.
	day := func(op, day string) enginemodel.Filter {
		return enginemodel.Filter{Field: "kit_date", Op: op, Value: day}
	}
	august := []enginemodel.Filter{day(">=", "2026-08-01"), day("<", "2026-09-01")}
	overdue := day("<", "2026-09-01") // what is due on the day of the example is not late
	numbers, trend, sellers := salesPlan.Cards[0], salesPlan.Cards[1], salesPlan.Cards[2]
	late, customers := receivablesPlan.Cards[0], receivablesPlan.Cards[2]
	goal := kit.Card{Name: text.goal, Spec: &widget.Spec{
		Kind:  widget.Model,
		Query: &sqlgen.Question{Metrics: []string{"kit_sum"}, Filters: trend.Spec.Query.Filters},
		Goal:  &widget.Goal{Field: "kit_date", From: "2026-08-01", To: "2026-08-31", Target: 6000},
		Display: widget.Display{Type: widget.Gauge, Style: widget.Style{
			Title: text.goal, Format: &enginemodel.Format{Kind: "currency", Currency: "BRL"},
		}},
	}}
	narrow := func(card kit.Card, by ...enginemodel.Filter) {
		card.Spec.Query.Filters = slices.Concat(card.Spec.Query.Filters, by)
	}
	narrow(numbers, august...)
	narrow(sellers, august...)
	narrow(late, overdue)
	narrow(customers, overdue)
	for _, card := range []*kit.Card{&trend, &goal, &sellers, &customers} {
		card.Width, card.Height = 6, 5
	}

	cards := []kit.Card{numbers, trend, goal, late, sellers, customers}
	ulids := make([]string, len(cards))
	for i, card := range cards {
		dataset, plan := sales, salesPlan
		if i == 3 || i == 5 {
			dataset, plan = receivables, receivablesPlan
		}
		if card.Spec.Display.Style.ReaderNotes, err = kit.Explain(card.Spec, &plan.Definition, locale, text.source); err != nil {
			return nil, err
		}
		w, err := boards.FromCard(ctx, card, dataset, source)
		if err != nil {
			return nil, err
		}
		w.Description, w.CreatedBy = dataset.Description, tenant.Author(ctx)
		if err := tenant.Create(ctx, w); err != nil {
			return nil, err
		}
		ulids[i] = w.ULID
	}
	board := &models.Dashboard{Name: text.dashboard, Description: &text.about}
	if err := boards.CreateWith(ctx, board, cards, ulids); err != nil {
		return nil, err
	}
	if _, _, err := boards.Publish(ctx, board, new("Business sample")); err != nil {
		return nil, err
	}

	return &Sample{Source: source, Dataset: sales, Dashboard: board, Created: true}, nil
}

func kitOver(ctx context.Context, source *models.DataSource, name, title, about string, choices kit.Choices) (*models.Dataset, *kit.Plan, error) {
	table, err := catalog.Tables(ctx, source).WhereEq("table_name", name).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	definition, err := (&catalog.Metadata{}).Define(&table, nil, catalog.English, "")
	if err != nil {
		return nil, nil, err
	}
	plan, err := kit.New(definition, choices)
	if err != nil {
		return nil, nil, err
	}
	dataset := &models.Dataset{DataSourceID: source.ID, Name: title, Description: &about}
	if err := semantic.DefineFrom(dataset, plan.Definition, source.Engine); err != nil {
		return nil, nil, err
	}

	return dataset, plan, semantic.Create(ctx, dataset)
}
