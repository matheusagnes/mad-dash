package datasources

import (
	"maps"

	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/catalog"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/moving"
	"app/services"
	"app/sources"
	"app/tenant"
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

// PlanReplacement tells what would stop working if everything read another connection.
func PlanReplacement(r *web.Request) *web.Response {
	from, to, _, err := replacing(r)
	if err != nil {
		return web.Fail(err)
	}
	plan, err := moving.NewPlan(r, from, to)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(plan)
}

// Replace makes everything that reads a connection read another one.
func Replace(r *web.Request) *web.Response {
	from, to, data, err := replacing(r, input.F("review", "required|string|size:64"), input.F("allowBroken", "sometimes|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	plan, err := moving.Apply(r, from, to, data.String("review"), data.Bool("allowBroken"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(plan)
}

func replacing(r *web.Request, more ...input.Field) (from, to *models.DataSource, data input.Data, err error) {
	from, may, err := find(r)
	if err != nil {
		return nil, nil, data, err
	}
	if data, err = input.Read(r); err != nil {
		return nil, nil, data, err
	}
	if data, err = data.Validate(r, append(more, input.F("to", "required|string|size:26"))...); err != nil {
		return nil, nil, data, err
	}
	other, err := visible(r, may).WhereEq("ulid", data.String("to")).First(r)

	return from, &other, data, err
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

	known, err := catalog.Of(r, source.ID)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(known[source.ID].Said(schema.Schema), struct {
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
		input.F("reads", "sometimes|array|list"),
	)
	if err != nil {
		return web.Fail(err)
	}
	source, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustAsk(source.ID, true); err != nil {
		return web.Fail(err)
	}
	written, _ := data.Get("reads")
	reads, err := widget.ParseReads(written)
	if err != nil {
		return web.Fail(err)
	}
	cited, err := boards.Cite(r, may, source, reads)
	if err != nil {
		return web.Fail(err)
	}

	question := sources.Question{
		SQL: data.String("sql"), Values: map[string]any{}, Options: sources.Clock(r), Limit: services.From(r).Settings.PreviewRows,
	}
	params, _ := data.Get("params")
	switch params := params.(type) {
	case []any: // how they are declared, which is what a list or a condition needs
		today, err := tenant.Today(r)
		if err != nil {
			return web.Fail(err)
		}
		tables, others, err := widget.ParseTables(params)
		if err != nil {
			return web.Fail(err)
		}
		if question.Values, err = sqlgen.Defaults(others, today); err != nil {
			return web.Fail(err)
		}
		chosen, err := (&widget.Spec{Params: tables}).Values(nil, today)
		if err != nil {
			return web.Fail(err)
		}
		maps.Copy(question.Values, chosen)
	case *ordered.Map:
		for name, value := range params.All() {
			switch value.(type) {
			case []any, *ordered.Map: // stays null, as one that was not sent
			default:
				question.Values[name] = value
			}
		}
	}
	maps.Copy(question.Values, cited)
	answer, err := services.From(r).Databases.Ask(r, source, question, sources.Origin{Name: "preview"}, sources.Keep{})
	if err != nil {
		return web.Fail(err)
	}

	audit.Viewed(r, audit.OfDataSource(source), "", nil)

	return api.OK(struct {
		Columns   []sources.Column `json:"columns"`
		Rows      [][]any          `json:"rows"`
		RowCount  int              `json:"rowCount"`
		ExecMS    int64            `json:"execMs"`
		Truncated bool             `json:"truncated"`
	}{answer.Columns, answer.Rows, len(answer.Rows), answer.Took.Milliseconds(), answer.Truncated})
}
