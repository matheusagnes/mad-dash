// Package versions shows what a model or a widget was each time somebody saved it, and brings
// a version back.
package versions

import (
	"encoding/json/jsontext"
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/model"
	"app/engine/ordered"
	"app/handlers/lineage"
	"app/input"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
	"app/versions"
)

type version struct {
	Version      int64           `json:"version"`
	Name         string          `json:"name"`
	Description  *string         `json:"description"`
	Changes      jsontext.Value  `json:"changes"`
	RestoredFrom *int64          `json:"restoredFrom"`
	CreatedBy    *content.Person `json:"createdBy"`
	CreatedAt    *string         `json:"createdAt"`
	Current      bool            `json:"current"`
	// Content is the definition of a model, or the spec of a widget. It is not in the lists.
	Content jsontext.Value `json:"content,omitzero"`
}

// subject is a model or a widget.
type subject struct {
	kind    models.Kind
	id      int64
	place   permissions.Place
	dataset *models.Dataset
	widget  *models.Widget
	last    int64
}

// Index lists the versions, the last one first. With a name, only the ones that changed the
// metric, the field or the segment that has it.
func Index(kind models.Kind) web.Handler {
	return func(r *web.Request) *web.Response {
		of, _, err := find(r, kind)
		if err != nil {
			return web.Fail(err)
		}
		data, err := input.Read(r)
		if err != nil {
			return web.Fail(err)
		}
		data, err = data.Validate(r,
			input.F("perPage", "sometimes|integer|between:1,100"),
			input.F("name", "sometimes|string|max:64"),
		)
		if err != nil {
			return web.Fail(err)
		}
		size := 25
		if n := data.IntOrNil("perPage"); n != nil {
			size = int(*n)
		}
		query := versions.Of(r, kind, of.id).With("author").OrderByDesc("version")
		if name := data.String("name"); name != "" {
			query = query.WhereContains("changes", strconv.Quote(name))
		}
		page, err := query.Paginate(r, r.Page(size))
		if err != nil {
			return web.Fail(err)
		}
		found := page.Items()
		shown := make([]version, len(found))
		for i := range found {
			shown[i] = of.describe(&found[i])
		}

		return api.Page(page, shown)
	}
}

func Show(kind models.Kind) web.Handler {
	return func(r *web.Request) *web.Response {
		of, _, err := find(r, kind)
		if err != nil {
			return web.Fail(err)
		}
		found, err := of.at(r)
		if err != nil {
			return web.Fail(err)
		}
		shown := of.describe(found)
		shown.Content = jsontext.Value(found.Body)
		if kind == models.WidgetKind {
			if shown.Content, err = boards.SpecAt(found); err != nil {
				return web.Fail(err)
			}
		}

		return api.OK(shown)
	}
}

// Restore saves a version again, as a new one. Of a model it may be only one part, as a
// metric. When something uses what would go, it says so, and wants to hear "anyway".
func Restore(kind models.Kind) web.Handler {
	return func(r *web.Request) *web.Response {
		of, may, err := find(r, kind)
		if err != nil {
			return web.Fail(err)
		}
		if err := may.MustEditContent(of.place); err != nil {
			return web.Fail(err)
		}
		data, err := input.Read(r)
		if err != nil {
			return web.Fail(err)
		}
		data, err = data.Validate(r, input.F("anyway", "sometimes|boolean"), input.F("name", "sometimes|string|max:64"))
		if err != nil {
			return web.Fail(err)
		}
		found, err := of.at(r)
		if err != nil {
			return web.Fail(err)
		}
		if kind == models.WidgetKind {
			edited, err := boards.WidgetAt(r, may, of.widget, found)
			if err == nil {
				err = boards.RestoreWidget(r, of.widget, edited, found.Version)
			}
			if err != nil {
				return web.Fail(err)
			}
		} else if err := of.restoreModel(r, found, data.String("name"), data.Bool("anyway")); err != nil {
			return web.Fail(err)
		}
		last, err := versions.Of(r, kind, of.id).With("author").OrderByDesc("version").First(r)
		if err != nil {
			return web.Fail(err)
		}
		of.last = last.Version

		return api.OK(of.describe(&last))
	}
}

func (s *subject) restoreModel(r *web.Request, found *models.ContentVersion, part string, anyway bool) error {
	edited := *s.dataset
	stored, err := ordered.Decode([]byte(found.Body))
	if err != nil {
		return err
	}
	definition, err := model.Parse(stored)
	if err != nil {
		return err
	}
	if part == "" {
		edited.Name, edited.Description = found.Name, found.Description
	} else {
		now, err := semantic.Open(s.dataset)
		if err != nil {
			return err
		}
		whole := now.Definition()
		if !whole.Take(&definition, part) {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "That version has nothing with this name.", map[string]string{"field": "name"})
		}
		definition = whole
	}
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", s.dataset.DataSourceID).First(r)
	if err != nil {
		return err
	}
	if err := semantic.DefineFrom(&edited, definition, source.Engine); err != nil {
		return err
	}
	if !anyway {
		breaks, err := lineage.Consequences(r, s.dataset, definition)
		if err != nil {
			return err
		}
		if len(breaks) > 0 {
			return api.Fail(http.StatusConflict, api.VersionBreaks, "Something uses what this version does not have, or has in another way.",
				map[string]any{"consequences": breaks})
		}
	}

	return semantic.Restore(r, s.dataset, &edited, found.Version)
}

func find(r *web.Request, kind models.Kind) (*subject, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	of := &subject{kind: kind}
	if kind == models.WidgetKind {
		if of.widget, err = content.Find[models.Widget](r, may, r.PathValue("ulid")); err != nil {
			return nil, nil, err
		}
		of.id, of.place = of.widget.ID, permissions.Place{Collection: of.widget.CollectionID, Source: &of.widget.DataSourceID}
	} else {
		if of.dataset, err = content.Find[models.Dataset](r, may, r.PathValue("ulid")); err != nil {
			return nil, nil, err
		}
		of.id, of.place = of.dataset.ID, permissions.Place{Collection: of.dataset.CollectionID, Source: &of.dataset.DataSourceID}
	}
	last, err := versions.Of(r, kind, of.id).Max[*int64](r, "version")
	if last != nil {
		of.last = *last
	}

	return of, may, err
}

func (s *subject) at(r *web.Request) (*models.ContentVersion, error) {
	number, err := strconv.ParseInt(r.PathValue("version"), 10, 32)
	if err != nil {
		return nil, api.NotFound()
	}
	found, err := versions.Of(r, s.kind, s.id).With("author").WhereEq("version", number).First(r)

	return &found, err
}

func (s *subject) describe(v *models.ContentVersion) version {
	shown := version{
		Version: v.Version, Name: v.Name, Description: v.Description, Changes: jsontext.Value(v.Changes),
		RestoredFrom: v.RestoredFrom, CreatedAt: api.Time(&v.CreatedAt), Current: v.Version == s.last,
	}
	if v.Author != nil {
		shown.CreatedBy = &content.Person{ULID: v.Author.ULID, Name: v.Author.Name}
	}

	return shown
}
