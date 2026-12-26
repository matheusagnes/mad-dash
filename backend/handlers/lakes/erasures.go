package lakes

import (
	"fmt"
	"net/http"
	"slices"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/lakes"
	"app/models"
	"app/tenant"
)

// person is by what somebody is looked for: an email, a document, the code that a database gave them.
var person = []input.Field{input.F("values", "required|list|min:1|max:5"), input.F("values.*", "required|string|max:191")}

// Search tells where a person is, by what identifies them.
func Search(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, person...); err != nil {
		return web.Fail(err)
	}
	trace, err := lakes.Search(r, data.Strings("values"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(trace)
}

// Erase takes a person out of the columns that were chosen, for good.
func Erase(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, append(slices.Clone(person),
		input.F("places", "required|list|min:1|max:100"), input.F("places.*", "array"),
		input.F("places.*.tableUlid", "required|string|max:26"), input.F("places.*.column", "required|string|max:191"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	var places []lakes.Chosen
	list, _ := data.Get("places")
	for i := range list.([]any) {
		at := fmt.Sprintf("places.%d.", i)
		places = append(places, lakes.Chosen{Table: data.String(at + "tableUlid"), Column: data.String(at + "column")})
	}
	erasure, err := lakes.Erase(r, data.Strings("values"), places)

	return erased(r, erasure, err)
}

func EraseAgain(r *web.Request) *web.Response {
	erasure, err := lakes.EraseAgain(r, r.PathValue("ulid"))

	return erased(r, erasure, err)
}

func erased(r *web.Request, erasure *models.LakeErasure, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(erasure.Summary(new(r.User[models.User]().Name))).WithStatus(http.StatusAccepted)
}

// Erasures are the last people who were erased. Nothing here says who they were.
func Erasures(r *web.Request) *web.Response {
	found, err := tenant.Query[models.LakeErasure](r).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	var ids []int64
	for i := range found {
		if found[i].RequestedBy != nil {
			ids = append(ids, *found[i].RequestedBy)
		}
	}
	people, err := model.Query[models.User]().WhereIn("id", ids).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	names := map[int64]*string{}
	for i := range people {
		names[people[i].ID] = &people[i].Name
	}
	shown := make([]models.LakeErasureSummary, len(found))
	for i := range found {
		var by *string
		if found[i].RequestedBy != nil {
			by = names[*found[i].RequestedBy]
		}
		shown[i] = found[i].Summary(by)
	}

	return api.OK(shown)
}
