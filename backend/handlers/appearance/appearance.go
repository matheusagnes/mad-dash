// Package appearance changes how an organization looks to others, and gives the files for it.
package appearance

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/engine/dashboard"
	"app/engine/look"
	"app/engine/media"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
)

type brand struct {
	Name     string        `json:"name"`
	Accent   string        `json:"accent"`
	Logo     string        `json:"logo"` // the ulid, as the others
	LogoDark string        `json:"logoDark"`
	Icon     string        `json:"icon"`
	Font     string        `json:"font"`
	Theme    string        `json:"theme"`
	Shown    *brandSummary `json:"shown"` // null when nobody chose anything
	// Mail tells whether the emails have the logo: mail clients show no SVG, nor a large file.
	Mail bool `json:"mailLogo"`
	// Doorstep tells whether it is in the page to sign in.
	Doorstep bool `json:"doorstep"`
}

type brandSummary = models.BrandSummary

func shownBrand(ctx context.Context, organization *models.Organization) (*brand, error) {
	b := organization.Brand()
	id := func(file *models.BrandFile) string {
		if file == nil {
			return ""
		}

		return file.ULID
	}
	mail, err := appearance.Mail(ctx, organization)
	if err != nil {
		return nil, err
	}
	door, err := appearance.Doorstep(ctx)

	return &brand{
		b.Name, b.Accent, id(b.Logo), id(b.LogoDark), id(b.Icon), id(b.Font), b.Theme, b.Summary(),
		mail.Logo != nil, door != nil && door.ID == organization.ID,
	}, err
}

func ShowBrand(r *web.Request) *web.Response {
	shown, err := shownBrand(r, tenant.Organization(r))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// UpdateBrand changes only what was sent. Null, or an empty text, is the one of the product.
func UpdateBrand(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|nullable|string|max:60", input.Matching(oneLine)),
		input.F("accent", "sometimes|nullable|string", input.Matching(colorOrNone)),
		input.F("logo", "sometimes|nullable|string|max:26"),
		input.F("logoDark", "sometimes|nullable|string|max:26"),
		input.F("icon", "sometimes|nullable|string|max:26"),
		input.F("font", "sometimes|nullable|string|max:26"),
		input.F("theme", "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	organization, err := appearance.Dress(r, func(ctx context.Context, b *models.Brand) error {
		before := *b
		if data.Has("name") {
			b.Name = data.String("name")
		}
		if data.Has("accent") {
			b.Accent = data.String("accent")
			if _, problems := b.Colors().Resolve(); problems != nil {
				return unreadable(problems)
			}
		}
		for field, file := range map[string]**models.BrandFile{"logo": &b.Logo, "logoDark": &b.LogoDark, "icon": &b.Icon, "font": &b.Font} {
			if !data.Has(field) {
				continue
			}
			if *file, err = chosen(ctx, field, data.String(field)); err != nil {
				return err
			}
		}
		if data.Has("theme") {
			if b.Theme = data.String("theme"); b.Theme != "" {
				if known, err := tenant.Query[models.Theme](ctx).WhereEq("ulid", b.Theme).Exists(ctx); err != nil {
					return err
				} else if !known {
					return missing("theme")
				}
			}
		}
		if parts := changed(before, *b); len(parts) > 0 {
			return audit.Record(ctx, models.BrandChanged, audit.OfOrganization(ctx), audit.Details{"changed": parts})
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	shown, err := shownBrand(r, organization)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// changed are the parts that are not the same in two brands.
func changed(before, after models.Brand) []string {
	file := func(f *models.BrandFile) string {
		if f == nil {
			return ""
		}

		return f.ULID
	}
	var parts []string
	for _, part := range [][3]string{
		{"name", before.Name, after.Name}, {"accent", before.Accent, after.Accent},
		{"logo", file(before.Logo), file(after.Logo)}, {"logoDark", file(before.LogoDark), file(after.LogoDark)},
		{"icon", file(before.Icon), file(after.Icon)}, {"font", file(before.Font), file(after.Font)}, {"theme", before.Theme, after.Theme},
	} {
		if part[1] != part[2] {
			parts = append(parts, part[0])
		}
	}

	return parts
}

// oneLine refuses what would end the line of a name: it goes in the subject of emails.
func oneLine(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' })
}

func chosen(ctx context.Context, field, ulid string) (*models.BrandFile, error) {
	if ulid == "" {
		return nil, nil
	}
	file, err := tenant.Query[models.Attachment](ctx).WhereEq("purpose", models.ForBrand).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) || err == nil && (file.Family != nil) != (field == "font") {
		return nil, missing(field)
	}
	if err != nil {
		return nil, err
	}
	found := &models.BrandFile{ULID: file.ULID, Width: int(file.Width), Height: int(file.Height)}
	if file.Family != nil {
		found.Family = *file.Family
	}

	return found, nil
}

func missing(field string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no such one.", map[string][]string{field: {"exists"}})
}

func colorOrNone(text string) bool { return text == "" || look.IsColor(text) }

func unreadable(problems []look.Problem) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ThemeUnreadable, "People could not read what is written with these colors.",
		map[string]any{"problems": problems})
}

type theme struct {
	ULID  string     `json:"ulid"`
	Name  string     `json:"name"`
	Theme look.Theme `json:"theme"`
	Look  look.Look  `json:"look"`
}

func shownTheme(t *models.Theme) (*theme, error) {
	body, err := t.Look()
	if err != nil {
		return nil, err
	}
	all, _ := body.Resolve()

	return &theme{t.ULID, t.Name, body, all}, nil
}

func IndexThemes(r *web.Request) *web.Response {
	found, err := tenant.Query[models.Theme](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]*theme, len(found))
	for i := range found {
		if shown[i], err = shownTheme(&found[i]); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(shown)
}

// maxThemes is how many each organization has.
const maxThemes = 100

func StoreTheme(r *web.Request) *web.Response {
	data, body, err := readTheme(r, "required", nil)
	if err != nil {
		return web.Fail(err)
	}
	count, err := tenant.Query[models.Theme](r).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= maxThemes {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many themes.", map[string][]string{"name": {"max"}}))
	}
	made := &models.Theme{Name: data.String("name"), Body: body}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Create(ctx, made); err != nil {
			return err
		}

		return audit.Record(ctx, models.ThemeCreated, audit.OfTheme(made), nil)
	})
	if err != nil {
		return web.Fail(err)
	}

	return answerTheme(made, api.Created)
}

