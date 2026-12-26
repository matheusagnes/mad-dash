package snippets

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/engine/sqlgen"
	"app/engine/transport"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
)

// param is a :name of a snippet that whoever uses it fills in. A value stays a :name, and
// becomes a parameter of the card. A table or a column is written in the SQL.
type param struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // value, table, column
	Type  string `json:"type,omitzero"`
	Label string `json:"label,omitzero"`
}

func stored(data input.Data) (string, error) {
	params := []param{}
	items, _ := data.Get("params")
	list, _ := items.([]any)
	for _, item := range list {
		one := input.NewData(item)
		written := param{Name: one.String("name"), Kind: one.String("kind"), Label: one.String("label")}
		if written.Kind == "value" {
			written.Type = cmp.Or(one.String("type"), "string")
		}
		params = append(params, written)
	}
	text, err := json.Marshal(params)

	return string(text), err
}

// Write gives the SQL of a snippet for a data source, with the tables and the columns that
// the person chose. Each has to be in the schema that they see, and goes between the quotes of
// the database.
func Write(r *web.Request) *web.Response {
	snippet, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("dataSourceUlid", "required|string|max:26"), input.F("names", "sometimes|array")); err != nil {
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
	if err := may.MustAsk(source.ID, true); err != nil {
		return web.Fail(err)
	}
	var params []param
	if err := json.Unmarshal([]byte(snippet.Params), &params); err != nil {
		return web.Fail(err)
	}

	sent, _ := data.Get("names")
	chosen := input.NewData(sent)
	values, names := []param{}, map[string]string{}
	var tables []transport.Table
	for _, one := range params {
		if one.Kind == "value" {
			values = append(values, one)
			continue
		}
		if tables == nil {
			schema, err := services.From(r).Databases.Schema(r, source, false)
			if err != nil {
				return web.Fail(err)
			}
			tables = schema.Tables
		}
		name := chosen.String(one.Name)
		if !in(tables, one.Kind, name) {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
				fmt.Sprintf("'%s' is not a %s of this connection.", name, one.Kind), map[string]string{"param": one.Name, "reason": "name_not_found"}))
		}
		names[one.Name] = name
	}
	sql, err := sqlgen.Quoted(snippet.SQL, source.Engine, names)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		SQL string `json:"sql"`
		// Params are the values that are still to be given, as parameters of the card.
		Params []param `json:"params"`
	}{sql, values})
}

func in(tables []transport.Table, kind, name string) bool {
	return slices.ContainsFunc(tables, func(table transport.Table) bool {
		if kind == "table" {
			return table.Name == name
		}

		return slices.ContainsFunc(table.Columns, func(column transport.Field) bool { return column.Name == name })
	})
}
