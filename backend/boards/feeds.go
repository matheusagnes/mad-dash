package boards

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"

	"app/api"
	"app/engine/failure"
	"app/engine/meaning"
	enginemodel "app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

const (
	maxFeeds     = 20 // of one card, with the ones that they read
	maxFeedDepth = 5
)

// Feed is something that the question of a card reads besides its model: another model, the
// answer to a question that somebody saved, or a table.
type Feed struct {
	Name    string
	Widget  *models.Widget  // nil for a model or a table, and for one that was erased
	Dataset *models.Dataset // a table is one that is not stored; nil for a question about another
	Spec    *widget.Spec    // the question, nil for a model or a table
	model   *sqlgen.Model   // of Dataset, as it is written, and nil without it
}

// feeds are the ones of a card, each after the ones that it reads.
type feeds struct {
	order []sqlgen.Source
	of    map[sqlgen.Source]*Feed
}

// finder gives what a question names. A nil Feed is for what is not there.
type finder func(source sqlgen.Source) (*Feed, error)

// feedsOf finds everything that a question reads, and what that reads in turn. Self is the
// widget that asks, which nothing that it reads can read.
func feedsOf(spec *widget.Spec, self sqlgen.Source, name string, find finder) (*feeds, error) {
	all := &feeds{of: map[sqlgen.Source]*Feed{}}
	path, names := []sqlgen.Source{self}, []string{name}
	var gather func(spec *widget.Spec) error
	gather = func(spec *widget.Spec) error {
		for _, source := range spec.Sources() {
			if at := slices.Index(path, source); at >= 0 {
				around := strings.Join(append(slices.Clone(names[at:]), names[at]), " → ")

				return failure.New(failure.InvalidWidget, "A question cannot read its own answer: "+around+".",
					failure.Details("reason", "source_cycle", "path", around))
			}
			if all.of[source] != nil {
				continue
			}
			feed, err := find(source)
			if err != nil {
				return err
			}
			if feed == nil {
				return failure.New(failure.InvalidWidget, "What this question reads is not there any more.", failure.Details("reason", "source_missing"))
			}
			if len(all.of) == maxFeeds || len(path) > maxFeedDepth {
				return failure.New(failure.InvalidWidget, "This question reads too many others.",
					failure.Details("reason", "source_depth", "max", maxFeeds, "depth", maxFeedDepth))
			}
			if feed.Spec != nil {
				path, names = append(path, source), append(names, feed.Name)
				if err := gather(feed.Spec); err != nil {
					return err
				}
				path, names = path[:len(path)-1], names[:len(names)-1]
			}
			all.of[source], all.order = feed, append(all.order, source)
		}

		return nil
	}

	return all, gather(spec)
}

// open gives each one as view makes the models, for the question of a card to read.
func (f *feeds) open(engine string, today period.Day, view func(*sqlgen.Model) *sqlgen.Model) (map[sqlgen.Source]*sqlgen.Model, error) {
	opened := map[sqlgen.Source]*sqlgen.Model{}
	for _, source := range f.order {
		feed := f.of[source]
		m := feed.model
		if feed.Spec != nil && feed.Spec.Kind == widget.SQL {
			if engine == sqlgen.SQLServer && len(feed.Spec.Reads) > 0 {
				return nil, failure.New(failure.InvalidWidget, "SQL Server cannot read '"+feed.Name+"' in another question, because it reads others by a name.",
					failure.Details("reason", "source_kind"))
			}
			values, err := feed.Spec.Values(nil, today)
			if err != nil {
				return nil, err
			}
			cite(values, feed.Spec, opened)
			opened[source] = view(m).Filled(values)

			continue
		}
		if m != nil {
			params, err := sqlgen.ResolveParams(m, nil, today)
			if err != nil {
				return nil, err
			}
			m = view(m).Filled(params)
		} else {
			m = opened[*feed.Spec.Questions()[0].Source]
		}
		m = m.Among(opened)
		if feed.Spec != nil {
			values, err := feed.Spec.Values(nil, today)
			if err != nil {
				return nil, err
			}
			if m, err = sqlgen.Answer(m, *feed.Spec.Query, engine, widget.With(values)); err != nil {
				return nil, unanswered(err)
			}
		}
		opened[source] = m
	}

	return opened, nil
}

