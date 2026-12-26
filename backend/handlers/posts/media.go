package posts

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/engine/social"
	"app/input"
	"app/models"
	"app/posting"
	"app/tenant"
)

type file struct {
	ULID         string  `json:"ulid"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Type         string  `json:"type"`
	Bytes        int64   `json:"bytes"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Seconds      float64 `json:"seconds"`
	Origin       string  `json:"origin"`
	CustomerULID *string `json:"customerUlid"`
	CreatedAt    *string `json:"createdAt"`
}

func fileOf(f *models.PostFile) file {
	return file{ULID: f.ULID, Name: f.Name, Kind: f.Kind, Type: f.Type, Bytes: f.Bytes, Width: f.Width, Height: f.Height, Seconds: f.Seconds, Origin: f.Origin, CreatedAt: api.Time(&f.CreatedAt)}
}

func IndexFiles(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F(customers.Field, "sometimes|nullable|string|max:26")); err != nil {
		return web.Fail(err)
	}
	query := posting.Files(r)
	if ulid := data.String(customers.Field); ulid != "" {
		// What a post of this customer may have: theirs, and the ones of the house.
		of := customers.Visible(r).WhereEq("ulid", ulid).Select("id")
		query = query.WhereGroup(func(q *model.Builder[models.PostFile]) *model.Builder[models.PostFile] {
			return q.WhereNull("customer_id").OrWhereGroup(func(q *model.Builder[models.PostFile]) *model.Builder[models.PostFile] {
				return q.WhereIn("customer_id", of)
			})
		})
	} else if data.Has(customers.Field) {
		query = query.WhereNull("customer_id")
	}
	page, err := query.OrderByDesc("id").Paginate(r, r.Page(50))
	if err != nil {
		return web.Fail(err)
	}
	owners := make([]*int64, len(page.Items()))
	for i, one := range page.Items() {
		owners[i] = one.CustomerID
	}
	names, err := customers.Names(r, owners)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]file, len(page.Items()))
	for i := range page.Items() {
		shown[i] = fileOf(&page.Items()[i])
		if owners[i] != nil && names[*owners[i]] != nil {
			shown[i].CustomerULID = &names[*owners[i]].ULID
		}
	}

	return api.Page(page, shown)
}

