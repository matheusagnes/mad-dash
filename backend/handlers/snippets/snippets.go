// Package snippets manages the pieces of SQL that an organization shares.
package snippets

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	enginemodel "app/engine/model"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Index leaves out what is in a folder that the member may not see.
func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	query := visible(r, may).OrderBy("name")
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
	shown, err := summaries(r, may, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	snippet, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, snippet, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required", nil)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	snippet := models.SQLSnippet{
		Name: data.String("name"), Description: data.StringOrNil("description"), SQL: data.String("sql"), Params: "[]",
		CreatedBy: new(tenant.UserID(r)),
	}
	if snippet.CollectionID, err = content.Placed(r, may, data); err != nil {
		return web.Fail(err)
	}
	if data.Has("params") {
		if snippet.Params, err = stored(data); err != nil {
			return web.Fail(err)
		}
	}
	if err := tenant.Create(r, &snippet); err != nil {
		return web.Fail(err)
	}

	return show(r, may, snippet, api.Created)
}

func Update(r *web.Request) *web.Response {
	snippet, may, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes", &snippet.ID)
	if err != nil {
		return web.Fail(err)
	}
	move, err := content.Moved(r, may, data, models.SnippetKind, snippet.ID, snippet.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{"collection_id": move.To}
	for _, field := range []string{"name", "description", "sql"} {
		if value, ok := data.Get(field); ok {
			values[field] = value
		}
	}
	if data.Has("params") {
		if values["params_json"], err = stored(data); err != nil {
			return web.Fail(err)
		}
	}
	err = move.Write(r, audit.OfSnippet(&snippet), func(ctx context.Context) error { return model.Update(ctx, &snippet, values) })
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, snippet, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	snippet, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &snippet, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.UserID(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func visible(ctx context.Context, may *permissions.Permissions) *model.Builder[models.SQLSnippet] {
	return permissions.Except(tenant.Query[models.SQLSnippet](ctx), may, models.CollectionSubject, "collection_id")
}

func find(r *web.Request) (models.SQLSnippet, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return models.SQLSnippet{}, nil, err
	}
	snippet, err := visible(r, may).WhereEq("ulid", r.PathValue("ulid")).First(r)

	return snippet, may, err
}

func editable(r *web.Request) (models.SQLSnippet, *permissions.Permissions, error) {
	snippet, may, err := find(r)
	if err == nil {
		err = may.MustEditContent(permissions.Place{Collection: snippet.CollectionID})
	}

	return snippet, may, err
}

func show(ctx context.Context, may *permissions.Permissions, snippet models.SQLSnippet, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(ctx, may, []models.SQLSnippet{snippet})
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func summaries(ctx context.Context, may *permissions.Permissions, found []models.SQLSnippet) ([]models.SQLSnippetSummary, error) {
	var ids []int64
	for i := range found {
		if id := found[i].CollectionID; id != nil {
			ids = append(ids, *id)
		}
	}
	folders := map[int64]*models.SnippetFolder{}
	if ids != nil {
		collections, err := tenant.Query[models.Collection](ctx).WhereIn("id", ids).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range collections {
			folders[collections[i].ID] = &models.SnippetFolder{ULID: collections[i].ULID, Name: collections[i].Name}
		}
	}
	shown := make([]models.SQLSnippetSummary, len(found))
	for i := range found {
		var folder *models.SnippetFolder
		if id := found[i].CollectionID; id != nil {
			folder = folders[*id]
		}
		shown[i] = found[i].Summary(folder, may.EditContent(permissions.Place{Collection: found[i].CollectionID}))
	}

	return shown, nil
}

// read validates the fields. Need is for the ones a new snippet cannot go without.
func read(r *web.Request, need string, except *int64) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, append(content.MoveFields,
		input.F("name", need+"|string|max:80", tenant.Unique(r, "sql_snippets", "name", except)),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("sql", need+"|string|max:20000"),
		input.F("params", "sometimes|array|list|max:20"),
		input.F("params.*.name", "required|string|max:64|distinct", input.Matching(enginemodel.IsIdentifier)),
		input.F("params.*.kind", "required|string|in:value,table,column"),
		input.F("params.*.type", "sometimes|nullable|string|in:string,number,date"),
		input.F("params.*.label", "sometimes|nullable|string|max:100"),
	)...)
}