// cite adds what a SELECT reads by a name to the values of its parameters.
func cite(values map[string]any, spec *widget.Spec, opened map[sqlgen.Source]*sqlgen.Model) {
	for _, read := range spec.Reads {
		values[read.Name] = sqlgen.Cited{Model: opened[read.Source]}
	}
}

// unanswered is the error of a saved question for who reads its answer in another one. They did
// not write it, and it can be about something that they may not know of: no name is in it.
func unanswered(err error) error {
	if _, ok := errors.AsType[*failure.Error](err); !ok || errors.Is(err, sqlgen.ErrHidden) {
		return err
	}

	return failure.New(failure.InvalidWidget, "A saved question that this one reads cannot be answered any more. Open that question to see why.",
		failure.Details("reason", "source_broken"))
}

// fed finds what the question of the card reads.
func (c *Card) fed(find finder) error {
	if len(c.Spec.Sources()) == 0 {
		return nil
	}
	var err error
	c.feeds, err = feedsOf(c.Spec, sqlgen.Source{Widget: c.Widget.ULID}, c.Name, find)

	return err
}

// view gives the model that the question of the card is about, with everything else that it
// reads, each as view makes it.
func (c *Card) view(today period.Day, view func(*sqlgen.Model) *sqlgen.Model) (*sqlgen.Model, error) {
	if c.feeds == nil {
		return view(c.Model), nil
	}
	opened, err := c.feeds.open(c.Source.Engine, today, view)
	if err != nil {
		return nil, err
	}
	if c.Kind == widget.SQL {
		return nil, nil
	}
	if first := c.Spec.Questions()[0].Source; first != nil {
		return opened[*first].Among(opened), nil
	}

	return view(c.stored).Among(opened), nil
}

// Feeds are what the question of the card reads besides its model.
func (c *Card) Feeds() []*Feed {
	if c.feeds == nil {
		return nil
	}
	all := make([]*Feed, len(c.feeds.order))
	for i, source := range c.feeds.order {
		all[i] = c.feeds.of[source]
	}

	return all
}

// Sees tells whether the member may see everything that the card reads besides its model.
// Losing one of them closes the card: its numbers would tell of it.
func (c *Card) Sees(may *permissions.Permissions) bool {
	return !slices.ContainsFunc(c.Feeds(), func(feed *Feed) bool {
		if feed.Widget != nil {
			return !may.Includes(placeOfWidget(feed.Widget))
		}

		return feed.Spec == nil && feed.Dataset.ID != 0 && !may.Includes(PlaceOf(feed.Dataset))
	})
}

func placeOfWidget(w *models.Widget) permissions.Place {
	return permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}
}

// typed tells whether something that the card reads is a SELECT that somebody wrote, which no
// rule about rows can be put into.
func (c *Card) typed() bool {
	return slices.ContainsFunc(c.Feeds(), func(feed *Feed) bool {
		if feed.model == nil {
			return false
		}
		definition := feed.model.Definition()

		return definition.IsSQL()
	})
}

// Typed tells it of the model too, and of a card that is a SELECT.
func (c *Card) Typed() bool {
	if c.Kind == widget.SQL || c.typed() {
		return true
	}
	if c.stored == nil {
		return false
	}
	definition := c.stored.Definition()

	return definition.IsSQL()
}

// Written are the definitions and the questions of the feeds, to notice when one changes.
func (c *Card) Written() []any {
	written := []any{}
	for _, feed := range c.Feeds() {
		if feed.Dataset != nil {
			written = append(written, feed.Dataset.Definition)
		}
		if feed.Widget != nil {
			written = append(written, feed.Widget.Spec)
		}
	}

	return written
}

// ErrFeed is for a card that reads something that the member does not see. It does not say what.
var ErrFeed = api.Fail(http.StatusForbidden, api.AuthForbidden, "This question reads something that you do not have access to.",
	map[string]string{"reason": "source_hidden"})

