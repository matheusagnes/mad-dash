package browse

import (
	"go.laravel.com/web"

	"app/api"
	"app/catalog"
	"app/engine/kit"
	"app/engine/model"
	"app/engine/widget"
	"app/input"
	"app/permissions"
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
	definition, err := tableModel(r, data)
	if err != nil {
		return web.Fail(err)
	}
	type field struct {
		Name  string          `json:"name"`
		Label string          `json:"label"`
		Type  model.FieldType `json:"type"`
	}
	fields := make([]field, len(definition.Fields))
	for i, f := range definition.Fields {
		fields[i] = field{f.Name, f.Label, f.Type}
	}

	return api.OK(fields)
}

// PreviewKit tells what a kit would make, and makes nothing.
func PreviewKit(r *web.Request) *web.Response {
	plan, err := planKit(r)
	if err != nil {
		return web.Fail(err)
	}
	type card struct {
		Name        string              `json:"name"`
		Type        widget.Type         `json:"type"`
		ReaderNotes *widget.ReaderNotes `json:"readerNotes"`
	}
	cards := make([]card, len(plan.Cards))
	for i, c := range plan.Cards {
		cards[i] = card{c.Name, c.Spec.Display.Type, c.Spec.Display.Style.ReaderNotes}
	}

	return api.OK(map[string]any{"cards": cards})
}

var address = []input.Field{input.F("datasource", "required|string|max:64"), input.F("table", "required|string|max:191")}

func planKit(r *web.Request) (*kit.Plan, error) {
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
	definition, err := tableModel(r, data)
	if err != nil {
		return nil, err
	}
	label := func(name string) string { return data.String("labels." + name) }

	return kit.New(definition, kit.Choices{
		Kit: data.String("kit"), Date: data.String("mapping.date"), Value: data.String("mapping.value"),
		Group: data.String("mapping.group"), Status: data.String("mapping.status"), StatusValue: data.String("statusValue"),
		Currency: data.String("currency"), Locale: data.String("locale"), Source: data.String("readerSource"),
		Labels: kit.Labels{
			Count: label("count"), Sum: label("sum"), Avg: label("avg"), KPIs: label("kpis"),
			Trend: label("trend"), Breakdown: label("breakdown"), Detail: label("detail"),
		},
	})
}

func tableModel(r *web.Request, data input.Data) (*model.Definition, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}
	_, table, known, err := catalog.Find(r, may, data.String("datasource"), data.String("table"))
	if err != nil {
		return nil, err
	}

	return known.Define(table, nil, catalog.English, "")
}
