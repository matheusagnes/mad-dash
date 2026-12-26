package writes

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/customers"
	"app/engine/writing"
	"app/input"
	"app/models"
	"app/permissions"
	"app/writes"
)

// shown is a target for who uses it. It has the names of its columns, which the forms send back,
// and not the one of the table.
type shown struct {
	ULID        string          `json:"ulid"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Description *string         `json:"description"`
	Fields      []writing.Field `json:"fields"`
	// Held are the fields that a new row has by itself: the person only sees the rows with one value.
	Held     []string `json:"held,omitzero"`
	Create   bool     `json:"create"`
	Update   bool     `json:"update"`
	Delete   bool     `json:"delete"`
	MostRows int64    `json:"mostRows"`
	// Unwritable is why nothing can be written now: engine or login.
	Unwritable string `json:"unwritable,omitzero"`
}

// The routes of the members and the ones of the visitors answer the same, for who each one found.

func Answer(r *web.Request, access *writes.Access) *web.Response {
	reason, err := access.Unwritable(r)
	if err != nil {
		return web.Fail(err)
	}
	target := access.Target

	return api.OK(shown{
		target.ULID, target.Kind, target.Name, target.Description, append([]writing.Field{}, access.Fields...), access.Held(),
		target.CanCreate, target.CanUpdate, target.CanDelete, target.MostRows, reason,
	})
}

func AnswerRecords(r *web.Request, access *writes.Access) *web.Response {
	data, err := read(r,
		input.F("page", "sometimes|integer|between:1,10000"),
		input.F("search", "sometimes|nullable|string|max:200"),
		input.F("sort", "sometimes|nullable|string|max:64"),
		input.F("descending", "sometimes|boolean"),
		input.F("where", "sometimes|array|max:20"),
	)
	if err != nil {
		return web.Fail(err)
	}
	asked := writes.Asked{Text: data.String("search"), Order: data.String("sort"), Descending: data.Bool("descending"), Where: data.Map("where"), Page: 1}
	if page := data.IntOrNil("page"); page != nil {
		asked.Page = int(*page)
	}
	found, err := access.Read(r, asked)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(found.Rows, struct {
		Page    int  `json:"page"`
		PerPage int  `json:"perPage"`
		More    bool `json:"more"`
	}{asked.Page, writes.PageSize, found.More})
}

func AnswerChange(r *web.Request, access *writes.Access) *web.Response {
	data, err := read(r,
		input.F("request", "required|string|min:16|max:64"),
		input.F("changes", "required|array|list|min:1"),
		input.F("changes.*", "required|array:do,key,version,values"),
		input.F("changes.*.do", "required|string", input.In(writes.Create, writes.Update, writes.Delete)),
		input.F("changes.*.key", "sometimes|array|list|max:16"),
		input.F("changes.*.version", "sometimes|string|max:64"),
		input.F("changes.*.values", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	sent, _ := data.Get("changes")
	list, _ := sent.([]any)
	changes := make([]writes.Change, len(list))
	for i, item := range list {
		one := input.NewData(item)
		key, _ := one.Get("key")
		changes[i] = writes.Change{Do: one.String("do"), Version: one.String("version"), Values: one.Map("values")}
		changes[i].Key, _ = key.([]any)
	}
	change, err := access.Apply(r, data.String("request"), changes)

	return written(r, access, change, err)
}

func AnswerCall(r *web.Request, access *writes.Access) *web.Response {
	data, err := read(r, input.F("request", "required|string|min:16|max:64"), input.F("values", "sometimes|array"))
	if err != nil {
		return web.Fail(err)
	}
	change, err := access.Call(r, data.String("request"), data.Map("values"))

	return written(r, access, change, err)
}

func AnswerUndo(r *web.Request, access *writes.Access) *web.Response {
	change, err := access.Undo(r, r.PathValue("change"))
	if db.IsNotFound(err) {
		err = api.NotFound()
	}

	return written(r, access, change, err)
}

func written(ctx context.Context, access *writes.Access, change *models.WriteChange, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}
	past, err := access.Tell(ctx, *change)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(past[0])
}

func AnswerPast(r *web.Request, access *writes.Access) *web.Response {
	page, err := access.Changes(r).Paginate(r, r.Page(writes.PageSize))
	if err != nil {
		return web.Fail(err)
	}
	past, err := access.Tell(r, page.Items()...)
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, past)
}

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.ReadExact(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}

// find gives the target as the database that the member is looking at: the one of the customer whose
// dashboard it is in, where each one has its own.
func find(r *web.Request) (*writes.Access, *web.Request, error) {
	access, err := writes.Find(r, r.PathValue("ulid"))
	if err != nil {
		return nil, r, err
	}
	board := r.URL.Query().Get("dashboard")
	if board == "" || !access.Source.PerCustomer {
		return access, r, nil
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, r, err
	}
	// It chooses the database, so it has to be one that they see.
	in, err := content.Find[models.Dashboard](r, may, board)
	if err != nil {
		return nil, r, err
	}
	ctx, err := customers.ReadAs(r, access.Source, in.CollectionID)

	return access, r.WithContext(ctx), err
}

func with(answer func(*web.Request, *writes.Access) *web.Response) web.Handler {
	return func(r *web.Request) *web.Response {
		access, r, err := find(r)
		if err != nil {
			return web.Fail(err)
		}

		return answer(r, access)
	}
}

var (
	Show         = with(Answer)
	Records      = with(AnswerRecords)
	Change       = with(AnswerChange)
	Call         = with(AnswerCall)
	IndexChanges = with(AnswerPast)
	Undo         = with(AnswerUndo)
)