// kept finds what is stored now, in one data source. Its answers have everything: what the
// reader may not know of is taken out of them later.
func kept(ctx context.Context, source *models.DataSource) finder {
	return func(named sqlgen.Source) (*Feed, error) {
		if named.Table != "" {
			schema, err := services.From(ctx).Databases.Whole(ctx, source)
			if err != nil {
				return nil, err
			}
			dataset, _, err := TableIn(ctx, schema.Schema, source, named.Table)
			if err != nil || dataset == nil {
				return nil, err
			}

			return feedOf(named.Table, dataset)
		}
		if named.Model != "" {
			dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("ulid", named.Model).WhereEq("data_source_id", source.ID).First(ctx)
			if err != nil {
				return nil, missing(err)
			}

			return feedOf(dataset.Name, &dataset)
		}
		w, err := tenant.Query[models.Widget](ctx).WhereEq("ulid", named.Widget).WhereEq("data_source_id", source.ID).First(ctx)
		if err != nil {
			return nil, missing(err)
		}
		var dataset *models.Dataset
		if w.DatasetID != nil {
			found, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *w.DatasetID).First(ctx)
			if err != nil {
				return nil, missing(err)
			}
			dataset = &found
		}

		return answerOfWidget(&w, dataset)
	}
}

// Unsaved gives a card or a model that is about to be saved together with the one that reads it.
// A card comes with the model that it is about. It gives nothing for what is only stored.
type Unsaved func(named sqlgen.Source) (*models.Widget, *models.Dataset)

// or finds what is stored for whatever is not about to be saved.
func (u Unsaved) or(source *models.DataSource, find finder) finder {
	if u == nil {
		return find
	}

	return func(named sqlgen.Source) (*Feed, error) {
		w, dataset := u(named)
		switch {
		case w != nil && w.DataSourceID == source.ID:
			return answerOfWidget(w, dataset)
		case w == nil && dataset != nil && dataset.DataSourceID == source.ID:
			return feedOf(dataset.Name, dataset)
		case w != nil || dataset != nil:
			return nil, nil // it is of another connection
		}

		return find(named)
	}
}

func answerOfWidget(w *models.Widget, dataset *models.Dataset) (*Feed, error) {
	if w.DashboardID != nil {
		return nil, failure.New(failure.InvalidWidget, "'"+w.Name+"' is only for one dashboard. Put it in the library to read it in another question.",
			failure.Details("reason", "source_private"))
	}
	feed, err := answerOf(w.Name, dataset, w.Kind, w.Spec)
	if feed != nil {
		feed.Widget = w
	}

	return feed, err
}

// missing makes a row that is not there no error, which is how a finder says it.
func missing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

func feedOf(name string, dataset *models.Dataset) (*Feed, error) {
	m, err := semantic.Open(dataset)

	return &Feed{Name: name, Dataset: dataset, model: m}, err
}

// answerOf is the question of a widget, about a model or, without one, about another question.
// Only its rows can be read: the cells of a table with two axes, and what is calculated once
// the database answered, are not rows of anything.
func answerOf(name string, dataset *models.Dataset, kind, stored string) (*Feed, error) {
	spec, err := specOf(kind, stored)
	if err != nil {
		return nil, err
	}
	if spec.Kind == widget.SQL {
		return selected(name, spec)
	}
	if spec.Query == nil || spec.Goal != nil || slices.ContainsFunc(spec.Questions(), func(q sqlgen.Question) bool {
		return len(q.Calculations) > 0 || slices.ContainsFunc(q.Dimensions, sqlgen.Dimension.NeedsStep)
	}) {
		return nil, errNotASource()
	}
	if dataset == nil {
		if !spec.AsksQuestion() {
			return nil, nil // its model was erased
		}

		return &Feed{Name: name, Spec: spec}, nil
	}
	feed, err := feedOf(name, dataset)
	if err != nil {
		return nil, err
	}
	feed.Spec = spec

	return feed, nil
}

// selected is a model over a SELECT, with a field for each column that it gave when somebody
// saved it.
func selected(name string, spec *widget.Spec) (*Feed, error) {
	native := map[enginemodel.FieldType]string{
		enginemodel.Number: "NUMERIC", enginemodel.String: "TEXT", enginemodel.Date: "DATE", enginemodel.Datetime: "TIMESTAMP", enginemodel.Boolean: "BOOLEAN",
	}
	var columns []meaning.Column
	var given []widget.Answered
	taken := map[string]bool{}
	for _, column := range spec.Answers {
		// The one of "count(*)" needs a name, as "count(*) AS orders", for anybody to ask for it.
		if key := strings.ToLower(column.Name); enginemodel.IsIdentifier(column.Name) && !taken[key] {
			taken[key] = true
			columns, given = append(columns, meaning.Column{Name: column.Name, Native: native[column.Type]}), append(given, column)
		}
	}
	if len(columns) == 0 {
		return nil, failure.New(failure.InvalidWidget, "The columns of that SELECT are not known. Give each one a name, run it, and save it again.",
			failure.Details("reason", "source_columns"))
	}
	definition := meaning.Explore(name, columns)
	definition.Base, definition.SQL, definition.Primary, definition.Tables, definition.Metrics = "sql", spec.SQL, "", nil, nil
	for i := range definition.Fields {
		field := &definition.Fields[i]
		field.Table, field.Column, field.Type = "", given[i].Name, given[i].Type
	}
	m, err := sqlgen.PrepareRows(definition, spec.Declared())

	return &Feed{Name: name, Spec: spec, model: m}, err
}

