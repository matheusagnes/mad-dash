// Package versions shows what a model or a widget was each time somebody saved it, and brings
// a version back.
package versions

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strconv"

	orm "go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/model"
	"app/engine/modelcode"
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
		past, err := of.past(r)
		if err != nil {
			return web.Fail(err)
		}
		query := versions.Of(r, kind, of.id).With("author").OrderByDesc("version")
		if name := data.String("name"); name != "" {
			if past.Whole {
				query = query.WhereContains("changes", strconv.Quote(name))
			} else if query, err = of.changed(r, query, past, name); err != nil {
				return web.Fail(err)
			}
		}
		page, err := query.Paginate(r, r.Page(size))
		if err != nil {
			return web.Fail(err)
		}
		found := page.Items()
		shown := make([]version, len(found))
		for i := range found {
			if !past.Whole {
				if err := silence(&found[i], past); err != nil {
					return web.Fail(err)
				}
			}
			shown[i] = of.describe(&found[i])
		}

		return api.Page(page, shown)
	}
}

func Show(kind models.Kind) web.Handler {
	return func(r *web.Request) *web.Response {
		of, may, err := find(r, kind)
		if err != nil {
			return web.Fail(err)
		}
		found, err := of.at(r)
		if err != nil {
			return web.Fail(err)
		}
		if kind == models.DatasetKind {
			if err := of.mustKnow(r, found); err != nil {
				return web.Fail(err)
			}
		}
		shown := of.describe(found)
		shown.Content = jsontext.Value(found.Body)
		if kind == models.WidgetKind {
			if shown.Content, err = boards.SpecAt(r, may, of.widget, found); err != nil {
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
		} else if err := of.restoreModel(r, may, found, data.String("name"), data.Bool("anyway")); err != nil {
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

func (s *subject) restoreModel(r *web.Request, may *permissions.Permissions, found *models.ContentVersion, part string, anyway bool) error {
	if err := s.mustKnow(r, found); err != nil {
		return err
	}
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
		if err := lineage.MustKeep(r, may, s.dataset, definition); err != nil {
			return err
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

// mustKnow refuses a version of a model to who has a part of it hidden from them, or of what
// the model is now.
func (s *subject) mustKnow(r *web.Request, version *models.ContentVersion) error {
	source, err := tenant.WithTrash[models.DataSource](r).WhereEq("id", s.dataset.DataSourceID).First(r)
	if err != nil {
		return err
	}
	then := *s.dataset
	then.Definition = version.Body

	return semantic.MustKnowAll(r, &source, &then, s.dataset)
}

// past is what the member may know of what a model was. The changes of a widget have no names.
func (s *subject) past(r *web.Request) (*semantic.Past, error) {
	if s.dataset == nil {
		return &semantic.Past{Whole: true}, nil
	}
	scopes, err := semantic.Scopes(r, *s.dataset)
	if err != nil {
		return nil, err
	}

	return semantic.PastOf(r, s.dataset, scopes[s.dataset.DataSourceID])
}

// tells is for the names of the parts that people ask for: not the ones of tables and joins.
func tells(past *semantic.Past, change modelcode.Change, name string) bool {
	return past.Whole || !past.Closed && !slices.Contains(past.Hidden, name) &&
		(change.Section == "fields" || change.Section == "metrics" || change.Section == "segments")
}

// changed keeps the versions that say to the member that they changed a name: how many the
// others are would tell that it exists.
func (s *subject) changed(r *web.Request, query *orm.Builder[models.ContentVersion], past *semantic.Past, name string) (*orm.Builder[models.ContentVersion], error) {
	all, err := versions.Of(r, s.kind, s.id).Get(r)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for i := range all {
		var changes []modelcode.Change
		if err := json.Unmarshal([]byte(all[i].Changes), &changes); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(changes, func(c modelcode.Change) bool {
			return tells(past, c, name) && slices.Contains(slices.Concat(c.Added, c.Removed, c.Changed), name)
		}) {
			ids = append(ids, all[i].ID)
		}
	}

	return query.WhereIn("id", ids), nil
}

// silence takes out of the changes of a version the names that the member may not know.
func silence(version *models.ContentVersion, past *semantic.Past) error {
	var changes []modelcode.Change
	if err := json.Unmarshal([]byte(version.Changes), &changes); err != nil {
		return err
	}
	for i, change := range changes {
		for _, names := range []*[]string{&changes[i].Added, &changes[i].Removed, &changes[i].Changed} {
			*names = slices.DeleteFunc(*names, func(name string) bool { return !tells(past, change, name) })
		}
	}
	written, err := json.Marshal(changes)
	version.Changes = string(written)

	return err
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
