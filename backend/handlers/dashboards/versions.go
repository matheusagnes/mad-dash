package dashboards

import (
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/input"
	"app/models"
)

type version struct {
	ULID        string  `json:"ulid"`
	Version     int64   `json:"version"`
	Source      string  `json:"source"`
	Notes       *string `json:"notes"`
	ContentHash string  `json:"contentHash"`
	CreatedBy   *author `json:"createdBy"`
	CreatedAt   *string `json:"createdAt"`
	Current     bool    `json:"current"`
	Snapshot    any     `json:"snapshot,omitzero"`
}

type author struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func Publish(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("notes", "sometimes|nullable|string|max:2000"))
	if err != nil {
		return web.Fail(err)
	}
	published, again, err := boards.Publish(r, board, data.StringOrNil("notes"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := one(r, board, published.Version)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(describe(board, shown), map[string]bool{"deduped": again})
}

func IndexVersions(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("perPage", "sometimes|integer|between:1,100"))
	if err != nil {
		return web.Fail(err)
	}
	size := 25
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(*n)
	}
	page, err := boards.Versions(board).With("author").OrderByDesc("version").Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	shown := make([]version, len(found))
	for i := range found {
		shown[i] = describe(board, &found[i])
	}

	return api.Page(page, shown)
}

func ShowVersion(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	number, err := numbered(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := one(r, board, number)
	if err != nil {
		return web.Fail(err)
	}
	shown := describe(board, found)
	if shown.Snapshot, err = boards.Summary(r, may, found); err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func Rollback(r *web.Request) *web.Response {
	board, _, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	number, err := numbered(r)
	if err != nil {
		return web.Fail(err)
	}
	created, err := boards.Rollback(r, board, number)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := one(r, board, created.Version)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(describe(board, shown))
}

func numbered(r *web.Request) (int64, error) {
	number, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil {
		return 0, api.NotFound()
	}

	return number, nil
}

func one(r *web.Request, board *models.Dashboard, number int64) (*models.DashboardVersion, error) {
	found, err := boards.Versions(board).With("author").WhereEq("version", number).First(r)

	return &found, err
}

func describe(board *models.Dashboard, v *models.DashboardVersion) version {
	shown := version{
		ULID: v.ULID, Version: v.Version, Source: v.Source, Notes: v.Notes, ContentHash: v.ContentHash,
		CreatedAt: api.Time(&v.CreatedAt), Current: board.PublishedVersionID != nil && *board.PublishedVersionID == v.ID,
	}
	if v.Author != nil {
		shown.CreatedBy = &author{v.Author.ULID, v.Author.Name}
	}

	return shown
}