// errNotASource has no name, as who opens a card that was published may not see what it reads.
func errNotASource() error {
	return failure.New(failure.InvalidWidget, "The answer to that question cannot be read by another one: it is a pivot table, or has calculations.",
		failure.Details("reason", "source_kind"))
}

// feed finds what somebody who writes a question names in it, and gives the model for the
// question. Whatever they may not see is not there.
func (c *Card) feed(ctx context.Context, may *permissions.Permissions, unsaved Unsaved) error {
	find := unsaved.or(c.Source, kept(ctx, c.Source))
	reads := func(named sqlgen.Source) (*Feed, error) {
		if named.Widget != "" {
			// What would go around in a circle is told by its names.
			w, err := tenant.Query[models.Widget](ctx).WhereEq("ulid", named.Widget).WhereEq("data_source_id", c.Source.ID).First(ctx)
			switch {
			case db.IsNotFound(err): // one that is about to be saved, or none
			case err != nil:
				return nil, err
			case !may.Includes(placeOfWidget(&w)):
				return nil, ErrFeed
			}
		}
		if named.Table == "" {
			return find(named)
		}
		if !tenant.Role(ctx).Includes(models.Editor) || tenant.InPage(ctx) {
			return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]models.Role{"requiredRole": models.Editor})
		}
		dataset, err := OfTable(ctx, c.Source, named.Table)
		if err != nil {
			return nil, err
		}

		return feedOf(named.Table, dataset)
	}
	if err := c.fed(reads); err != nil || c.feeds == nil {
		return err
	}
	if !c.Sees(may) {
		return ErrFeed
	}
	known, err := rowaccess.Known(ctx, *c.Source)
	if err != nil {
		return err
	}
	rows := known[c.Source.ID]
	for _, feed := range c.Feeds() {
		if feed.model == nil {
			continue
		}
		if err := feed.model.Closed(rows); err != nil {
			return err
		}
	}
	if c.Kind == widget.SQL {
		return nil
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return err
	}
	c.Model, err = c.view(today, func(m *sqlgen.Model) *sqlgen.Model { return m.For(rows) })
	if err != nil && rows != sqlgen.EveryRow {
		return sqlgen.ErrHidden // nothing here was written by the member, who may not know of what is missing
	}

	return err
}

// Cite gives the values of the names by which a SELECT that is in no widget reads others.
func Cite(ctx context.Context, may *permissions.Permissions, source *models.DataSource, reads []widget.Read) (map[string]any, error) {
	values := map[string]any{}
	if len(reads) == 0 {
		return values, nil
	}
	card := &Card{Widget: &models.Widget{}, Kind: widget.SQL, Source: source, Spec: &widget.Spec{Kind: widget.SQL, Reads: reads}}
	if err := card.feed(ctx, may, nil); err != nil {
		return nil, err
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}

	return values, card.cite(values, today)
}

func (c *Card) cite(values map[string]any, today period.Day) error {
	if c.feeds == nil {
		return nil
	}
	opened, err := c.feeds.open(c.Source.Engine, today, func(m *sqlgen.Model) *sqlgen.Model { return m })
	if err != nil {
		return err
	}
	cite(values, c.Spec, opened)

	return nil
}

// Describe gives something that a question can read, as the member sees it: its name, and a
// model with the fields that it answers with.
func Describe(ctx context.Context, may *permissions.Permissions, source *models.DataSource, named sqlgen.Source) (string, *sqlgen.Model, error) {
	asking := &Card{
		Widget: &models.Widget{}, Kind: widget.Model, Source: source,
		Spec: &widget.Spec{Kind: widget.Model, Query: &sqlgen.Question{Source: &named}},
	}
	if err := asking.feed(ctx, may, nil); err != nil {
		return "", nil, err
	}

	return asking.feeds.of[named].Name, asking.Model, nil
}

