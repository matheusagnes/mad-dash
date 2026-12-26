package contentcode

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"app/appearance"
	"app/boards"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/places"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
)

// check applies the same rules as the forms of the studio.
func check(ctx context.Context, it item, fields ...input.Field) (input.Data, error) {
	data := input.NewData(it.document)
	_, err := data.Validate(ctx, fields...)

	return data, err
}

// starting is what there is now, or something new.
func starting[M any](now *M) *M {
	next := new(M)
	if now != nil {
		*next = *now
	}

	return next
}

func (w *work) readCollection(it item, now *folder) (*folder, error) {
	data, err := check(context.Background(), it,
		input.F("name", "required|string|max:120"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("color", "sometimes|nullable|string", input.In(models.Colors...)),
		input.F("parent", "sometimes|nullable|string"),
		input.F("official", "sometimes|boolean"),
		input.F("restricted", "sometimes|boolean"),
	)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Slug, next.Name, next.Description, next.Color = it.key, data.String("name"), data.StringOrNil("description"), data.StringOrNil("color")
	next.Official = data.Bool("official")
	if now == nil {
		next.Restricted, next.parent = data.Bool("restricted"), data.String("parent")

		return next, w.nested(next.parent)
	}
	if now.Restricted != data.Bool("restricted") || now.parent != data.String("parent") {
		// Who sees what is decided by somebody who looks at the people, and not by a file.
		w.plan.note("access_kept", "Who may see a collection, and the one that it is in, are not changed by a file.", it.path)
	}

	return next, nil
}

// nested refuses a new collection that would be inside of itself, too deep, or in one that is
// nowhere.
func (w *work) nested(parent string) error {
	for levels := 2; parent != ""; levels++ {
		if levels > permissions.MaxDepth {
			return refuse(fmt.Sprintf("Collections go at most %d deep, and never inside of themselves.", permissions.MaxDepth), "field", "parent", "reason", "too_deep")
		}
		if stored := w.collections.stored[parent]; stored != nil {
			parent = stored.parent

			continue
		}
		at := slices.IndexFunc(w.items[Collections], func(it item) bool { return it.key == parent })
		if at < 0 {
			return unknown("parent", parent)
		}
		above := ""
		if document := w.items[Collections][at].document; document != nil {
			value, _ := document.Get("parent")
			above, _ = value.(string)
		}
		parent = above
	}

	return nil
}

// mayOpen says in the plan that a file takes something to where more people see it.
func (w *work) mayOpen(ctx context.Context, from, to, file string) error {
	if from == to || w.folders != nil {
		return nil
	}
	for to != "" && w.collections.stored[to] == nil {
		next := w.collections.next[to]
		switch {
		case next == nil:
			to = "" // a model makes the one that it names, for everybody
		case next.Restricted:
			return nil
		default:
			to = next.parent
		}
	}
	opens, err := permissions.Opens(ctx, w.folderID(from), w.folderID(to))
	if err == nil && opens != nil {
		w.plan.note("access_opens", "More people will see this where the file takes it.", file)
	}

	return err
}

func (w *work) folderID(slug string) *int64 {
	for id, named := range w.folderSlugs { // one in the trash is closed, and not the same as none
		if named == slug {
			return &id
		}
	}

	return nil
}

func readTheme(ctx context.Context, it item, now *models.Theme) (*models.Theme, error) {
	look, _ := it.document.Get("look")
	sent := document("name", it.key, "theme", look)
	data := input.NewData(sent)
	if _, err := data.Validate(ctx, append(appearance.ThemeFields(), input.F("name", "required|string|max:60"))...); err != nil {
		return nil, err
	}
	theme := appearance.ThemeIn(data)
	if _, problems := theme.Resolve(); problems != nil {
		return nil, refuse("People could not read what is written with these colors.", "reason", "theme_unreadable")
	}
	body, err := json.Marshal(theme)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Name, next.Body = it.key, string(body)

	return next, nil
}

func (w *work) readMap(ctx context.Context, it item, now *models.RegionMap) (*models.RegionMap, error) {
	if _, err := check(ctx, it, input.F("name", "required|string|max:80"), input.F("drawing", "required|array")); err != nil {
		return nil, err
	}
	drawing, _ := it.document.Get("drawing")
	sent, err := json.Marshal(drawing)
	if err != nil {
		return nil, err
	}
	drawn, err := places.Drawn(sent)
	if err != nil {
		return nil, err
	}
	if now == nil && len(w.maps.stored)+len(w.maps.next) >= models.MaxRegionMaps {
		return nil, refuse("There are too many maps.", "reason", "too_many_maps", "max", models.MaxRegionMaps)
	}
	next := starting(now)
	next.Name, next.Drawing, next.Places = it.key, string(drawn.File), drawn.Count()

	return next, nil
}

func (w *work) readSnippet(ctx context.Context, it item, now *snippet) (*snippet, error) {
	data, err := check(ctx, it,
		input.F("name", "required|string|max:80"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("collection", "sometimes|nullable|string"),
		input.F("sql", "required|string|max:20000"),
	)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Name, next.Description, next.SQL = it.key, data.StringOrNil("description"), data.String("sql")
	if next.collection, err = w.inFolder(data); err == nil && now != nil {
		err = w.mayOpen(ctx, now.collection, next.collection, it.path)
	}

	return next, err
}

func readTerm(ctx context.Context, it item, now *models.GlossaryTerm) (*models.GlossaryTerm, error) {
	data, err := check(ctx, it, input.F("term", "required|string|max:80"), input.F("definition", "required|string|max:2000"))
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Name, next.Definition = it.key, data.String("definition")

	return next, nil
}

const mostEvents = 5000

func (w *work) readTimeline(ctx context.Context, it item, now *events) (*events, error) {
	icon := input.In(models.TimelineIcons...)
	data, err := check(ctx, it,
		input.F("name", "required|string|max:120"),
		input.F("description", "sometimes|nullable|string|max:500"),
		input.F("icon", "sometimes|nullable|string", icon),
		input.F("color", "sometimes|nullable|string|max:32"),
		input.F("archived", "sometimes|boolean"),
		input.F("dashboard", "sometimes|nullable|string"),
		input.F("model", "sometimes|nullable|string"),
		input.F("events", fmt.Sprintf("sometimes|nullable|array|max:%d", mostEvents)),
		input.F("events.*", "array:at,title,description,icon,color"),
		input.F("events.*.at", "required|string"),
		input.F("events.*.title", "required|string|max:255"),
		input.F("events.*.description", "sometimes|nullable|string|max:1000"),
		input.F("events.*.icon", "sometimes|nullable|string", icon),
		input.F("events.*.color", "sometimes|nullable|string|max:32"),
	)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Slug, next.Name, next.Description, next.Archived = it.key, data.String("name"), data.StringOrNil("description"), data.Bool("archived")
	next.Icon, next.Color = cmp.Or(data.String("icon"), models.TimelineIcon), cmp.Or(data.String("color"), models.TimelineColor)
	next.dashboard, next.model, next.list = data.String("dashboard"), data.String("model"), nil
	if next.dashboard != "" && next.model != "" {
		return nil, refuse("A timeline is about a dashboard or about a model, and not both.", "field", "model")
	}
	if next.dashboard != "" && w.boards.stored[next.dashboard] == nil && !w.has(Dashboards, next.dashboard) {
		return nil, unknown("dashboard", next.dashboard)
	}
	if next.model != "" && w.datasets[next.model] == nil {
		return nil, unknown("model", next.model)
	}
	listed, _ := data.Get("events")
	happened, _ := listed.([]any)
	for _, one := range happened {
		event := input.NewData(one)
		at, allDay, err := moment(event.String("at"))
		if err != nil {
			return nil, err
		}
		next.list = append(next.list, models.TimelineEvent{
			Title: event.String("title"), Description: event.StringOrNil("description"), Icon: event.StringOrNil("icon"), Color: event.StringOrNil("color"),
			OccurredAt: at, AllDay: allDay,
		})
	}
	slices.SortStableFunc(next.list, func(a, b models.TimelineEvent) int { return a.OccurredAt.Compare(b.OccurredAt) })

	return next, nil
}

// moment reads a whole day, or an instant with its zone.
func moment(text string) (at time.Time, allDay bool, err error) {
	if at, err = time.Parse(time.DateOnly, text); err == nil {
		return at, true, nil
	}
	if at, err = time.Parse(time.RFC3339, text); err != nil {
		return at, false, refuse(fmt.Sprintf("%q is not a day (2026-01-31) nor an instant (2026-01-31T10:00:00Z).", text), "field", "events.at", "value", text)
	}

	return at.UTC().Truncate(time.Second), false, nil
}

func unknown(field, value string) error {
	return refuse(fmt.Sprintf("There is no %s %q, neither here nor in the files.", field, value), "reason", "unknown_reference", "field", field, "value", value)
}

// inFolder reads the collection of a card or of a dashboard.
func (w *work) inFolder(data input.Data) (string, error) {
	slug := data.String("collection")
	if slug != "" && w.collections.stored[slug] == nil && !w.has(Collections, slug) {
		return "", unknown("collection", slug)
	}

	return slug, nil
}

func (w *work) readCard(ctx context.Context, it item, now *card) (*card, error) {
	data, err := check(ctx, it,
		input.F("name", "required|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("collection", "sometimes|nullable|string"),
		input.F("dashboard", "sometimes|nullable|string"),
		input.F("kind", "required", input.In(string(widget.SQL), string(widget.Model), string(widget.Pivot))),
		input.F("model", "sometimes|nullable|string"),
		input.F("source", "sometimes|nullable|string"),
		input.F("spec", "required|array"),
	)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Slug, next.Name, next.Description = it.key, data.String("name"), data.StringOrNil("description")
	if next.collection, err = w.inFolder(data); err != nil {
		return nil, err
	}
	if err := w.onlyOn(next, data.String("dashboard"), now); err != nil {
		return nil, err
	}
	if now != nil && next.dashboard == "" {
		if err := w.mayOpen(ctx, now.collection, next.collection, it.path); err != nil {
			return nil, err
		}
	}
	next.model, next.source = data.String("model"), data.String("source")

	var dataset *models.Dataset
	var source *models.DataSource
	if next.model != "" {
		if dataset = w.datasets[next.model]; dataset == nil {
			return nil, unknown("model", next.model)
		}
		source, next.source = w.sources[dataset.DataSourceID], ""
	} else {
		source = w.sources[w.models.SourceID(next.source)]
	}
	if source == nil {
		return nil, unknown("source", next.source)
	}
	written, _ := data.Get("spec")
	spec, err := lead(written, w.ulids.Spec)
	if err != nil {
		return nil, err
	}

	err = boards.DefineAmong(ctx, &next.Widget, data.String("kind"), spec, dataset, source, w.unsaved)
	if err != nil {
		return nil, err
	}

	return next, nil
}

// onlyOn makes a card be for one dashboard, or puts it in the library. As in the studio, one of
// the library stays there: other dashboards and cards may show it.
func (w *work) onlyOn(next *card, slug string, now *card) error {
	next.dashboard, next.DashboardID = slug, nil
	if slug == "" {
		return nil
	}
	home := w.boards.stored[slug]
	switch {
	case home == nil && !w.has(Dashboards, slug):
		return unknown("dashboard", slug)
	case next.collection != "":
		return refuse("A card that is only for one dashboard goes where it goes. Leave the collection out.", "field", "collection", "reason", "only_on_dashboard")
	case now != nil && now.dashboard != slug:
		return refuse("This card is in the library, or on another dashboard. Give the one of this dashboard another slug.", "field", "dashboard", "reason", "only_on_dashboard")
	}
	next.DashboardID = new(int64)
	if home != nil {
		*next.DashboardID = home.ID
	}

	return nil
}

func (w *work) readBoard(ctx context.Context, it item, now *board) (*board, error) {
	data, err := check(ctx, it,
		input.F("name", "required|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("collection", "sometimes|nullable|string"),
		input.F("theme", "sometimes|nullable|string"),
		input.F("published", "sometimes|boolean"),
		input.F("refresh", "sometimes|nullable|integer", input.In("30", "60", "300", "900", "1800")),
		input.F("timelines", "sometimes|nullable|array|max:100"),
		input.F("timelines.*", "string"),
		input.F("filters", "sometimes|nullable|array"),
		input.F("layout", "required|array"),
	)
	if err != nil {
		return nil, err
	}
	next := starting(now)
	next.Slug, next.Name, next.Description, next.RefreshIntervalS = it.key, data.String("name"), data.StringOrNil("description"), data.IntOrNil("refresh")
	if next.collection, err = w.inFolder(data); err != nil {
		return nil, err
	}
	if now != nil {
		if err := w.mayOpen(ctx, now.collection, next.collection, it.path); err != nil {
			return nil, err
		}
	}
	next.theme = data.String("theme")
	if next.theme != "" && w.themes.stored[next.theme] == nil && !w.has(Themes, next.theme) {
		return nil, unknown("theme", next.theme)
	}
	next.timelines, next.Timelines, next.broken = nil, nil, nil
	if chosen, _ := data.Get("timelines"); chosen != nil {
		next.timelines = append([]string{}, data.Strings("timelines")...)
		ulids := []string{}
		for _, slug := range next.timelines {
			if w.timelines.stored[slug] == nil && !w.has(Timelines, slug) {
				return nil, unknown("timeline", slug)
			}
			ulids = append(ulids, w.timelineULIDs[slug])
		}
		stored, err := json.Marshal(ulids)
		if err != nil {
			return nil, err
		}
		next.Timelines = new(string(stored))
	}

	layout, err := w.layout(it.key, data, now)
	if err != nil {
		return nil, err
	}
	written, _ := data.Get("filters")
	if written == nil {
		written = []any{}
	}
	chosen, err := lead(written, w.ulids.Filters)
	if err != nil {
		return nil, err
	}
	filters, err := dashboard.ParseFilters(chosen)
	if err != nil {
		return nil, err
	}
	if list, _ := written.([]any); len(list) != len(filters) {
		return nil, lost("filters")
	}

	return next, boards.Arrange(&next.Dashboard, layout, filters)
}

// layout reads where the cards go. Reading leaves out what makes no sense, and whoever wrote
// the file has to know of it. The pictures of now stay where they are,
// and so does what writes.
func (w *work) layout(home string, data input.Data, now *board) (*dashboard.Layout, error) {
	sent, _ := data.Get("layout")
	whole := &ordered.Map{}
	if object, ok := sent.(*ordered.Map); ok {
		for name, value := range object.All() {
			whole.Set(name, value)
		}
	}
	for _, name := range []string{"tabs", "items"} { // an empty dashboard needs neither
		if value, _ := whole.Get(name); value == nil {
			whole.Set(name, []any{})
		}
	}
	items, _ := input.NewData(whole).Get("items")
	list, _ := items.([]any)
	written, _ := input.NewData(whole).Get("figures")
	figures, _ := written.([]any)
	shows := slices.Concat(list, figures)
	drawn := 0
	for _, one := range list {
		if input.NewData(one).String("widget") != "" {
			drawn++
		}
		others, _ := input.NewData(one).Get("with") // the ones that are in its chart
		for _, other := range ordered.Entries(others) {
			shows = append(shows, other)
			drawn++
		}
	}
	for _, one := range shows {
		slug := input.NewData(one).String("widget")
		if slug != "" && w.cards.stored[slug] == nil && !w.has(Cards, slug) {
			return nil, unknown("card", slug)
		}
		shown := cmp.Or(w.cardsRead[slug], w.cards.stored[slug])
		if shown != nil && shown.dashboard != "" && shown.dashboard != home {
			return nil, refuse(fmt.Sprintf("The card %q is only for the dashboard %q.", slug, shown.dashboard), "field", "layout", "reason", "only_on_dashboard")
		}
	}
	leading, err := lead(whole, w.ulids.Layout)
	if err != nil {
		return nil, err
	}
	layout, err := dashboard.ParseLayout(leading)
	if err != nil {
		return nil, err
	}
	if len(layout.Items) != len(list) || len(layout.Figures) != len(figures) || len(layout.Cards()) < drawn {
		return nil, lost("layout")
	}
	if layout.Writes() != nil {
		return nil, refuse("A file does not say what writes in a database. Put it on the dashboard in the studio.", "reason", "write_in_file", "field", "layout")
	}
	if keys := layout.Unnamed(); len(keys) > 0 {
		return nil, refuse(fmt.Sprintf("A text has a number of %q, which is not in the figures of the layout.", keys[0]), "reason", "unknown_figure", "field", "layout", "value", keys[0])
	}
	if now == nil {
		if slices.ContainsFunc(layout.Items, func(item dashboard.Item) bool { return item.Note != nil && item.Picture != "" }) {
			return nil, refuse("A file has no pictures. Put them on the dashboard in the studio.", "reason", "picture_in_file", "field", "layout")
		}

		return &layout, nil
	}
	tree, err := ordered.Decode([]byte(now.Layout))
	if err != nil {
		return nil, err
	}
	before, err := dashboard.ParseLayout(tree)
	if err != nil {
		return nil, err
	}
	layout.PicturesOf(&before)

	return &layout, nil
}

func lost(field string) error {
	return refuse("Something in this file has a wrong shape and would be lost.", "reason", "invalid_layout", "field", field)
}

// lead puts the ULIDs in the places of the slugs.
func lead(value any, change func(jsontext.Value) (any, error)) (any, error) {
	written, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	changed, err := change(written)
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		field := ""
		if refused.Details != nil {
			value, _ := refused.Details.Get("field")
			field, _ = value.(string)
		}

		return nil, refuse("It leads to something that is neither here nor in the files.", "reason", "unknown_reference", "field", field)
	}

	return changed, err
}
