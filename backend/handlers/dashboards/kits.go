package dashboards

import (
	"context"
	"net/http"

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
	"app/semantic"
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
	_, _, known, definition, err := tableModel(r, data)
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
	dataset := models.Dataset{DataSourceID: planned.source.ID, Name: planned.name, Description: planned.description}
	if err := semantic.DefineFrom(&dataset, planned.plan.Definition, planned.source.Engine); err != nil {
		return web.Fail(err)
	}
	board := models.Dashboard{Name: planned.name, Description: planned.description}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := semantic.Create(ctx, &dataset); err != nil {
			return err
		}
		_, err := boards.Build(ctx, &board, planned.plan.Cards, &dataset, planned.source)

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, planned.may, &board, api.Created)
}

var address = []input.Field{input.F("datasource", "required|string|max:64"), input.F("table", "required|string|max:191")}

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
	data, err = data.Validate(r, append([]input.Field{
		input.F("kit", "required", input.In(kit.Names...)),
		input.F("name", "required|string|max:120"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("locale", "sometimes", input.In(kit.Locales...)),
		input.F("readerSource", "sometimes|nullable|string|max:300"),
		input.F("mapping", "required|array:date,value,group,status"),
		input.F("mapping.date", "required|string|max:191"),
		input.F("mapping.value", "required|string|max:191"),
		input.F("mapping.group", "sometimes|nullable|string|max:191"),
		input.F("mapping.status", "sometimes|nullable|string|max:191"),
		input.F("statusValue", "sometimes|nullable|string|max:200"),
		input.F("currency", "sometimes|nullable", input.In(model.Currencies()...)),
		input.F("labels", "sometimes|array:count,sum,avg,kpis,trend,breakdown,detail"),
		input.F("labels.*", "required|string|max:120"),
	}, address...)...)
	if err != nil {
		return nil, err
	}
	may, source, known, definition, err := tableModel(r, data)
	if err != nil {
		return nil, err
	}
	if value := data.String("mapping.value"); known.Column(data.String("table"), value).NotAdditive {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The numbers of this column cannot be added up.",
			map[string]string{"field": "mapping.value", "reason": "not_additive"})
	}
	label := func(name string) string { return data.String("labels." + name) }

	plan, err := kit.New(definition, kit.Choices{
		Kit: data.String("kit"), Date: data.String("mapping.date"), Value: data.String("mapping.value"),
		Group: data.String("mapping.group"), Status: data.String("mapping.status"), StatusValue: data.String("statusValue"),
		Currency: data.String("currency"), Locale: data.String("locale"), Source: data.String("readerSource"),
		Labels: kit.Labels{
			Count: label("count"), Sum: label("sum"), Avg: label("avg"), KPIs: label("kpis"),
			Trend: label("trend"), Breakdown: label("breakdown"), Detail: label("detail"),
		},
	})

	return &plannedKit{plan, data.String("name"), data.StringOrNil("description"), source, may}, err
}

func tableModel(r *web.Request, data input.Data) (*permissions.Permissions, *models.DataSource, *catalog.Metadata, *model.Definition, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	source, table, known, err := catalog.Find(r, may, data.String("datasource"), data.String("table"))
	if err != nil {
		return nil, nil, nil, nil, err
	}
	definition, err := known.Define(table, nil, catalog.English, "")

	return may, source, known, definition, err
}
