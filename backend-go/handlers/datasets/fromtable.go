package datasets

import (
	"go.laravel.com/web"

	"app/api"
	"app/catalog"
	"app/input"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/services"
)

// StoreFromTable makes a model with the columns of a table and the metrics they allow.
func StoreFromTable(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("datasource", "required|string|max:64"),
		input.F("table", "required|string|max:191"),
		input.F("name", "sometimes|nullable|string|max:120"),
		input.F("labels", "sometimes|array"),
		input.F("labels.*", "string|max:60"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, table, known, err := catalog.Find(r, may, data.String("datasource"), data.String("table"))
	if err != nil {
		return web.Fail(err)
	}

	words := catalog.English
	for name, word := range map[string]*string{
		"rowCount": &words.RowCount, "sum": &words.Sum, "avg": &words.Avg, "of": &words.Of,
	} {
		if sent := data.String("labels." + name); sent != "" {
			*word = sent
		}
	}
	definition, err := known.Define(table, nil, words, services.From(r).Settings.Currency)
	if err != nil {
		return web.Fail(err)
	}
	dataset := models.Dataset{Name: data.String("name"), DataSourceID: source.ID}
	if dataset.Name == "" {
		dataset.Name = known.Table(table.TableTitle).Title()
	}
	if err := semantic.DefineFrom(&dataset, *definition, source.Engine); err != nil {
		return web.Fail(err)
	}
	if err := semantic.Create(r, &dataset); err != nil {
		return web.Fail(err)
	}

	return show(r, may, &dataset, api.Created)
}
