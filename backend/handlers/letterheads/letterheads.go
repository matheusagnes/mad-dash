// Package letterheads manages the headers and the footers that reports share.
package letterheads

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/engine/failure"
	"app/engine/media"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/tenant"
)

const (
	// maxLetterheads is what fits in one answer, with their logos.
	maxLetterheads = 30
	maxLogo        = 200 << 10
	maxSent        = 2 << 20 // as text: it may get smaller when it is cleaned
)

func Index(r *web.Request) *web.Response {
	found, err := tenant.Query[models.Letterhead](r).With("logo").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.LetterheadSummary, len(found))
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
	count, err := tenant.Query[models.Letterhead](r).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= maxLetterheads {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many letterheads.", map[string]int{"max": maxLetterheads}))
	}
	logo, err := logoOf(r, data)
	if err != nil {
		return web.Fail(err)
	}
	letterhead := models.Letterhead{
		Name: data.String("name"), Header: band(data, "header"), Footer: band(data, "footer"), LogoID: logo, CreatedBy: tenant.Author(r),
	}
	if err := tenant.Create(r, &letterhead); err != nil {
		return web.Fail(err)
	}

	return show(r, letterhead.ULID, api.Created)
}

func Update(r *web.Request) *web.Response {
	letterhead, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes", &letterhead.ID)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{}
	if data.Has("name") {
		values["name"] = data.String("name")
	}
	for _, field := range []string{"header", "footer"} {
		if data.Has(field) {
			values[field] = band(data, field)
		}
	}
	if data.Has("logo") {
		if values["logo_id"], err = logoOf(r, data); err != nil {
			return web.Fail(err)
		}
	}
	if err := model.Update(r, &letterhead, values); err != nil {
		return web.Fail(err)
	}

	return show(r, letterhead.ULID, api.OK)
}

func show(ctx context.Context, ulid string, answer func(any) *web.Response) *web.Response {
	stored, err := tenant.Query[models.Letterhead](ctx).WhereEq("ulid", ulid).With("logo").First(ctx)
	if err != nil {
		return web.Fail(err)
	}

	return answer(stored.Summary())
}

func Destroy(r *web.Request) *web.Response {
	letterhead, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &letterhead, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.Author(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.Letterhead, error) {
	return tenant.Query[models.Letterhead](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
}

// read validates the fields. Need is for a new one, which has a name.
func read(r *web.Request, need string, except *int64) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}
	fields := []input.Field{
		input.F("name", need+"|string|max:80", tenant.Unique(r, "letterheads", "name", except)),
		input.F("header", "sometimes|nullable|array:left,center,right"),
		input.F("footer", "sometimes|nullable|array:left,center,right"),
		input.F("logo", fmt.Sprintf("sometimes|nullable|string|max:%d", maxSent)),
	}
	for _, side := range []string{"left", "center", "right"} {
		fields = append(fields, input.F("header."+side, "sometimes|nullable|string|max:200"), input.F("footer."+side, "sometimes|nullable|string|max:200"))
	}

	return data.Validate(r, fields...)
}

func band(data input.Data, name string) *db.JSON[widget.ReportBand] {
	if sent, _ := data.Get(name); sent == nil {
		return nil
	}

	return new(db.NewJSON(widget.ReportBand{
		Left: data.String(name + ".left"), Center: data.String(name + ".center"), Right: data.String(name + ".right"),
	}))
}

// logoOf keeps the picture that was sent as a data URI, and gives its id.
func logoOf(ctx context.Context, data input.Data) (*int64, error) {
	sent := data.StringOrNil("logo")
	if sent == nil {
		return nil, nil
	}
	refused := api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{"logo": {"picture"}})
	_, written, _ := strings.Cut(*sent, ";base64,")
	content, err := base64.StdEncoding.DecodeString(written)
	if err != nil {
		return nil, refused
	}
	file, err := media.Picture(content)
	if _, isWrong := errors.AsType[*failure.Error](err); isWrong || err == nil && len(file.Content) > maxLogo {
		return nil, refused
	}
	if err != nil {
		return nil, err
	}
	kept, err := appearance.Attach(ctx, models.ForLetterhead, file)
	if err != nil {
		return nil, err
	}

	return &kept.ID, nil
}
