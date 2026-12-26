package solutions

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"go.laravel.com/db"

	"app/boards"
	"app/content"
	"app/engine/ordered"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

const maxDependencies = 360

// graph is what a dashboard needs, by ULID.
type graph struct {
	may *permissions.Permissions
	// inside is for a copy in the same organization, which has the pictures and the themes.
	inside    bool
	boards    map[string]*models.Dashboard
	documents map[string]*boards.Document
	widgets   map[string]*models.Widget
	models    map[string]*models.Dataset
	sources   map[string]*models.DataSource
	maps      map[string]*models.RegionMap
	byID      struct {
		models  map[int64]string
		sources map[int64]string
	}
}

// Export writes the draft of a dashboard and everything it needs, the dashboards that a
// click goes to as well. It needs all of it to be open to the member: half of a solution
// would look like a whole one. The same content gives the same bytes.
func Export(ctx context.Context, may *permissions.Permissions, dashboard string) (*Document, []byte, error) {
	document, contents, err := newGraph(may, false).export(ctx, dashboard)
	if err != nil {
		return nil, nil, err
	}
	contents = append(contents, '\n')
	// Nobody should find out in another installation that the file cannot be read.
	_, err = Read(ctx, contents)

	return document, contents, err
}

// Take is Export to make a copy in the same organization, with a hash of what it has. Sources are
// the connections that it reads, by their key.
func Take(ctx context.Context, may *permissions.Permissions, dashboard string) (document *Document, hash string, sources map[string]*models.DataSource, err error) {
	g := newGraph(may, true)
	document, contents, err := g.export(ctx, dashboard)
	if err != nil {
		return nil, "", nil, err
	}
	sources = map[string]*models.DataSource{}
	for ulid, source := range g.sources {
		sources[opaque(sourceKind, ulid)] = source
	}
	sum := sha256.Sum256(contents)

	return document, hex.EncodeToString(sum[:]), sources, nil
}

func newGraph(may *permissions.Permissions, inside bool) *graph {
	g := &graph{
		may: may, inside: inside, boards: map[string]*models.Dashboard{}, documents: map[string]*boards.Document{},
		widgets: map[string]*models.Widget{}, models: map[string]*models.Dataset{}, sources: map[string]*models.DataSource{},
		maps: map[string]*models.RegionMap{},
	}
	g.byID.models, g.byID.sources = map[int64]string{}, map[int64]string{}

	return g
}

func (g *graph) export(ctx context.Context, dashboard string) (*Document, []byte, error) {
	if err := g.follow(ctx, dashboard); err != nil {
		return nil, nil, err
	}
	document, err := g.document(dashboard)
	if err != nil {
		return nil, nil, err
	}
	contents, err := document.canonical()

	return document, contents, err
}

func (g *graph) follow(ctx context.Context, dashboard string) error {
	next := []string{dashboard}
	for len(next) > 0 {
		ulid := next[0]
		next = next[1:]
		if g.boards[ulid] != nil {
			continue
		}
		if err := g.room(); err != nil {
			return err
		}
		board, err := content.Find[models.Dashboard](ctx, g.may, ulid)
		if err != nil {
			return err
		}
		document, err := boards.Draft(board)
		if err != nil {
			return err
		}
		g.boards[ulid], g.documents[ulid] = board, document
		for _, ulid := range document.Layout.Widgets() {
			leads, err := g.addWidget(ctx, ulid)
			if err != nil {
				return err
			}
			next = append(next, leads...)
		}
		next = append(next, document.Layout.Links()...)
		for _, filter := range document.Filters {
			if filter.Source == nil {
				continue
			}
			dataset, err := content.Find[models.Dataset](ctx, g.may, filter.Source.Dataset)
			if err != nil {
				return err
			}
			if err := g.addModel(ctx, dataset); err != nil {
				return err
			}
		}
	}

	return nil
}

func (g *graph) room() error {
	if len(g.boards)+len(g.widgets)+len(g.models)+len(g.sources) >= maxDependencies {
		return refuse("too_many_dependencies", "")
	}

	return nil
}

