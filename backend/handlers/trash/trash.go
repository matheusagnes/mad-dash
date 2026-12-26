// Package trash shows what was deleted, brings it back and erases it.
package trash

import (
	"context"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/trash"
)

type deleted struct {
	Type      string  `json:"type"`
	ULID      string  `json:"ulid"`
	Name      *string `json:"name"`
	DeletedAt *string `json:"deletedAt"`
	// ExpiresAt is null for what stays until nobody uses it.
	ExpiresAt *string      `json:"expiresAt"`
	DeletedBy *who         `json:"deletedBy"`
	Impact    []trash.Note `json:"impact"`
}

type who struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("type", "sometimes", input.In(trash.Kinds...)),
		input.F("search", "sometimes|string|max:255"),
		input.F("perPage", "sometimes|integer|between:1,100"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	size := 25
	if data.Has("perPage") {
		size = int(*data.IntOrNil("perPage"))
	}
	page, err := trash.List(r, may, data.String("type"), data.String("search"), r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	notes, err := trash.Describe(r, page.Items())
	if err != nil {
		return web.Fail(err)
	}
	people, err := deleters(r, page.Items())
	if err != nil {
		return web.Fail(err)
	}

	keep := services.From(r).Settings.TrashAge
	shown := []deleted{}
	for _, item := range page.Items() {
		row := deleted{
			Type: item.Kind, ULID: item.ULID, Name: item.Name, DeletedAt: api.Time(&item.DeletedAt), Impact: notes[item.ULID],
		}
		if !trash.Kept(row.Impact) {
			row.ExpiresAt = api.Time(new(item.DeletedAt.Add(keep)))
		}
		if item.DeletedBy != nil {
			row.DeletedBy = people[*item.DeletedBy]
		}
		shown = append(shown, row)
	}

	return api.WithMeta(shown, struct {
		Page          int      `json:"page"`
		PerPage       int      `json:"perPage"`
		Total         int      `json:"total"`
		RetentionDays int      `json:"retentionDays"`
		Types         []string `json:"types"`
	}{page.CurrentPage(), page.PerPage(), page.Total(), int(keep / (24 * time.Hour)), trash.Kinds})
}

func deleters(ctx context.Context, items []trash.Item) (map[int64]*who, error) {
	ids := []int64{}
	for _, item := range items {
		if item.DeletedBy != nil {
			ids = append(ids, *item.DeletedBy)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// They may have left the organization since.
	users, err := model.Query[models.User]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	people := map[int64]*who{}
	for i := range users {
		people[users[i].ID] = &who{users[i].ULID, users[i].Name}
	}

	return people, nil
}

func Restore(r *web.Request) *web.Response {
	may, item, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	notes, err := trash.Restore(r, may, item)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Type  string       `json:"type"`
		ULID  string       `json:"ulid"`
		Name  *string      `json:"name"`
		Notes []trash.Note `json:"notes"`
	}{item.Kind, item.ULID, item.Name, notes})
}

func Destroy(r *web.Request) *web.Response {
	_, item, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := trash.Erase(r, item); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (*permissions.Permissions, *trash.Item, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	item, err := trash.Find(r, may, r.PathValue("type"), r.PathValue("ulid"))

	return may, item, err
}