func UpdateTheme(r *web.Request) *web.Response {
	found, err := findTheme(r)
	if err != nil {
		return web.Fail(err)
	}
	data, body, err := readTheme(r, "required", &found.ID)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.ThemeChanged, audit.OfTheme(&found), nil, func(ctx context.Context) error {
		return model.Update(ctx, &found, db.Values{"name": data.String("name"), "body_json": body})
	})
	if err != nil {
		return web.Fail(err)
	}

	return answerTheme(&found, api.OK)
}

func answerTheme(t *models.Theme, answer func(any) *web.Response) *web.Response {
	shown, err := shownTheme(t)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown)
}

// DestroyTheme leaves the dashboards that had it with the usual look.
func DestroyTheme(r *web.Request) *web.Response {
	found, err := findTheme(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.ThemeDeleted, audit.OfTheme(&found), nil, func(ctx context.Context) error { return model.Delete(ctx, &found) })
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func findTheme(r *web.Request) (models.Theme, error) {
	return tenant.Query[models.Theme](r).WhereEq("ulid", r.PathValue("theme")).First(r)
}

// CheckTheme tells how colors would look, and what nobody could read, before they are saved.
func CheckTheme(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err == nil {
		data, err = data.Validate(r, themeFields()...)
	}
	if err != nil {
		return web.Fail(err)
	}
	all, problems := themeIn(data).Resolve()

	return api.OK(struct {
		Look     look.Look      `json:"look"`
		Problems []look.Problem `json:"problems"`
	}{all, append([]look.Problem{}, problems...)})
}

func themeFields() []input.Field {
	fields := []input.Field{
		input.F("theme", "required|array"),
		input.F("theme.mode", "sometimes", input.In(look.Modes...)),
		input.F("theme.radius", fmt.Sprintf("sometimes|nullable|integer|min:0|max:%d", look.MaxRadius)),
		input.F("theme.spacing", "sometimes|nullable", input.In(look.Spacings...)),
		input.F("theme.palette", fmt.Sprintf("sometimes|nullable|array|max:%d", look.MaxPalette)),
		input.F("theme.palette.*", "string", input.Matching(look.IsColor)),
	}
	for _, mode := range []string{"theme.light", "theme.dark"} {
		fields = append(fields, input.F(mode, "sometimes|nullable|array"))
		for _, name := range []string{".accent", ".page", ".card", ".text"} {
			fields = append(fields, input.F(mode+name, "sometimes|nullable|string", input.Matching(colorOrNone)))
		}
	}

	return fields
}

func themeIn(data input.Data) look.Theme {
	colors := func(mode string) look.Colors {
		return look.Colors{
			Accent: data.String(mode + ".accent"), Page: data.String(mode + ".page"),
			Card: data.String(mode + ".card"), Text: data.String(mode + ".text"),
		}
	}
	theme := look.Theme{
		Mode: data.String("theme.mode"), Light: colors("theme.light"), Dark: colors("theme.dark"),
		Spacing: data.String("theme.spacing"), Palette: data.Strings("theme.palette"),
	}
	if theme.Mode == "" {
		theme.Mode = look.Auto
	}
	if radius := data.IntOrNil("theme.radius"); radius != nil {
		theme.Radius = new(int(*radius))
	}

	return theme
}

func readTheme(r *web.Request, need string, except *int64) (input.Data, string, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, "", err
	}
	data, err = data.Validate(r, append(themeFields(), input.F("name", need+"|string|max:60", tenant.Unique(r, "themes", "name", except)))...)
	if err != nil {
		return data, "", err
	}
	theme := themeIn(data)
	if _, problems := theme.Resolve(); problems != nil {
		return data, "", unreadable(problems)
	}
	body, err := json.Marshal(theme)

	return data, string(body), err
}

