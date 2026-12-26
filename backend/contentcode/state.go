// Package contentcode has the content of an organization as files: how each thing is written,
// what some files would change, and applying them. docs/content-as-code.md describes them.
package contentcode

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/solutions"
	"app/tenant"
)

// Kind is a kind of content. It is also the folder of its files.
type Kind string

const (
	Collections Kind = "collections"
	Themes      Kind = "themes"
	Maps        Kind = "maps"
	Models      Kind = "models"
	Snippets    Kind = "snippets"
	Glossary    Kind = "glossary"
	Timelines   Kind = "timelines"
	Cards       Kind = "cards"
	Dashboards  Kind = "dashboards"
)

// Set is what is read of a folder, a repository or an archive. The rest is left alone.
var Set = modelcode.Set{
	Folders: []string{
		string(Collections), string(Themes), string(Maps), string(Models), string(Snippets), string(Glossary), string(Timelines), string(Cards), string(Dashboards),
	},
	Most: 5000, Bytes: 32 << 20,
}

const (
	header    = "# mad-dash content (format version 1). Reference: docs/content-as-code.md"
	termsFile = "glossary/terms.yaml"
)

// ofMap is before the name of a map in a card, for one that is called SP not to be the state.
const ofMap = "maps/"

// The things that lead to others know them by their slugs.

type card struct {
	models.Widget
	collection, model, source string
	dashboard                 string // the only one that it is for, and then its collection is the one of it
}

type snippet struct {
	models.SQLSnippet
	collection string
}

// folder is a collection, which may be inside of another one.
type folder struct {
	models.Collection
	parent string
}

type board struct {
	models.Dashboard
	collection, theme string
	timelines         []string // nil for all that apply
	broken            error    // why the timelines that somebody chose cannot be read
}

type events struct {
	models.Timeline
	dashboard, model string
	list             []models.TimelineEvent
}

// shelf is all that there is of a kind, by what it is called in files.
type shelf[M any] struct {
	kind    Kind
	stored  map[string]*M
	trashed map[string]bool // they still hold their name
	write   func(*M) (*ordered.Map, error)
	next    map[string]*M // what is to be saved
}

func newShelf[M any](kind Kind, write func(*M) (*ordered.Map, error)) *shelf[M] {
	return &shelf[M]{kind, map[string]*M{}, map[string]bool{}, write, map[string]*M{}}
}

// put is for what was read of the database.
func (s *shelf[M]) put(key string, one *M, deleted *time.Time) {
	if deleted != nil {
		s.trashed[key] = true
	} else {
		s.stored[key] = one
	}
}

// Content is all of an organization, as an administrator sees it.
type Content struct {
	models      *semantic.Code
	collections *shelf[folder]
	themes      *shelf[models.Theme]
	maps        *shelf[models.RegionMap]
	snippets    *shelf[snippet]
	terms       *shelf[models.GlossaryTerm]
	timelines   *shelf[events]
	cards       *shelf[card]
	boards      *shelf[board]

	folderSlugs map[int64]string // the ones in the trash too

	slugs solutions.References // by ULID
	ulids solutions.References // by slug
	// The ones of the timelines, which only a dashboard leads to.
	timelineSlugs, timelineULIDs map[string]string
}

