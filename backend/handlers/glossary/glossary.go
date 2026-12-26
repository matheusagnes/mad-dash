// Package glossary manages what the words of an organization mean.
package glossary

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/tenant"
)

// maxTerms is what a person can still read, and an agent too.
const maxTerms = 300

func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	query := tenant.Query[models.GlossaryTerm](r).OrderBy("name")
	if search := data.String("search"); search != "" {
		query = query.WhereGroup(func(q *model.Builder[models.GlossaryTerm]) *model.Builder[models.GlossaryTerm] {
			return q.WhereContains("name", search).OrWhereGroup(func(q *model.Builder[models.GlossaryTerm]) *model.Builder[models.GlossaryTerm] {
				return q.WhereContains("definition", search)
			})
		})
	}
	found, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.GlossaryTermSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.OK(shown)
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required", nil)
	if err != nil {
		return web.Fail(err)
	}
	count, err := tenant.Query[models.GlossaryTerm](r).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= maxTerms {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The glossary is full.", map[string]int{"max": maxTerms}))
	}
	term := models.GlossaryTerm{Name: data.String("name"), Definition: data.String("definition"), CreatedBy: tenant.Author(r)}
	if err := tenant.Create(r, &term); err != nil {
		return web.Fail(err)
	}

	return api.Created(term.Summary())
}

func Update(r *web.Request) *web.Response {
	term, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes", &term.ID)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{}
	for _, field := range []string{"name", "definition"} {
		if data.Has(field) {
			values[field] = data.String(field)
		}
	}
	if err := model.Update(r, &term, values); err != nil {
		return web.Fail(err)
	}

	return api.OK(term.Summary())
}

func Destroy(r *web.Request) *web.Response {
	term, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &term, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.Author(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.GlossaryTerm, error) {
	return tenant.Query[models.GlossaryTerm](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
}

// read validates the fields. Need is for a new term, which has both.
func read(r *web.Request, need string, except *int64) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r,
		input.F("name", need+"|string|max:80", tenant.Unique(r, "glossary_terms", "name", except)),
		input.F("definition", need+"|string|max:2000"),
	)
}
