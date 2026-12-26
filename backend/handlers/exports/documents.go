package exports

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/document"
	"app/engine/sheet"
	"app/exports"
	"app/input"
	"app/models"
	"app/services"
)

const (
	maxWordKB = 5 << 10
	wordType  = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

// IndexDocuments has the templates of a widget, for who sees it.
func IndexDocuments(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := exports.Templates(r, widget.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	mayEdit := exports.MayClose(r, may, widget)
	shown := make([]models.DocumentTemplateSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary(mayEdit)
	}

	return api.OK(struct {
		Documents []models.DocumentTemplateSummary `json:"documents"`
		MayEdit   bool                             `json:"mayEdit"`
		// AsPDF says whether this installation makes a PDF of a file of a word processor.
		AsPDF bool `json:"asPdf"`
	}{shown, mayEdit, services.From(r).Converter != nil})
}

func StoreDocument(r *web.Request) *web.Response { return save(r, false) }

// UpdateDocument changes what was sent, and leaves the rest.
func UpdateDocument(r *web.Request) *web.Response { return save(r, true) }

func save(r *web.Request, isStored bool) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var stored *models.DocumentTemplate
	need, except := "required", (*int64)(nil)
	if isStored {
		found, err := exports.Templates(r, widget.ID).WhereEq("ulid", r.PathValue("document")).First(r)
		if err != nil {
			return web.Fail(err)
		}
		stored, need, except = &found, "sometimes", &found.ID
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", need+"|string|max:120"),
		input.F("file", fmt.Sprintf("sometimes|file|max:%d", maxWordKB)),
		input.F("labels", "sometimes|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var word []byte
	var labels *document.Labels
	if file := data.File("file"); file != nil {
		if strings.ToLower(filepath.Ext(file.Name)) != ".docx" {
			return web.Fail(invalid("file", "mimes"))
		}
		opened, err := file.Open()
		if err != nil {
			return web.Fail(err)
		}
		defer opened.Close()
		if word, err = io.ReadAll(opened); err != nil {
			return web.Fail(err)
		}
	} else if sent, has := data.Get("labels"); has {
		text, err := json.Marshal(sent)
		if err != nil {
			return web.Fail(err)
		}
		if labels = new(document.Labels); json.Unmarshal(text, labels) != nil {
			return web.Fail(invalid("labels", "array"))
		}
	} else if stored == nil {
		return web.Fail(invalid("file", "required"))
	}
	name := data.String("name")
	if stored != nil && name == "" {
		name = stored.Name
	}
	same, err := exports.Templates(r, widget.ID).WhereEq("name", name).First(r)
	if err == nil && (except == nil || same.ID != *except) {
		return web.Fail(invalid("name", "unique"))
	}
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	made, err := exports.SaveTemplate(r, may, widget, stored, name, word, labels)
	if err != nil {
		return web.Fail(err)
	}
	if isStored {
		return api.OK(made.Summary(true))
	}

	return api.Created(made.Summary(true))
}

func invalid(field, rule string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{field: {rule}})
}

// DocumentFields are the columns that a template of the widget may name. There are none when the table
// cannot be read by itself.
func DocumentFields(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	names, err := exports.Fields(r, may, widget)
	if err != nil {
		return web.Fail(err)
	}
	if names == nil {
		names = []string{}
	}

	return api.OK(names)
}

// StarterDocument is a template with the columns of the widget, to be changed in a word processor.
func StarterDocument(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("locale", "sometimes|nullable|string", input.In(Locales...))); err != nil {
		return web.Fail(err)
	}
	content, err := exports.Starter(r, may, widget, *Reader(r, data))
	if err != nil {
		return web.Fail(err)
	}

	return wordFile(widget.Name, content)
}

// FileDocument is the file as it was sent, for who may change it.
func FileDocument(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if !exports.MayClose(r, may, widget) {
		return web.Fail(api.NotFound())
	}
	found, err := exports.Templates(r, widget.ID).WhereEq("ulid", r.PathValue("document")).WhereNotNull("word").First(r)
	if err != nil {
		return web.Fail(err)
	}

	return wordFile(found.Name, found.Word)
}

func wordFile(name string, content []byte) *web.Response {
	return web.Attachment(sheet.FileName(name, sheet.DOCX), bytes.NewReader(content)).
		WithHeader("Content-Type", wordType).WithHeader("Cache-Control", "private, no-store")
}

func DestroyDocument(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := exports.MustEdit(may, widget); err != nil {
		return web.Fail(err)
	}
	found, err := exports.Templates(r, widget.ID).WhereEq("ulid", r.PathValue("document")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
