package boards

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/audit"
	"app/content"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Publish makes a version of the draft for everybody to see. When it is the same as the
// last version, that one is given again.
func Publish(ctx context.Context, board *models.Dashboard, notes *string) (version *models.DashboardVersion, again bool, err error) {
	err = alone(ctx, board, func(ctx context.Context, last *models.DashboardVersion) error {
		stored, err := freeze(ctx, board)
		if err != nil {
			return err
		}
		sum, err := hash(stored)
		if err != nil {
			return err
		}
		if last != nil && last.ContentHash == sum {
			version, again = last, true
			if board.PublishedVersionID != nil && *board.PublishedVersionID == last.ID {
				return nil
			}

			return show(ctx, board, last, nil)
		}
		version = &models.DashboardVersion{Snapshot: string(stored), ContentHash: sum, Source: "publish", Notes: notes}

		return add(ctx, board, last, version, nil)
	})

	return version, again, err
}

// Rollback publishes an old version again, as a new one, and puts it in the draft.
func Rollback(ctx context.Context, board *models.Dashboard, number int64) (*models.DashboardVersion, error) {
	version := &models.DashboardVersion{Source: "rollback"}
	err := alone(ctx, board, func(ctx context.Context, last *models.DashboardVersion) error {
		old, err := Versions(board).WhereEq("version", number).First(ctx)
		if err != nil {
			return err
		}
		document, err := At(board, &old)
		if err != nil {
			return err
		}
		edited := *board
		if err := Arrange(&edited, &document.Layout, document.Filters); err != nil {
			return err
		}
		version.Snapshot, version.ContentHash = old.Snapshot, old.ContentHash
		version.Notes = new(fmt.Sprintf("rollback to v%d", old.Version))

		return add(ctx, board, last, version, db.Values{
			"layout_json": edited.Layout, "form": edited.Form, "filters_json": edited.Filters, "draft_updated_at": date.Now(ctx),
		})
	})

	return version, err
}

// Uses tells whether the last version of a dashboard reads a connection.
func Uses(ctx context.Context, board *models.Dashboard, source *models.DataSource) (bool, error) {
	shown, err := frozen(ctx, board)
	if err != nil || shown == nil {
		return false, err
	}
	_, reads := shown.DataSources[source.ULID]

	return reads, nil
}

func frozen(ctx context.Context, board *models.Dashboard) (*snapshot, error) {
	last, err := Versions(board).OrderByDesc("version").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	shown := &snapshot{}

	return shown, json.Unmarshal([]byte(last.Snapshot), shown)
}

// Repoint publishes the last version of a dashboard again, with another connection in place of
// one. What is only in the draft stays there.
func Repoint(ctx context.Context, board *models.Dashboard, from, to *models.DataSource) error {
	return alone(ctx, board, func(ctx context.Context, last *models.DashboardVersion) error {
		shown, err := frozen(ctx, board)
		if err != nil || shown == nil {
			return err
		}
		for _, w := range shown.Widgets {
			if w.DataSource != nil && *w.DataSource == from.ULID {
				w.DataSource = &to.ULID
			}
		}
		for dataset, source := range shown.Options {
			if source == from.ULID {
				shown.Options[dataset] = to.ULID
			}
		}
		delete(shown.DataSources, from.ULID)
		shown.DataSources[to.ULID] = frozenSource{to.Name, to.Engine}
		stored, err := json.Marshal(shown, json.Deterministic(true))
		if err != nil {
			return err
		}
		sum, err := hash(stored)
		if err != nil {
			return err
		}

		return add(ctx, board, last, &models.DashboardVersion{Snapshot: string(stored), ContentHash: sum, Source: "publish", Notes: new("connection replaced")}, nil)
	})
}

// alone makes the ones who publish a dashboard at the same time wait for each other. Last
// is nil when there is no version.
func alone(ctx context.Context, board *models.Dashboard, fn func(ctx context.Context, last *models.DashboardVersion) error) error {
	return Alone(ctx, board, func(ctx context.Context) error {
		last, err := Versions(board).OrderByDesc("version").First(ctx)
		if db.IsNotFound(err) {
			return fn(ctx, nil)
		}
		if err != nil {
			return err
		}

		return fn(ctx, &last)
	})
}

func add(ctx context.Context, board *models.Dashboard, last, version *models.DashboardVersion, changes db.Values) error {
	version.DashboardID, version.Version, version.CreatedBy = board.ID, 1, tenant.Author(ctx)
	if last != nil {
		version.Version = last.Version + 1
	}
	if err := model.Create(ctx, version); err != nil {
		return err
	}

	return show(ctx, board, version, changes)
}

