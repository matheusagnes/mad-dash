// Package questions tells whoever writes a question what it can read, and how that goes
// together with what it reads already.
package questions

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type described struct {
	Name       string  `json:"name"`
	DataSource string  `json:"dataSource"` // its ULID
	Fields     []field `json:"fields"`
}

type field struct {
	Name  string                `json:"name"`
	Label string                `json:"label"`
	Type  enginemodel.FieldType `json:"type"`
	// Loose is for a number that does not add up, as an average.
	Loose bool `json:"loose,omitzero"`
}

// Source has the fields of a model, of a saved question or of a table, for a question to read.
func Source(r *web.Request) *web.Response {
	source, named, may, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	name, m, err := boards.Describe(r, may, source, named)
	if err != nil {
		return web.Fail(err)
	}
	shown := described{Name: name, DataSource: source.ULID, Fields: []field{}}
	for _, f := range m.Definition().Fields {
		shown.Fields = append(shown.Fields, field{f.Name, f.Label, f.Type, m.Loose(f.Name)})
	}

	return api.OK(shown)
}

var errOne = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Send one of: model, widget, table.")

// read finds what the request names, of what the member may know of. A table has no ULID, so
// it comes with its data source, and is only for who writes models.
func read(r *web.Request) (*models.DataSource, sqlgen.Source, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, sqlgen.Source{}, nil, err
	}
	data, err = data.Validate(r,
		input.F("model", "sometimes|string|max:26"),
		input.F("widget", "sometimes|string|max:26"),
		input.F("table", "sometimes|string|max:128"),
		input.F("dataSource", "sometimes|string|max:26"),
	)
	if err != nil {
		return nil, sqlgen.Source{}, nil, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, sqlgen.Source{}, nil, err
	}
	named := sqlgen.Source{Model: data.String("model"), Widget: data.String("widget"), Table: data.String("table")}
	var id int64
	switch named {
	case sqlgen.Source{}:
		return nil, named, nil, errOne
	case sqlgen.Source{Model: named.Model}:
		dataset, err := content.Find[models.Dataset](r, may, named.Model)
		if err != nil {
			return nil, named, nil, err
		}
		id = dataset.DataSourceID
	case sqlgen.Source{Widget: named.Widget}:
		w, err := content.Find[models.Widget](r, may, named.Widget)
		if err != nil {
			return nil, named, nil, err
		}
		id = w.DataSourceID
	case sqlgen.Source{Table: named.Table}:
		if !tenant.Role(r).Includes(models.Editor) {
			return nil, named, nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]models.Role{"requiredRole": models.Editor})
		}
		source, err := content.Find[models.DataSource](r, may, data.String("dataSource"))

		return source, named, may, err
	default:
		return nil, named, nil, errOne
	}
	source, err := sourceOf(r, id)

	return source, named, may, err
}

func sourceOf(ctx context.Context, id int64) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", id).First(ctx)

	return &source, err
}