// addWidget gives the dashboards that a click on the widget goes to.
func (g *graph) addWidget(ctx context.Context, ulid string) (leads []string, err error) {
	if g.widgets[ulid] != nil {
		return nil, nil
	}
	if err := g.room(); err != nil {
		return nil, err
	}
	w, err := content.Find[models.Widget](ctx, g.may, ulid)
	if err != nil {
		return nil, err
	}
	if err := mustKnow(ctx, w); err != nil {
		return nil, err
	}
	g.widgets[ulid] = w
	if w.DatasetID != nil && g.byID.models[*w.DatasetID] == "" {
		dataset, err := content.Query[models.Dataset](ctx, g.may).WhereEq("id", *w.DatasetID).First(ctx)
		if err != nil {
			return nil, err
		}
		if err := g.addModel(ctx, &dataset); err != nil {
			return nil, err
		}
	}
	if err := g.addSource(ctx, w.DataSourceID); err != nil {
		return nil, err
	}
	spec, err := ordered.Decode([]byte(w.Spec))
	if err != nil {
		return nil, fmt.Errorf("the widget %d: %w", w.ID, err)
	}
	if err := g.addMap(ctx, ownMap(spec)); err != nil {
		return nil, err
	}
	for _, target := range targets(spec) {
		if board, _ := inside(target, "dashboard").(string); board != "" {
			leads = append(leads, board)
		}
	}
	cards := inside(inside(inside(inside(spec, "display"), "style"), "mix"), "cards")
	for _, card := range ordered.Entries(cards) {
		ulid, _ := card.(string)
		more, err := g.addWidget(ctx, ulid)
		if err != nil {
			return nil, err
		}
		leads = append(leads, more...)
	}
	if question, err := boards.Reads(w); err != nil || len(question) > 0 {
		return nil, cmp.Or(err, refuse("question_sources", ""))
	}

	return leads, nil
}

func (g *graph) addMap(ctx context.Context, ulid string) error {
	if ulid == "" || g.maps[ulid] != nil {
		return nil
	}
	drawn, err := tenant.Query[models.RegionMap](ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return refuse("map_gone", "region")
	}
	if len(g.maps) == maxMaps {
		return refuse("too_many_dependencies", "")
	}
	g.maps[ulid] = &drawn

	return err
}

func (g *graph) addModel(ctx context.Context, dataset *models.Dataset) error {
	if g.models[dataset.ULID] != nil {
		return nil
	}
	if err := g.room(); err != nil {
		return err
	}
	g.models[dataset.ULID], g.byID.models[dataset.ID] = dataset, dataset.ULID
	if err := g.addSource(ctx, dataset.DataSourceID); err != nil {
		return err
	}

	return semantic.MustKnowAll(ctx, g.sources[g.byID.sources[dataset.DataSourceID]], dataset)
}

// mustKnow refuses a card with something that is hidden from the member: a package has everything
// as it is written.
func mustKnow(ctx context.Context, w *models.Widget) error {
	conceals, err := boards.Conceals(ctx, w)
	if err == nil && conceals {
		err = rowaccess.Refused("row_scope_hidden_parts")
	}

	return err
}

func (g *graph) addSource(ctx context.Context, id int64) error {
	if g.byID.sources[id] != "" {
		return nil
	}
	if err := g.room(); err != nil {
		return err
	}
	source, err := content.Query[models.DataSource](ctx, g.may).WhereEq("id", id).First(ctx)
	if err != nil {
		return err
	}
	g.sources[source.ULID], g.byID.sources[id] = &source, source.ULID

	return nil
}