// show points the dashboard to a version. Whoever gave it the badge of verified looked at
// another one.
func show(ctx context.Context, board *models.Dashboard, version *models.DashboardVersion, changes db.Values) error {
	values, err := content.Revoke(ctx, models.DashboardKind, board.ID, board.Verification, "dashboard_published")
	if err != nil {
		return err
	}
	if values == nil {
		values = db.Values{}
	}
	maps.Copy(values, changes)
	values["published_version_id"], values["published_at"] = version.ID, date.Now(ctx)
	if err := model.Update(ctx, board, values); err != nil {
		return err
	}

	return audit.Record(ctx, models.PublishedAction, audit.OfDashboard(board), audit.Details{"version": version.Version, "source": version.Source})
}

// freeze writes the snapshot of the draft, or tells all that is wrong with it.
func freeze(ctx context.Context, board *models.Dashboard) ([]byte, error) {
	document, err := Draft(board)
	if err != nil {
		return nil, err
	}
	frozen := snapshot{
		Schema: 1, Dashboard: frozenBoard{board.Name, board.Description},
		Layout: jsontext.Value(board.Layout), Filters: jsontext.Value(board.Filters),
		Widgets: map[string]*frozenWidget{}, Datasets: map[string]*frozenDataset{}, DataSources: map[string]frozenSource{},
	}
	found, err := tenant.Query[models.Widget](ctx).WhereIn("ulid", document.Layout.Widgets()).Get(ctx)
	if err != nil {
		return nil, err
	}
	widgets := map[string]*models.Widget{}
	for i := range found {
		widgets[found[i].ULID] = &found[i]
	}

	issues := unnamed(&document.Layout)
	for _, ulid := range document.Layout.Widgets() {
		w := widgets[ulid]
		if w == nil {
			issues = append(issues, unknownWidget(ulid))

			continue
		}
		card, err := read(ctx, w)
		if err != nil {
			return nil, err
		}
		wrong, err := problems(ctx, document.Filters, document.Layout.Bindings(ulid), card)
		if err != nil {
			return nil, err
		}
		issues = append(issues, wrong...)
		if wrong == nil {
			frozen.keep(card)
		}
	}
	for i := range document.Filters {
		filter := &document.Filters[i]
		if filter.Source == nil {
			continue
		}
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("ulid", filter.Source.Dataset).First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		if err == nil {
			if err := frozen.keepOptions(ctx, &dataset); err != nil {
				return nil, err
			}
		} else {
			issues = append(issues, Issue{
				Code: "filter.unknown_options_dataset", Filter: filter.Key, Dataset: filter.Source.Dataset,
				Message: fmt.Sprintf("Filter `%s` sources options from dataset `%s`, which does not exist.", filter.Key, filter.Source.Dataset),
			})
		}
	}
	if issues != nil {
		return nil, refused("The dashboard draft has problems that block publishing.", issues)
	}

	return json.Marshal(frozen, json.Deterministic(true))
}

// unnamed are the numbers of a text whose question is not in the layout.
func unnamed(layout *dashboard.Layout) (issues []Issue) {
	for _, key := range slices.Sorted(maps.Keys(layout.Cited())) {
		if !slices.ContainsFunc(layout.Figures, func(figure dashboard.Figure) bool { return figure.Key == key }) {
			issues = append(issues, Issue{Code: "layout.unknown_figure", Param: key, Message: "A text has a number of `" + key + "`, which is no question of the dashboard."})
		}
	}

	return issues
}

func (s *snapshot) keep(card *Card) {
	kept := &frozenWidget{
		Name: card.Name, Kind: string(card.Kind), Spec: jsontext.Value(card.Widget.Spec), DataSource: &card.Source.ULID,
	}
	s.DataSources[card.Source.ULID] = frozenSource{card.Source.Name, card.Source.Engine}
	if dataset := card.Dataset; dataset != nil {
		kept.Dataset = &dataset.ULID
		s.Datasets[dataset.ULID] = &frozenDataset{dataset.Name, jsontext.Value(dataset.Definition), dataset.Version}
	}
	s.keepFeeds(card)
	s.Widgets[card.Widget.ULID] = kept
}

