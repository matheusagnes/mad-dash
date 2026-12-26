package transforms

import (
	"encoding/json/jsontext"
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/input"
	"app/models"
	"app/permissions"
	"app/transforms"
	"app/versions"
)

type version struct {
	Version      int64             `json:"version"`
	Label        string            `json:"label"`
	Description  *string           `json:"description"`
	Changes      jsontext.Value    `json:"changes"`
	RestoredFrom *int64            `json:"restoredFrom"`
	CreatedBy    *content.Person   `json:"createdBy"`
	CreatedAt    *string           `json:"createdAt"`
	Content      *transforms.Saved `json:"content"`
}

func describe(v *models.ContentVersion) (version, error) {
	shown := version{
		Version: v.Version, Label: v.Name, Description: v.Description, Changes: jsontext.Value(v.Changes),
		RestoredFrom: v.RestoredFrom, CreatedAt: api.Time(&v.CreatedAt),
	}
	if v.Author != nil {
		shown.CreatedBy = &content.Person{ULID: v.Author.ULID, Name: v.Author.Name}
	}
	var err error
	shown.Content, err = transforms.Read(v)

	return shown, err
}

// Versions are what a table was made of each time somebody saved it, the last first.
func Versions(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := versions.Of(r, models.TransformKind, made.ID).With("author").OrderByDesc("version").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]version, len(page.Items()))
	for i := range page.Items() {
		if shown[i], err = describe(&page.Items()[i]); err != nil {
			return web.Fail(err)
		}
	}

	return api.Page(page, shown)
}

// Restore saves a version again, as a new one.
func Restore(r *web.Request) *web.Response {
	made, source, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	number, err := strconv.ParseInt(r.PathValue("version"), 10, 32)
	if err != nil {
		return web.Fail(api.NotFound())
	}
	found, err := versions.Of(r, models.TransformKind, made.ID).WhereEq("version", number).First(r)
	if err != nil {
		return web.Fail(err)
	}
	saved, err := transforms.Read(&found)
	if err != nil {
		return web.Fail(err)
	}
	var dataset *models.Dataset
	if saved.DatasetULID != nil {
		may, err := permissions.Of(r)
		if err != nil {
			return web.Fail(err)
		}
		if dataset, err = content.Find[models.Dataset](r, may, *saved.DatasetULID); err != nil {
			return web.Fail(err)
		}
	}
	if err := transforms.Restore(r, source, made, &found, dataset, r.User[models.User]().Service); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

// Opening shows a table to everybody who sees the lake, or takes that back.
func Opening(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("open", "required|boolean")); err != nil {
		return web.Fail(err)
	}
	decide := transforms.Close
	if data.Bool("open") {
		decide = transforms.Open
	}
	if err := decide(r, made); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

// Convert writes a table with the rows of a model.
func Convert(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("datasetUlid", "required|string|max:26"),
		input.F("name", "required|string|max:63"),
		input.F("label", "required|string|max:120"),
		input.F("tags", "sometimes|list|max:20"),
		input.F("tags.*", "required|string|max:40"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	dataset, err := content.Find[models.Dataset](r, may, data.String("datasetUlid"))
	if err != nil {
		return web.Fail(err)
	}
	source, err := transforms.SourceOf(r, may, dataset)
	if err != nil {
		return web.Fail(err)
	}
	made, err := transforms.Convert(r, source, dataset, data.String("name"), data.String("label"), data.Strings("tags"))
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, made, true)
}

// UseInModel makes the model that a table was written from read the table.
func UseInModel(r *web.Request) *web.Response {
	made, source, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := transforms.ReadBy(r, may, source, made); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}
