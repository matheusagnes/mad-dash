// Package letterheads manages the headers and the footers that reports share.
package letterheads

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/tenant"
)

const (
	// maxLetterheads is what fits in one answer, with their logos.
	maxLetterheads = 30
	maxLogo        = 200 << 10
	maxSide        = 2000 // pixels
)

func Index(r *web.Request) *web.Response {
	found, err := tenant.Query[models.Letterhead](r).OrderBy("name").Get(r)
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
	letterhead := models.Letterhead{
		Name: data.String("name"), Header: band(data, "header"), Footer: band(data, "footer"), Logo: data.StringOrNil("logo"), CreatedBy: tenant.Author(r),
	}
	if err := tenant.Create(r, &letterhead); err != nil {
		return web.Fail(err)
	}

	return api.Created(letterhead.Summary())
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
		values["logo"] = data.StringOrNil("logo")
	}
	if err := model.Update(r, &letterhead, values); err != nil {
		return web.Fail(err)
	}

	return api.OK(letterhead.Summary())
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
		input.F("logo", "sometimes|nullable|string", input.Matching(isLogo)),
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

// isLogo opens the picture: a broken one would leave every report that has it without pages.
func isLogo(uri string) bool {
	for _, format := range []string{"png", "jpeg"} {
		written, is := strings.CutPrefix(uri, "data:image/"+format+";base64,")
		if !is || base64.StdEncoding.DecodedLen(len(written)) > maxLogo+2 {
			continue
		}
		content, err := base64.StdEncoding.DecodeString(written)
		if err != nil {
			return false
		}
		size, found, err := image.DecodeConfig(bytes.NewReader(content))
		if err != nil || found != format || size.Width > maxSide || size.Height > maxSide {
			return false
		}
		_, _, err = image.Decode(bytes.NewReader(content))

		return err == nil
	}

	return false
}