type attachment struct {
	ULID   string  `json:"ulid"`
	Type   string  `json:"type"`
	Width  int64   `json:"width"`
	Height int64   `json:"height"`
	Family *string `json:"family,omitzero"`
	// URL is only of the files of a brand. The others are asked for with the dashboard.
	URL string `json:"url,omitzero"`
}

// StorePicture receives one for a card.
func StorePicture(r *web.Request) *web.Response { return store(r, models.ForCard) }

// StoreBrandFile receives a logo, an icon or a font.
func StoreBrandFile(r *web.Request) *web.Response {
	return store(r, models.ForBrand, input.F("kind", "required", input.In("picture", "font")))
}

func store(r *web.Request, purpose string, more ...input.Field) *web.Response {
	data, err := input.ReadExact(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, append(more, input.F("file", fmt.Sprintf("required|file|max:%d", services.From(r).Settings.PictureKB)))...)
	if err != nil {
		return web.Fail(err)
	}
	sent, err := data.File("file").Open()
	if err != nil {
		return web.Fail(err)
	}
	defer sent.Close()
	content, err := io.ReadAll(sent)
	if err != nil {
		return web.Fail(err)
	}
	read := media.Picture
	if data.String("kind") == "font" {
		read = media.Font
	}
	file, err := read(content)
	if err != nil {
		return web.Fail(err)
	}
	kept, err := appearance.Attach(r, purpose, file)
	if err != nil {
		return web.Fail(err)
	}
	shown := attachment{ULID: kept.ULID, Type: kept.Type, Width: kept.Width, Height: kept.Height, Family: kept.Family}
	if purpose == models.ForBrand {
		shown.URL = models.BrandFiles + kept.ULID
	}

	return api.Created(shown)
}

// ShowBrandFile gives a file of a brand to anybody. It never changes: another one has another
// address.
func ShowBrandFile(r *web.Request) *web.Response {
	ulid := r.PathValue("ulid")
	found := tenant.Unscoped[models.Attachment]("a brand is for everybody to see").WhereEq("purpose", models.ForBrand).WhereEq("ulid", ulid)
	tag := `"` + ulid + `"`
	if strings.Contains(strings.Join(r.Header.Values("If-None-Match"), ","), tag) {
		// Who already has it needs only to know that it is still there.
		if known, err := found.Exists(r); err != nil {
			return web.Fail(err)
		} else if known {
			return lasting(web.NoContent().WithStatus(http.StatusNotModified), tag)
		}
	}
	file, err := found.First(r)
	if err != nil {
		return web.Fail(err)
	}

	return lasting(give(&file), tag)
}

func lasting(answer *web.Response, tag string) *web.Response {
	return answer.WithHeader("Cache-Control", "public, max-age=31536000, immutable").WithHeader("ETag", tag).
		// The page of a customer loads the font too.
		WithHeader("Access-Control-Allow-Origin", "*")
}

// Picture answers with a picture of a dashboard that somebody opened. One that is not in
// what they see does not exist for them.
func Picture(ctx context.Context, layout *dashboard.Layout, ulid string) *web.Response {
	file, err := appearance.Picture(ctx, layout, ulid)
	if err != nil {
		return web.Fail(err)
	}

	return give(file).WithHeader("Cache-Control", "private, max-age=3600")
}

// give sends a file that nothing runs in, even when somebody opens its address.
func give(file *models.Attachment) *web.Response {
	return web.Stream(func(w io.Writer) error {
		_, err := w.Write(file.Content)

		return err
	}).WithHeader("Content-Type", file.Type).
		WithHeader("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox").
		WithHeader("X-Content-Type-Options", "nosniff")
}