// keepOptions has the model that the options of a filter come from.
func (s *snapshot) keepOptions(ctx context.Context, dataset *models.Dataset) error {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.Options == nil {
		s.Options = map[string]string{}
	}
	s.Options[dataset.ULID] = source.ULID
	s.DataSources[source.ULID] = frozenSource{source.Name, source.Engine}
	s.Datasets[dataset.ULID] = &frozenDataset{dataset.Name, jsontext.Value(dataset.Definition), dataset.Version}

	return nil
}

// problems are what would make a card fail in front of who reads it.
func problems(ctx context.Context, filters []dashboard.Filter, bindings map[string]dashboard.Binding, card *Card) ([]Issue, error) {
	ulid, named := card.Widget.ULID, "`"+card.Name+"`"
	spec, err := specOf(string(card.Kind), card.Widget.Spec)
	if err != nil {
		return nil, fmt.Errorf("the widget %d: %w", card.Widget.ID, err)
	}
	card.Spec = spec
	switch {
	case card.lacksModel():
		return []Issue{{Code: "widget.missing_dataset", Widget: ulid, Message: "Widget " + named + " has no dataset — it cannot be published."}}, nil
	case card.Source == nil:
		return []Issue{{Code: "widget.missing_data_source", Widget: ulid, Message: "Widget " + named + " has no data source — it cannot be published."}}, nil
	}
	err = card.open(card.Widget.Spec, kept(ctx, card.Source))
	if refused, ok := errors.AsType[*failure.Error](err); ok && len(spec.Sources()) > 0 {
		return []Issue{{Code: "widget.missing_question_source", Widget: ulid, Message: "Widget " + named + ": " + refused.Message}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the widget %d: %w", card.Widget.ID, err)
	}

	var issues []Issue
	params := card.reach().Params
	for _, key := range slices.Sorted(maps.Keys(bindings)) {
		binding := bindings[key]
		if !slices.ContainsFunc(filters, func(f dashboard.Filter) bool { return f.Key == key }) {
			issues = append(issues, Issue{
				Code: "binding.unknown_filter", Widget: ulid, Filter: key,
				Message: "Binding references filter `" + key + "`, which is not declared on the dashboard.",
			})
		}
		if binding.Target != dashboard.ToParam {
			continue
		}
		param := cmp.Or(binding.Param, key)
		if _, declared := params[param]; !declared {
			issues = append(issues, Issue{
				Code: "binding.unknown_param", Widget: ulid, Param: param,
				Message: "Binding targets param `" + param + "`, which widget " + named + " does not declare.",
			})
		}
	}

	return issues, nil
}

func (s *snapshot) reads(source *models.DataSource) bool {
	_, read := s.DataSources[source.ULID]

	return read
}

// ReadsFrom tells whether a version of a dashboard has something of a data source.
func ReadsFrom(version *models.DashboardVersion, source *models.DataSource) (bool, error) {
	var stored snapshot
	if err := json.Unmarshal([]byte(version.Snapshot), &stored); err != nil {
		return false, fmt.Errorf("the version %d of a dashboard: %w", version.ID, err)
	}

	return stored.reads(source), nil
}

// Summary is what a version tells to who compares it with another one. The definitions of
// the models are most of its size, and stay out, as what the questions read besides their
// models, which who sees the dashboard may not see. Only editors read what the widgets ask.
func Summary(ctx context.Context, may *permissions.Permissions, version *models.DashboardVersion) (any, error) {
	var stored snapshot
	if err := json.Unmarshal([]byte(version.Snapshot), &stored); err != nil {
		return nil, fmt.Errorf("the version %d of a dashboard: %w", version.ID, err)
	}
	stored.withoutFeeds()
	for _, dataset := range stored.Datasets {
		dataset.Definition = nil
	}
	closed, err := rowaccess.Ruled(ctx)
	if err != nil {
		return nil, err
	}
	if !closed {
		lake, err := rowaccess.LakeOfOthers(ctx)
		if err != nil {
			return nil, err
		}
		closed = lake != nil && stored.reads(lake)
	}
	if closed {
		return stored, stored.blank()
	}
	if !tenant.Role(ctx).Includes(models.Editor) {
		for _, w := range stored.Widgets {
			w.Spec = nil
		}
	}

	layout, err := layoutOf(string(stored.Layout))
	if err != nil {
		return nil, err
	}
	if err := CloseLinks(ctx, may, &layout); err != nil {
		return nil, err
	}
	stored.Layout, err = json.Marshal(layout)

	return stored, err
}