// Read is only for who may see everything: a file that left something out would delete it
// when it is applied somewhere else.
func Read(ctx context.Context, may *permissions.Permissions) (*Content, error) {
	code, err := semantic.ReadCode(ctx, may)
	if err != nil {
		return nil, err
	}
	names := func() solutions.References {
		return solutions.References{Models: map[string]string{}, Widgets: map[string]string{}, Boards: map[string]string{}, Goals: map[string]string{}, Maps: map[string]string{}}
	}
	c := &Content{models: code, slugs: names(), ulids: names(), timelineSlugs: map[string]string{}, timelineULIDs: map[string]string{}}
	c.collections = newShelf(Collections, writeCollection)
	c.themes = newShelf(Themes, writeTheme)
	c.maps = newShelf(Maps, writeMap)
	c.snippets = newShelf(Snippets, writeSnippet)
	c.terms = newShelf(Glossary, writeTerm)
	c.timelines = newShelf(Timelines, writeTimeline)
	c.cards = newShelf(Cards, c.writeCard)
	c.boards = newShelf(Dashboards, c.writeBoard)

	c.folderSlugs = map[int64]string{}
	err = each(ctx, tenant.WithTrash[models.Collection](ctx), func(one *models.Collection) {
		c.folderSlugs[one.ID] = one.Slug
		c.collections.put(one.Slug, &folder{Collection: *one}, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}
	for _, one := range c.collections.stored {
		one.parent = c.folderOf(one.ParentID)
	}
	looks := map[int64]string{}
	err = each(ctx, tenant.Query[models.Theme](ctx), func(one *models.Theme) {
		looks[one.ID], c.themes.stored[one.Name] = one.Name, one
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tenant.WithTrash[models.RegionMap](ctx), func(one *models.RegionMap) {
		c.slugs.Maps[one.ULID], c.ulids.Maps[ofMap+one.Name] = ofMap+one.Name, one.ULID
		c.maps.put(one.Name, one, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tenant.WithTrash[models.SQLSnippet](ctx), func(one *models.SQLSnippet) {
		c.snippets.put(one.Name, &snippet{*one, c.folderOf(one.CollectionID)}, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tenant.WithTrash[models.GlossaryTerm](ctx), func(one *models.GlossaryTerm) { c.terms.put(one.Name, one, one.DeletedAt) })
	if err != nil {
		return nil, err
	}

	datasets := map[int64]string{}
	err = each(ctx, tenant.WithTrash[models.Dataset](ctx), func(one *models.Dataset) {
		datasets[one.ID], c.slugs.Models[one.ULID], c.ulids.Models[one.Slug] = one.Slug, one.Slug, one.ULID
	})
	if err != nil {
		return nil, err
	}
	// The goals are not in the files, with their numbers: a card says the name of the one it wants.
	err = each(ctx, tenant.WithTrash[models.Goal](ctx), func(one *models.Goal) {
		name := datasets[one.DatasetID] + "/" + one.Name
		if c.ulids.Goals[name] != "" {
			name = one.ULID
		}
		c.slugs.Goals[one.ULID], c.ulids.Goals[name] = name, one.ULID
	})
	if err != nil {
		return nil, err
	}
	boards := map[int64]string{}
	timelinesOf := map[string]*board{}
	err = each(ctx, tenant.WithTrash[models.Dashboard](ctx), func(one *models.Dashboard) {
		boards[one.ID], c.slugs.Boards[one.ULID], c.ulids.Boards[one.Slug] = one.Slug, one.Slug, one.ULID
		found := &board{Dashboard: *one, collection: c.folderOf(one.CollectionID)}
		if one.ThemeID != nil {
			found.theme = looks[*one.ThemeID]
		}
		timelinesOf[one.Slug] = found
		c.boards.put(one.Slug, found, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tenant.WithTrash[models.Widget](ctx), func(one *models.Widget) {
		c.slugs.Widgets[one.ULID], c.ulids.Widgets[one.Slug] = one.Slug, one.ULID
		found := &card{Widget: *one}
		if one.DashboardID != nil {
			found.dashboard = boards[*one.DashboardID]
		} else {
			found.collection = c.folderOf(one.CollectionID)
		}
		if one.DatasetID != nil {
			found.model = datasets[*one.DatasetID]
		} else {
			found.source = code.Source(one.DataSourceID)
		}
		c.cards.put(one.Slug, found, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}

	happened := map[int64][]models.TimelineEvent{}
	// The ones that goals write stay out: goals are not in the files, and the titles say how they ended.
	err = each(ctx, tenant.Query[models.TimelineEvent](ctx).WhereNull("goal_id").OrderBy("occurred_at"), func(one *models.TimelineEvent) {
		happened[one.TimelineID] = append(happened[one.TimelineID], *one)
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tenant.WithTrash[models.Timeline](ctx), func(one *models.Timeline) {
		c.timelineSlugs[one.ULID], c.timelineULIDs[one.Slug] = one.Slug, one.ULID
		found := &events{Timeline: *one, list: happened[one.ID]}
		if one.DashboardID != nil {
			found.dashboard = boards[*one.DashboardID]
		}
		if one.DatasetID != nil {
			found.model = datasets[*one.DatasetID]
		}
		c.timelines.put(one.Slug, found, one.DeletedAt)
	})
	if err != nil {
		return nil, err
	}
	for _, one := range timelinesOf {
		if one.Timelines == nil {
			continue
		}
		var ulids []string
		if err := json.Unmarshal([]byte(*one.Timelines), &ulids); err != nil {
			one.broken = fmt.Errorf("the timelines of dashboard %d: %w", one.ID, err)
		}
		if ulids != nil {
			one.timelines = []string{}
		}
		for _, ulid := range ulids {
			if slug := c.timelineSlugs[ulid]; slug != "" { // one that was erased is not there
				one.timelines = append(one.timelines, slug)
			}
		}
	}

	return c, nil
}

func (c *Content) folderOf(id *int64) string {
	if id == nil {
		return ""
	}

	return c.folderSlugs[*id]
}

func each[M any](ctx context.Context, query *model.Builder[M], see func(*M)) error {
	found, err := query.OrderBy("id").Get(ctx)
	for i := range found {
		see(&found[i])
	}

	return err
}

// Files writes everything. The same content gives the same bytes, whatever order it was made in.
// What a team wrote at the top of a file in existing is kept. Unreadable names what cannot be
// written, by its file.
func (c *Content) Files(ctx context.Context, existing modelcode.Files) (files modelcode.Files, unreadable []string, err error) {
	files, err = c.models.Files(nil, existing)
	if err != nil {
		return nil, nil, err
	}
	// It lists the models, and would change with each one for nothing.
	delete(files, "index.yaml")
	for _, slug := range c.models.Unreadable {
		unreadable = append(unreadable, "models/"+slug+".yaml")
	}

	name := func(key string) string { return key }
	writeAll := func(broken []string, err error) error {
		unreadable = append(unreadable, broken...)

		return err
	}
	fileOf := fileNames(c.themes.stored)
	snippetFile := fileNames(c.snippets.stored)
	err = cmp.Or(
		writeAll(put(ctx, files, existing, c.collections, name)),
		writeAll(put(ctx, files, existing, c.themes, fileOf)),
		writeAll(put(ctx, files, existing, c.maps, fileNames(c.maps.stored))),
		writeAll(put(ctx, files, existing, c.snippets, snippetFile)),
		writeAll(put(ctx, files, existing, c.timelines, name)),
		writeAll(put(ctx, files, existing, c.cards, name)),
		writeAll(put(ctx, files, existing, c.boards, name)),
	)
	if err != nil || len(c.terms.stored) == 0 {
		return files, unreadable, err
	}

	var terms []any
	for _, name := range sorted(c.terms.stored) {
		term, err := writeTerm(c.terms.stored[name])
		if err != nil {
			return nil, nil, err
		}
		terms = append(terms, term)
	}
	files[termsFile], err = modelcode.WriteDocument(termsFile, header, existing, document("terms", terms))

	return files, unreadable, err
}

// fileNames gives a file to each thing that has a name and not a slug.
func fileNames[M any](stored map[string]*M) func(string) string {
	files, taken := map[string]string{}, map[string]bool{}
	for _, name := range sorted(stored) {
		base := cmp.Or(str.Slug(str.ASCII(name)), "unnamed")
		file := base
		for i := 2; taken[file]; i++ {
			file = fmt.Sprintf("%s-%d", base, i)
		}
		files[name], taken[file] = file, true
	}

	return func(name string) string { return files[name] }
}

func put[M any](ctx context.Context, files, existing modelcode.Files, s *shelf[M], file func(key string) string) (unreadable []string, err error) {
	for _, key := range sorted(s.stored) {
		path := string(s.kind) + "/" + file(key) + ".yaml"
		written, err := s.write(s.stored[key])
		if err != nil {
			// It leads to something that was erased, or was broken by hand in the database.
			tenant.Unreadable(ctx, string(s.kind), 0, err)
			unreadable = append(unreadable, path)

			continue
		}
		if files[path], err = modelcode.WriteDocument(path, header, existing, written); err != nil {
			return nil, err
		}
	}

	return unreadable, nil
}

func sorted[M any](stored map[string]*M) []string {
	var keys []string
	for key := range stored {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	return keys
}

// document takes names and values in turn, and leaves out what an absent name means.
func document(pairs ...any) *ordered.Map {
	d := &ordered.Map{}
	for i := 0; i < len(pairs); i += 2 {
		value := pairs[i+1]
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			if typed == "" {
				continue
			}
		case *string:
			if typed == nil || *typed == "" {
				continue
			}
			value = *typed
		case *int64:
			if typed == nil {
				continue
			}
			value = *typed
		case bool:
			if !typed {
				continue
			}
		}
		d.Set(pairs[i].(string), value)
	}

	return d
}

func writeCollection(one *folder) (*ordered.Map, error) {
	return document("collection", one.Slug, "name", one.Name, "description", one.Description, "color", one.Color, "parent", one.parent,
		"official", one.Official, "restricted", one.Restricted), nil
}

func writeTheme(one *models.Theme) (*ordered.Map, error) {
	look, err := ordered.Decode([]byte(one.Body))

	return document("name", one.Name, "look", look), err
}

func writeMap(one *models.RegionMap) (*ordered.Map, error) {
	drawing, err := ordered.Decode([]byte(one.Drawing))

	return document("name", one.Name, "drawing", drawing), err
}

func writeSnippet(one *snippet) (*ordered.Map, error) {
	return document("name", one.Name, "description", one.Description, "collection", one.collection, "sql", one.SQL), nil
}

func writeTerm(one *models.GlossaryTerm) (*ordered.Map, error) {
	return document("term", one.Name, "definition", one.Definition), nil
}

func writeTimeline(one *events) (*ordered.Map, error) {
	list := []any{}
	for i := range one.list {
		event := &one.list[i]
		at := event.OccurredAt.UTC().Format(time.RFC3339)
		if event.AllDay {
			at = event.OccurredAt.UTC().Format(time.DateOnly)
		}
		list = append(list, document("at", at, "title", event.Title, "description", event.Description, "icon", event.Icon, "color", event.Color))
	}

	return document("timeline", one.Slug, "name", one.Name, "description", one.Description, "icon", one.Icon, "color", one.Color,
		"archived", one.Archived, "dashboard", one.dashboard, "model", one.model, "events", list), nil
}

func (c *Content) writeCard(one *card) (*ordered.Map, error) {
	spec, err := c.slugs.Spec([]byte(one.Spec))

	return document("card", one.Slug, "name", one.Name, "description", one.Description, "collection", one.collection,
		"dashboard", one.dashboard, "kind", one.Kind, "model", one.model, "source", one.source, "spec", spec), err
}

func (c *Content) writeBoard(one *board) (*ordered.Map, error) {
	if one.broken != nil {
		return nil, one.broken
	}
	written, err := withoutPictures(one.Layout)
	if err != nil {
		return nil, err
	}
	layout, err := c.slugs.Layout(written)
	if err != nil {
		return nil, err
	}
	filters, err := c.slugs.Filters([]byte(one.Filters))
	if err != nil {
		return nil, err
	}
	d := document("dashboard", one.Slug, "name", one.Name, "description", one.Description, "collection", one.collection, "theme", one.theme,
		"published", one.PublishedVersionID != nil, "refresh", one.RefreshIntervalS)
	if one.timelines != nil {
		chosen := []any{}
		for _, slug := range one.timelines {
			chosen = append(chosen, slug)
		}
		d.Set(string(Timelines), chosen)
	}
	d.Set("filters", filters)
	d.Set("layout", layout)

	return d, nil
}

// withoutPictures leaves out what is not a text. The pictures of a dashboard stay where it is, and
// so does what writes, which an administrator sets.
func withoutPictures(stored string) ([]byte, error) {
	tree, err := ordered.Decode([]byte(stored))
	if err != nil {
		return nil, err
	}
	layout, err := dashboard.ParseLayout(tree)
	if err != nil {
		return nil, err
	}
	layout.WithoutPictures()
	layout.WithoutWrites()

	return json.Marshal(layout)
}

func refuse(message string, details ...any) error {
	return failure.New(failure.Invalid, message, failure.Details(details...))
}
