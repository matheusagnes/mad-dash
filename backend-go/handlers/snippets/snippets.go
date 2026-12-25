// Package snippets manages the pieces of SQL that an organization shares.
package snippets

import (
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/tenant"
)

func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	query := tenant.Query[models.SQLSnippet](r).OrderBy("name")
	if search := data.String("search"); search != "" {
		query = query.WhereGroup(func(q *model.Builder[models.SQLSnippet]) *model.Builder[models.SQLSnippet] {
			return q.WhereContains("name", search).OrWhereGroup(func(q *model.Builder[models.SQLSnippet]) *model.Builder[models.SQLSnippet] {
				return q.WhereContains("description", search)
			})
		})
	}
	found, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.SQLSnippetSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	snippet, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(snippet.Summary())
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required", nil)
	if err != nil {
		return web.Fail(err)
	}
	snippet := models.SQLSnippet{
		Name: data.String("name"), Description: data.StringOrNil("description"), SQL: data.String("sql"),
		CreatedBy: new(tenant.UserID(r)),
	}
	if err := tenant.Create(r, &snippet); err != nil {
		return web.Fail(err)
	}

	return api.Created(snippet.Summary())
}

func Update(r *web.Request) *web.Response {
	snippet, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes", &snippet.ID)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{}
	for _, field := range []string{"name", "description", "sql"} {
		if value, ok := data.Get(field); ok {
			values[field] = value
		}
	}
	if err := model.Update(r, &snippet, values); err != nil {
		return web.Fail(err)
	}

	return api.OK(snippet.Summary())
}

func Destroy(r *web.Request) *web.Response {
	snippet, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &snippet, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.UserID(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.SQLSnippet, error) {
	return tenant.Query[models.SQLSnippet](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
}

// read validates the fields. Need is for the ones a new snippet cannot go without.
func read(r *web.Request, need string, except *int64) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r,
		input.F("name", need+"|string|max:80", tenant.Unique(r, "sql_snippets", "name", except)),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("sql", need+"|string|max:20000"),
	)
}
