package datasets

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	"app/engine/calculation"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

const (
	probedRows     = 20
	fieldValuesAge = time.Minute
)

type meta struct {
	RowCount  int   `json:"rowCount"`
	ExecMS    int64 `json:"execMs"`
	Truncated bool  `json:"truncated"`
}

// Probe runs the SQL of a model that is still being written, to find its columns.
func Probe(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("dataSourceUlid", "required|string|max:26"),
		input.F("sql", "required|string|max:20000"),
		input.F("params", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := content.Find[models.DataSource](r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}
	params, _ := data.Get("params")
	today, err := tenant.Today(r)
	if err != nil {
		return web.Fail(err)
	}
	defaults, err := defaultsOf(params, today)
	if err != nil {
		return web.Fail(err)
	}

	// More rows than are shown, because in SQLite the type of a column comes from them.
	question := sources.Question{SQL: data.String("sql"), Values: defaults, Limit: services.From(r).Settings.PreviewRows}
	answer, err := services.From(r).Databases.Ask(r, source, question, sources.Origin{Name: "preview"}, sources.Keep{})
	if err != nil {
		return web.Fail(err)
	}
	shown := answer.Rows[:min(len(answer.Rows), probedRows)]

	return api.WithMeta(struct {
		Columns []sources.Column `json:"columns"`
		Rows    [][]any          `json:"rows"`
	}{answer.Columns, shown}, meta{len(answer.Rows), answer.Took.Milliseconds(), answer.Truncated || len(shown) < len(answer.Rows)})
}

// defaultsOf reads the values that the parameters of the SQL have when nobody sends one.
func defaultsOf(params any, today time.Time) (map[string]any, error) {
	values := map[string]any{}
	for _, param := range ordered.Entries(params) {
		data := input.NewData(param)
		name := data.String("name")
		if name == "" {
			continue
		}
		written, _ := data.Get("default")
		_, problem := sqlgen.FillParam(values, name, model.FieldType(data.String("type")), written, today)
		if problem != "" {
			return nil, failure.New(failure.InvalidParams, fmt.Sprintf(`Param "%s" %s.`, name, problem), failure.Details("param", name))
		}
	}

	return values, nil
}

// Preview answers a question about a saved model, for whoever may see it. With a definition,
// it answers as the model will be when that is saved, and only for who may edit it.
func Preview(r *web.Request) *web.Response {
	dataset, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("query", "required|array"),
		input.F("params", "sometimes|array"),
		input.F("definition", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	stored := *dataset
	if definition, ok := data.Get("definition"); ok {
		if err := may.MustEditContent(place(dataset)); err != nil {
			return web.Fail(err)
		}
		source, err := readable(r, dataset)
		if err != nil {
			return web.Fail(err)
		}
		if err := semantic.Define(dataset, definition, source.Engine); err != nil {
			return web.Fail(err)
		}
		if err := semantic.MustKnowAll(r, source, dataset, &stored); err != nil {
			return web.Fail(err)
		}
	}
	written, _ := data.Get("query")
	question, err := sqlgen.ParseQuestion(written)
	if err != nil {
		return web.Fail(err)
	}
	sent := map[string]any{}
	if params, _ := data.Get("params"); params != nil {
		for name, value := range ordered.Entries(params) {
			sent[name] = value
		}
	}

	query, answer, err := ask(r, dataset, question, sent, services.From(r).Settings.PreviewRows, sources.Keep{})
	if err != nil {
		return web.Fail(err)
	}
	audit.Viewed(r, audit.OfDataset(dataset), "")

	type column struct {
		sqlgen.Column
		ResultType result.Type `json:"resultType"`
	}
	labels, columns := make([]string, len(query.Columns)), make([]column, len(query.Columns))
	for i, described := range query.Columns {
		labels[i], columns[i] = described.Label, column{described, answer.Columns[i].Type}
	}
	warnings := []string{}
	if query.Inflated {
		warnings = append(warnings, "fanout")
	}
	if answer.Capped {
		warnings = append(warnings, "cells_truncated")
	}

	return api.WithMeta(struct {
		Columns []string `json:"columns"`
		Rows    [][]any  `json:"rows"`
	}{labels, answer.Rows}, struct {
		meta
		Warnings []string `json:"warnings"`
		Columns  []column `json:"columns"`
		// FanoutSafe: no join repeats what a metric counts. DedupedAliases are the tables
		// where one would, and the repeated rows were left out.
		FanoutSafe     bool     `json:"fanoutSafe"`
		DedupedAliases []string `json:"dedupedAliases"`
	}{
		meta{len(answer.Rows), answer.Took.Milliseconds(), answer.Truncated},
		warnings, columns, !query.Inflated, append([]string{}, query.Deduplicated...),
	})
}

// FieldValues lists the different values of a field, for somebody to choose one.
func FieldValues(r *web.Request) *web.Response {
	dataset, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("field", "required|string|max:64"),
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("limit", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return web.Fail(err)
	}
	scopes, err := semantic.Scopes(r, *dataset)
	if err != nil {
		return web.Fail(err)
	}
	if err := m.Closed(scopes[dataset.DataSourceID]); err != nil {
		return web.Fail(err)
	}
	m = m.For(scopes[dataset.DataSourceID])

	name := data.String("field")
	question := sqlgen.Question{
		Dimensions: []sqlgen.Dimension{{Field: name}},
		Filters:    []model.Filter{{Field: name, Op: "is_not_null"}},
		OrderBy:    []sqlgen.Order{{Ref: name}},
	}
	if field, search := m.Field(name), data.String("search"); search != "" && field != nil && field.Type == model.String {
		question.Filters = append(question.Filters, model.Filter{Field: name, Op: "contains", Value: search})
	}
	limit := services.From(r).Settings.FieldValuesRows
	if n := data.IntOrNil("limit"); n != nil {
		limit = int(min(*n, int64(limit)))
	}

	_, answer, err := ask(r, dataset, question, nil, limit, sources.Keep{For: fieldValuesAge})
	if err != nil {
		return web.Fail(err)
	}
	values := make([]any, len(answer.Rows))
	for i, row := range answer.Rows {
		values[i] = row[0]
	}
	cache := "miss"
	if answer.Cached {
		cache = "hit"
	}

	return api.WithMeta(struct {
		Field  string `json:"field"`
		Values []any  `json:"values"`
	}{name, values}, struct {
		Cache     string `json:"cache"`
		RowCount  int    `json:"rowCount"`
		Truncated bool   `json:"truncated"`
	}{cache, len(values), answer.Truncated})
}

// ask answers a question about a model with the rows that the member may read. Sent are
// the values for the parameters of its SQL.
func ask(ctx context.Context, dataset *models.Dataset, question sqlgen.Question, sent map[string]any, limit int, keep sources.Keep) (query *sqlgen.Query, answer *sources.Answer, err error) {
	source, err := readable(ctx, dataset)
	if err != nil {
		return nil, nil, err
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, nil, err
	}
	scope, err := rowaccess.Scope(ctx, source)
	if err != nil {
		return nil, nil, err
	}
	// A name that is hidden from them does not exist.
	if err := m.Closed(scope); err != nil {
		return nil, nil, err
	}
	m = m.For(scope)
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, nil, err
	}
	values, err := sqlgen.ResolveParams(m, sent, today)
	if err != nil {
		return nil, nil, err
	}
	options := sqlgen.Options{MaxRows: limit, Now: date.Now(ctx), Params: values}
	if chosen := tenant.Organization(ctx).Timezone; chosen != nil {
		options.Timezone = *chosen
	}
	read := func(question sqlgen.Question, limit int) (query *sqlgen.Query, answer *sources.Answer, err error) {
		answer, err = services.From(ctx).Databases.Read(ctx, source, sources.Origin{Name: "preview", DatasetID: &dataset.ID}, keep,
			func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
				options := options
				options.MaxRows, options.Rows = limit, rows
				query, err = sqlgen.Build(m, question, source.Engine, options)

				return query, err
			})

		return query, answer, err
	}
	if len(question.Calculations) == 0 {
		return read(question, limit)
	}

	plan, err := calculation.New(m, question, options)
	if err != nil {
		return nil, nil, err
	}
	most := services.From(ctx).Settings.Pivot.Cells
	answers := make([][][]any, len(plan.Questions))
	for i, part := range plan.Questions {
		asked, given, err := read(part, most)
		if err != nil {
			return nil, nil, err
		}
		if given.Truncated && plan.Whole[i] {
			return nil, nil, calculation.TooManyGroups(most)
		}
		answers[i] = given.Rows
		if i == 0 {
			query, answer = asked, given
		}
	}
	calculated := *answer
	rows, cut := plan.Rows(answers)
	calculated.Rows, calculated.Truncated = rows[:min(limit, len(rows))], answer.Truncated || cut || len(rows) > limit
	query.Columns = plan.Columns(query.Columns)
	calculated.Columns = slices.Clone(answer.Columns[:len(query.Columns)-len(question.Calculations)])
	for _, column := range question.Calculations {
		calculated.Columns = append(calculated.Columns, sources.Column{Name: column.Name, Type: result.Number})
	}

	return query, &calculated, nil
}

// readable is the data source of a model, which may have been deleted.
func readable(ctx context.Context, dataset *models.Dataset) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The dataset's data source no longer exists.")
	}

	return &source, err
}
