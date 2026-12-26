package datasources

import (
	"cmp"
	_ "embed"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/drafts"
	"app/engine/guard"
	"app/engine/params"
	"app/engine/transport"
	"app/input"
	"app/rowaccess"
	"app/services"
)

//go:embed instructions.md
var instructions string

// How much of a schema goes with a request.
const maxDraftTables, maxDraftColumns = 80, 80

// Draft writes a SELECT from words, or corrects the one that is there, with the key of the
// person. It comes out only when it does nothing but read, and nobody runs it here: the
// person sees what changes and accepts it first. The model gets names and types, and no data.
func Draft(r *web.Request) *web.Response {
	source, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustAsk(source.ID, true); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("ask", "required_without:error|nullable|string|max:2000"),
		input.F("sql", "sometimes|nullable|string|max:65535"),
		input.F("error", "sometimes|nullable|string|max:2000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if err := rowaccess.MustReadAll(r, source); err != nil {
		return web.Fail(err)
	}
	schema, err := services.From(r).Databases.Schema(r, source, false)
	if err != nil {
		return web.Fail(err)
	}

	sql, err := drafts.Write(r, drafts.Draft{
		Instructions: instructions,
		Request: map[string]any{
			"database": source.Engine, "ask": data.String("ask"), "current": data.String("sql"), "error": data.String("error"),
			"tables": described(schema.Tables, data.String("ask")+" "+data.String("sql")),
		},
		MaxTokens: 6000,
		Check: func(text string) (string, error) {
			whole, err := params.Pieces(text, source.Engine, func(string) bool { return true })
			if err != nil {
				return "", err
			}

			return text, guard.Validate(whole, source.Engine)
		},
	})
	if err != nil {
		return web.Fail(err)
	}
	if sql == "" {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.AINoSQL,
			"No SQL came out of that. Say it with the names of the tables, or write it yourself."))
	}

	return api.OK(struct {
		SQL string `json:"sql"`
	}{sql})
}

type describedTable struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"` // name, type and what it points to
}

// described has the tables that the text names first, because not all of them may fit.
func described(tables []transport.Table, text string) []describedTable {
	text = strings.ToLower(text)
	named := func(table transport.Table) int {
		if strings.Contains(text, strings.ToLower(table.Name)) {
			return 0
		}

		return 1
	}
	tables = slices.Clone(tables)
	slices.SortStableFunc(tables, func(a, b transport.Table) int { return cmp.Compare(named(a), named(b)) })
	out := []describedTable{}
	for _, table := range tables[:min(len(tables), maxDraftTables)] {
		one := describedTable{Name: table.Name, Columns: []string{}}
		for _, column := range table.Columns[:min(len(table.Columns), maxDraftColumns)] {
			about := column.Name + " " + column.Type
			if to := column.References; to != nil {
				about += " -> " + to.Table + "." + to.Column
			}
			one.Columns = append(one.Columns, about)
		}
		out = append(out, one)
	}

	return out
}