func StoreFile(r *web.Request) *web.Response {
	data, err := input.ReadExact(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("file", "required|file"), input.F(customers.Field, "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.Chosen(r, data, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	sent := data.File("file")
	content, err := sent.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer content.Close()
	kept, err := posting.Keep(r, sent.Name, "upload", customer, content)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(fileOf(kept))
}

// File gives a picture or a video to who writes the posts.
func File(r *web.Request) *web.Response {
	found, err := posting.FindFile(r, r.PathValue("file"))
	if err != nil {
		return web.Fail(err)
	}

	return give(posting.PathOf(r, found), found.Type).WithHeader("Cache-Control", "private, max-age=3600")
}

func give(path, kind string) *web.Response {
	return web.File(path).WithHeader("Content-Type", kind).WithHeader("X-Content-Type-Options", "nosniff").WithHeader("Content-Security-Policy", "default-src 'none'; sandbox")
}

// Fetch gives a file to a network, which has no account here: the address was signed for it.
func Fetch(r *web.Request) *web.Response {
	path, kind, err := posting.Fetched(r, r.PathValue("name"))
	if db.IsNotFound(err) {
		err = api.NotFound()
	}
	if err != nil {
		return web.Fail(err)
	}

	return give(path, kind).WithHeader("X-Robots-Tag", "noindex")
}

func DestroyFile(r *web.Request) *web.Response {
	found, err := posting.FindFile(r, r.PathValue("file"))
	if err != nil {
		return web.Fail(err)
	}
	if err := posting.Forget(r, found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

type snippet struct {
	ULID     string          `json:"ulid"`
	Kind     string          `json:"kind"`
	Name     string          `json:"name"`
	Text     string          `json:"text"`
	Customer *customers.Name `json:"customer"`
}

func IndexSnippets(r *web.Request) *web.Response {
	found, err := posting.Snippets(r).OrderBy("kind").OrderBy("name").OrderBy("id").Limit(1000).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := snippets(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func snippets(r *web.Request, found []models.PostSnippet) ([]snippet, error) {
	owners := make([]*int64, len(found))
	for i, one := range found {
		owners[i] = one.CustomerID
	}
	names, err := customers.Names(r, owners)
	shown := make([]snippet, len(found))
	for i, one := range found {
		shown[i] = snippet{ULID: one.ULID, Kind: one.Kind, Name: one.Name, Text: one.Text}
		if one.CustomerID != nil {
			shown[i].Customer = names[*one.CustomerID]
		}
	}

	return shown, err
}

func saveSnippet(r *web.Request, stored *models.PostSnippet, presence string) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("kind", presence+"|string", input.In(models.PostSnippetKinds...)),
		input.F("name", presence+"|string|max:60", input.Matching(func(name string) bool { return input.OneLine(name) && !hasBraces(name) })),
		input.F("text", presence+"|string|max:5000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	isNew := stored.ID == 0
	if isNew {
		if stored.CustomerID, err = customers.Chosen(r, data, nil, true); err != nil {
			return web.Fail(err)
		}
		stored.CreatedBy = tenant.Author(r)
	}
	for field, value := range map[string]*string{"kind": &stored.Kind, "name": &stored.Name, "text": &stored.Text} {
		if data.Has(field) {
			*value = data.String(field)
		}
	}
	taken := posting.Snippets(r).WhereEq("kind", stored.Kind).WhereEq("name", stored.Name).Where("id", "<>", stored.ID)
	if stored.CustomerID == nil {
		taken = taken.WhereNull("customer_id")
	} else {
		taken = taken.WhereEq("customer_id", *stored.CustomerID)
	}
	if is, err := taken.Exists(r); err != nil || is {
		if err == nil {
			err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is one with this name.", map[string][]string{"name": {"unique"}})
		}

		return web.Fail(err)
	}
	answer := api.OK
	if isNew {
		answer, err = api.Created, tenant.Create(r, stored)
	} else {
		err = model.Save(r, stored)
	}
	if err != nil {
		return web.Fail(err)
	}
	shown, err := snippets(r, []models.PostSnippet{*stored})
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func hasBraces(name string) bool {
	for _, letter := range name {
		if letter == '{' || letter == '}' {
			return true
		}
	}

	return false
}

func StoreSnippet(r *web.Request) *web.Response {
	return saveSnippet(r, &models.PostSnippet{}, "required")
}

func UpdateSnippet(r *web.Request) *web.Response {
	found, err := posting.Snippets(r).WhereEq("ulid", r.PathValue("snippet")).First(r)
	if err != nil {
		return web.Fail(err)
	}

	return saveSnippet(r, &found, "sometimes")
}

func DestroySnippet(r *web.Request) *web.Response {
	found, err := posting.Snippets(r).WhereEq("ulid", r.PathValue("snippet")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := tenant.Query[models.PostSnippet](r).WhereEq("id", found.ID).Delete(r); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Shelf lists what the person has in their own library.
func Shelf(r *web.Request) *web.Response {
	login, err := posting.FindLogin(r, r.PathValue("login"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("search", "sometimes|nullable|string|max:120"), input.F("page", "sometimes|nullable|string|max:2000")); err != nil {
		return web.Fail(err)
	}
	shelf, err := posting.Library(r, login, data.String("search"), data.String("page"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shelf)
}

// Bring copies a file of a library here.
func Bring(r *web.Request) *web.Response {
	login, err := posting.FindLogin(r, r.PathValue("login"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("id", "required|string|max:200"), input.F("name", "required|string|max:300"),
		input.F("kind", "required|string", input.In(social.Image, social.Video)), input.F(customers.Field, "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.Chosen(r, data, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	// A file is in no post until somebody puts it there, and the ones that nobody uses go away.
	kept, err := posting.FromLibrary(r, login, data.String("id"), data.String("name"), data.String("kind"), customer)
	if err != nil {
		return web.Fail(err)
	}
	kept.CreatedAt = date.Now(r)

	return api.Created(fileOf(kept))
}
