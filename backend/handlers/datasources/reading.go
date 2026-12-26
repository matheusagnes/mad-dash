package datasources

import (
	"go.laravel.com/web"

	"app/api"
	"app/engine/phpjson"
	"app/input"
	"app/services"
	"app/sources"
)

func Test(r *web.Request) *web.Response {
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	report, err := services.From(r).Databases.Test(r, source)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(report)
}

func Schema(r *web.Request) *web.Response {
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	schema, err := services.From(r).Databases.Schema(r, source, data.Bool("refresh") || data.String("refresh") == "true")
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(schema.Schema, struct {
		TablesCount    int     `json:"tablesCount"`
		SyncedAt       *string `json:"syncedAt"`
		IntrospectedAt *string `json:"introspectedAt"` // the same, by its first name
		Cached         bool    `json:"cached"`
	}{len(schema.Tables), api.Time(&schema.At), api.Time(&schema.At), schema.Cached})
}

// Query runs what somebody types in the SQL studio.
func Query(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("sql", "required|string|max:65535"),
		input.F("params", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	question := sources.Question{
		SQL: data.String("sql"), Values: map[string]any{}, Limit: services.From(r).Settings.PreviewRows,
	}
	params, _ := data.Get("params")
	if named, ok := params.(*phpjson.Map); ok {
		for name, value := range named.All() {
			switch value.(type) {
			case []any, *phpjson.Map: // stays null, as one that was not sent
			default:
				question.Values[name] = value
			}
		}
	}
	answer, err := services.From(r).Databases.Ask(r, source, question, sources.Origin{Name: "preview"}, sources.Keep{})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Columns   []sources.Column `json:"columns"`
		Rows      [][]any          `json:"rows"`
		RowCount  int              `json:"rowCount"`
		ExecMS    int64            `json:"execMs"`
		Truncated bool             `json:"truncated"`
	}{answer.Columns, answer.Rows, len(answer.Rows), answer.Took.Milliseconds(), answer.Truncated})
}