func (g *graph) document(root string) (*Document, error) {
	document := &Document{
		Format: Format, Version: Version, Name: g.boards[root].Name,
		Sources: []Source{}, Models: []Model{}, Widgets: []Widget{}, Dashboards: []Board{},
		themes: map[string]*int64{},
	}
	keys := References{Sources: map[string]string{}, Models: map[string]string{}, Widgets: map[string]string{}, Boards: map[string]string{}, Maps: map[string]string{}}
	for ulid := range g.maps {
		keys.Maps[ulid] = opaque(mapKind, ulid)
	}
	for ulid := range g.sources {
		keys.Sources[ulid] = opaque(sourceKind, ulid)
	}
	for ulid, dataset := range g.models {
		keys.Models[ulid] = short(dataset.Slug)
	}
	for ulid := range g.widgets {
		keys.Widgets[ulid] = opaque(widgetKind, ulid)
	}
	for ulid, board := range g.boards {
		keys.Boards[ulid] = short(board.Slug)
	}
	document.Key = keys.Boards[root]

	for _, source := range oldest(g.sources, func(s *models.DataSource) int64 { return s.ID }) {
		document.Sources = append(document.Sources, Source{keys.Sources[source.ULID], source.Name, source.Engine})
	}
	for _, dataset := range oldest(g.models, func(d *models.Dataset) int64 { return d.ID }) {
		document.Models = append(document.Models, Model{
			Key: keys.Models[dataset.ULID], Name: dataset.Name, Description: dataset.Description,
			Source: keys.Sources[g.byID.sources[dataset.DataSourceID]], Definition: jsontext.Value(dataset.Definition), Status: dataset.Status,
		})
	}
	for _, drawn := range oldest(g.maps, func(m *models.RegionMap) int64 { return m.ID }) {
		document.Maps = append(document.Maps, Map{keys.Maps[drawn.ULID], drawn.Name, jsontext.Value(drawn.Drawing)})
	}
	widgets := oldest(g.widgets, func(w *models.Widget) int64 { return w.ID })
	slices.SortStableFunc(widgets, func(a, b *models.Widget) int {
		return cmp.Compare(rank(jsontext.Value(a.Spec)), rank(jsontext.Value(b.Spec)))
	})
	for _, w := range widgets {
		spec, err := rewritten(keys.Spec(jsontext.Value(w.Spec)))
		if err != nil {
			return nil, err
		}
		entry := Widget{
			Key: keys.Widgets[w.ULID], Name: w.Name, Description: w.Description,
			Source: keys.Sources[g.byID.sources[w.DataSourceID]], Kind: w.Kind, Spec: spec,
		}
		if w.DatasetID != nil {
			entry.Model = new(keys.Models[g.byID.models[*w.DatasetID]])
		}
		document.Widgets = append(document.Widgets, entry)
	}
	for _, board := range oldest(g.boards, func(d *models.Dashboard) int64 { return d.ID }) {
		draft := g.documents[board.ULID]
		draft.Layout.WithoutWrites()
		if g.inside {
			document.themes[keys.Boards[board.ULID]] = board.ThemeID
		} else {
			// A package is a text to read and compare, so the pictures stay.
			draft.Layout.WithoutPictures()
		}
		layout, err := json.Marshal(draft.Layout)
		if err != nil {
			return nil, err
		}
		filters, err := json.Marshal(draft.Filters)
		if err != nil {
			return nil, err
		}
		entry := Board{Key: keys.Boards[board.ULID], Name: board.Name, Description: board.Description, RefreshIntervalS: board.RefreshIntervalS}
		if entry.Layout, err = rewritten(keys.Layout(layout)); err != nil {
			return nil, err
		}
		if entry.Filters, err = rewritten(keys.Filters(filters)); err != nil {
			return nil, err
		}
		document.Dashboards = append(document.Dashboards, entry)
	}

	return document, nil
}

func rewritten(tree any, err error) (jsontext.Value, error) {
	if err != nil {
		return nil, err
	}

	return json.Marshal(tree)
}

// oldest gives an order that does not change when something gets another name.
func oldest[M any](found map[string]*M, id func(*M) int64) []*M {
	return slices.SortedFunc(func(yield func(*M) bool) {
		for _, one := range found {
			if !yield(one) {
				return
			}
		}
	}, func(a, b *M) int { return cmp.Compare(id(a), id(b)) })
}

// opaque names what has no slug. A key made of the name would be another one after somebody
// changes the name, and the next version would install a copy.
func opaque(kind Kind, ulid string) string { return string(kind) + "-" + digest(ulid) }

func short(slug string) string {
	const longest = 80

	if len(slug) <= longest {
		return slug
	}

	return slug[:longest-25] + "-" + digest(slug)
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])[:24]
}

// rank puts the widgets that read others after them.
func rank(spec jsontext.Value) int {
	if len(mixed(spec)) > 0 {
		return 1
	}

	return 0
}