// frozenFeed is what a version keeps of something that its cards read.
type frozenFeed struct {
	Name string `json:"name"`
	// Kind and Spec are of a question, over Dataset.
	Kind    string         `json:"kind,omitzero"`
	Spec    jsontext.Value `json:"spec,omitzero"`
	Dataset *string        `json:"dataset,omitzero"`
	// Definition is of a table, which is no model of anybody.
	Definition jsontext.Value `json:"definition,omitzero"`
}

func feedKey(source sqlgen.Source) string {
	switch {
	case source.Widget != "":
		return "widget:" + source.Widget
	case source.Model != "":
		return "model:" + source.Model
	}

	return "table:" + source.Table
}

// keepFeeds has what a card reads besides its model.
func (s *snapshot) keepFeeds(card *Card) {
	if card.feeds == nil {
		return
	}
	if s.Feeds == nil {
		s.Feeds = map[string]*frozenFeed{}
	}
	for source, feed := range card.feeds.of {
		frozen := &frozenFeed{Name: feed.Name}
		switch {
		case feed.Dataset == nil:
		case feed.Dataset.ID == 0:
			frozen.Definition = jsontext.Value(feed.Dataset.Definition)
		default:
			frozen.Dataset = &feed.Dataset.ULID
			s.Datasets[feed.Dataset.ULID] = &frozenDataset{feed.Dataset.Name, jsontext.Value(feed.Dataset.Definition), feed.Dataset.Version}
		}
		if feed.Widget != nil {
			frozen.Kind, frozen.Spec = feed.Widget.Kind, jsontext.Value(feed.Widget.Spec)
		}
		s.Feeds[feedKey(source)] = frozen
	}
}

// withoutFeeds takes them out, with the models that are only there for them.
func (s *snapshot) withoutFeeds() {
	for _, feed := range s.Feeds {
		if feed.Dataset == nil {
			continue
		}
		own := s.Options[*feed.Dataset] != ""
		for _, w := range s.Widgets {
			own = own || w.Dataset != nil && *w.Dataset == *feed.Dataset
		}
		if !own {
			delete(s.Datasets, *feed.Dataset)
		}
	}
	s.Feeds = nil
}

// frozenFeeds finds what the cards of a version read, as it was published.
func (d *Document) frozenFeeds() finder {
	return func(source sqlgen.Source) (*Feed, error) {
		frozen := d.version.Feeds[feedKey(source)]
		if frozen == nil {
			return nil, nil
		}
		var dataset *models.Dataset
		if frozen.Definition != nil {
			dataset = &models.Dataset{Definition: string(frozen.Definition)}
		}
		if frozen.Dataset != nil {
			of := d.version.Datasets[*frozen.Dataset]
			if of == nil {
				return nil, nil
			}
			dataset = &models.Dataset{ULID: *frozen.Dataset, Name: of.Name, Definition: string(of.Definition), Version: of.Version}
		}
		if frozen.Spec == nil {
			return feedOf(frozen.Name, dataset)
		}

		return answerOf(frozen.Name, dataset, frozen.Kind, string(frozen.Spec))
	}
}

// placed adds where each thing that a version reads is kept now, for Sees.
func (d *Document) placed(ctx context.Context) finder {
	find := d.frozenFeeds()

	return func(source sqlgen.Source) (*Feed, error) {
		feed, err := find(source)
		if err != nil || feed == nil {
			return feed, err
		}
		if feed.Dataset != nil && feed.Dataset.ULID != "" {
			if feed.Dataset, err = d.Dataset(ctx, feed.Dataset.ULID); err != nil {
				return nil, err
			}
		}
		if source.Widget != "" {
			w, err := tenant.WithTrash[models.Widget](ctx).WhereEq("ulid", source.Widget).First(ctx)
			if err != nil {
				return feed, missing(err)
			}
			feed.Widget = &w
		}

		return feed, nil
	}
}

// Asked is what is stored of a widget.
func Asked(w *models.Widget) (*widget.Spec, error) { return specOf(w.Kind, w.Spec) }

// Reads are what the question of a widget names besides its model.
func Reads(w *models.Widget) ([]sqlgen.Source, error) {
	spec, err := specOf(w.Kind, w.Spec)
	if err != nil {
		return nil, err
	}

	return spec.Sources(), nil
}
