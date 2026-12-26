package dashboards

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/catalog"
	"app/engine/kit"
	"app/engine/model"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
	"app/samples"
	"app/semantic"
	"app/services"
)

// KitFields are the columns that somebody may choose for a kit.
func KitFields(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, address...)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	_, table, known, err := catalog.Find(r, may, data.String("datasource"), data.String("table"))
	if err != nil {
		return web.Fail(err)
	}
	definition, err := known.Define(table, nil, catalog.English, "")
	if err != nil {
		return web.Fail(err)
	}
	type field struct {
		Name  string          `json:"name"`
		Label string          `json:"label"`
		Type  model.FieldType `json:"type"`
	}
	fields := []field{}
	for _, f := range definition.Fields {
		// A kit adds up the number that somebody chooses.
		if !known.Column(data.String("table"), f.Column).NotAdditive {
			fields = append(fields, field{f.Name, f.Label, f.Type})
		}
	}

	return api.OK(fields)
}

// PreviewKit tells what a kit would make, and makes nothing.
func PreviewKit(r *web.Request) *web.Response {
	planned, err := planKit(r)
	if err != nil {
		return web.Fail(err)
	}
	type card struct {
		Name        string              `json:"name"`
		Type        widget.Type         `json:"type"`
		ReaderNotes *widget.ReaderNotes `json:"readerNotes"`
	}
	cards := make([]card, len(planned.plan.Cards))
	for i, c := range planned.plan.Cards {
		cards[i] = card{c.Name, c.Spec.Display.Type, c.Spec.Display.Style.ReaderNotes}
	}

	return api.OK(map[string]any{"cards": cards})
}

// StoreKit makes the dashboard of a kit, with its model and its widgets.
func StoreKit(r *web.Request) *web.Response {
	planned, err := planKit(r)
	if err != nil {
		return web.Fail(err)
	}
	board, err := planned.store(r)
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, planned.may, board, api.Created)
}

// StoreKitExample makes the dashboard of a kit over the example business, or gives the one that is there.
func StoreKitExample(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, wording...)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	name, locale := data.String("kit"), data.String("locale")
	area := samples.Areas[name]
	board, err := samples.InstallArea(r, services.From(r).Databases, may, name, locale, func(ctx context.Context, source *models.DataSource) (*models.Dashboard, error) {
		planned, err := planOver(ctx, may, source.ULID, area.Table, data, kit.Choices{
			Date: area.Date, Value: area.Value, Group: area.Group, Status: area.Status, StatusValue: area.StatusValue, Currency: area.Currency,
		})
		if err != nil {
			return nil, err
		}

		return planned.store(ctx)
	})
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, may, board, api.OK)
}

func (p *plannedKit) store(ctx context.Context) (*models.Dashboard, error) {
	dataset := &models.Dataset{DataSourceID: p.source.ID, Name: p.name, Description: p.description}
	if err := semantic.DefineFrom(dataset, p.plan.Definition, p.source.Engine); err != nil {
		return nil, err
	}
	board := &models.Dashboard{Name: p.name, Description: p.description}

	return board, db.Transaction(ctx, func(ctx context.Context) error {
		if err := semantic.Create(ctx, dataset); err != nil {
			return err
		}
		_, err := boards.Build(ctx, board, p.plan.Cards, dataset, p.source)

		return err
	})
}

var address = []input.Field{input.F("datasource", "required|string|max:64"), input.F("table", "required|string|max:191")}

// wording is which kit, and what its texts say.
var wording = []input.Field{
	input.F("kit", "required", input.In(kit.Names...)),
	input.F("name", "required|string|max:120"),
	input.F("description", "sometimes|nullable|string|max:2000"),
	input.F("locale", "sometimes", input.In(kit.Locales...)),
	input.F("readerSource", "sometimes|nullable|string|max:300"),
	input.F("labels", "sometimes|array:count,sum,avg,in,out,kpis,trend,breakdown,detail"),
	input.F("labels.*", "required|string|max:120"),
}

type plannedKit struct {
	plan        *kit.Plan
	name        string
	description *string
	source      *models.DataSource
	may         *permissions.Permissions
}

func planKit(r *web.Request) (*plannedKit, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r, slices.Concat(wording, address, []input.Field{
		input.F("mapping", "required|array:date,value,group,status"),
		input.F("mapping.date", "required|string|max:191"),
		input.F("mapping.value", "required|string|max:191"),
		input.F("mapping.group", "sometimes|nullable|string|max:191"),
		input.F("mapping.status", "sometimes|nullable|string|max:191"),
		input.F("statusValue", "sometimes|nullable|string|max:200"),
		input.F("currency", "sometimes|nullable", input.In(model.Currencies()...)),
	})...)
	if err != nil {
		return nil, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}

	return planOver(r, may, data.String("datasource"), data.String("table"), data, kit.Choices{
		Date: data.String("mapping.date"), Value: data.String("mapping.value"), Group: data.String("mapping.group"),
		Status: data.String("mapping.status"), StatusValue: data.String("statusValue"), Currency: data.String("currency"),
	})
}

// planOver plans the kit that the data says over the columns that were chosen of a table.
func planOver(ctx context.Context, may *permissions.Permissions, source, table string, data input.Data, choices kit.Choices) (*plannedKit, error) {
	in, found, known, err := catalog.Find(ctx, may, source, table)
	if err != nil {
		return nil, err
	}
	definition, err := known.Define(found, nil, catalog.English, "")
	if err != nil {
		return nil, err
	}
	if known.Column(table, choices.Value).NotAdditive {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The numbers of this column cannot be added up.",
			map[string]string{"field": "mapping.value", "reason": "not_additive"})
	}
	label := func(name string) string { return data.String("labels." + name) }
	choices.Kit, choices.Locale, choices.Source = data.String("kit"), data.String("locale"), data.String("readerSource")
	choices.Labels = kit.Labels{
		Count: label("count"), Sum: label("sum"), Avg: label("avg"), In: label("in"), Out: label("out"),
		KPIs: label("kpis"), Trend: label("trend"), Breakdown: label("breakdown"), Detail: label("detail"),
	}
	plan, err := kit.New(definition, choices)

	return &plannedKit{plan, data.String("name"), data.StringOrNil("description"), in, may}, err
}
