package monitoring

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/moving"
	"app/semantic"
	"app/services"
	"app/tenant"
	"app/usage"
)

// Finding is something about the content of an organization that somebody may want to mend.
type Finding struct {
	Subject
	// Reason is a code: why it is broken, or what the API answered the last time it failed.
	Reason string `json:"reason,omitzero"`
	// Missing are the names that a broken one needs and that are not there any more.
	Missing []string `json:"missing,omitzero"`
	// Hint, Failures, People and At are of the ones that fail. At is also when an unused one
	// was last seen, or nil.
	Hint     *string `json:"hint,omitzero"`
	Failures int     `json:"failures,omitzero"`
	People   int     `json:"people,omitzero"`
	At       *string `json:"at"`
	// Group is the same for the ones that are equal.
	Group     string  `json:"group,omitzero"`
	CreatedAt *string `json:"createdAt"`
}

// Failing are the cards whose last question to a database went wrong.
func Failing(ctx context.Context, since time.Time) ([]Finding, error) {
	runs := func() *db.Query {
		return db.Table("query_runs").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("widget_id").
			WhereEq("cache_hit", false).Where("created_at", ">=", since)
	}
	last, err := tenant.Query[models.QueryRun](ctx).WhereIn("id", runs().GroupBy("widget_id").SelectRaw("MAX(id)")).
		WhereEq("status", "error").OrderByDesc("id").Get(ctx)
	if err != nil || len(last) == 0 {
		return []Finding{}, err
	}
	ids := make([]int64, len(last))
	for i := range last {
		ids[i] = *last[i].WidgetID
	}
	counts, err := runs().WhereEq("status", "error").WhereIn("widget_id", ids).GroupBy("widget_id").Select("widget_id").
		SelectRaw("COUNT(*) AS failures").SelectRaw("COUNT(DISTINCT user_id) AS people").Get[struct {
		WidgetID         int64
		Failures, People int
	}](ctx)
	if err != nil {
		return nil, err
	}
	widgets, err := tenant.Query[models.Widget](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*models.Widget{}
	for i := range widgets {
		byID[widgets[i].ID] = &widgets[i]
	}
	found := []Finding{}
	for i := range last {
		card := byID[*last[i].WidgetID]
		if card == nil {
			continue // it is in the trash
		}
		one := finding(models.WidgetKind, card.ULID, card.Name, card.CreatedAt)
		one.Reason, one.Hint, one.At = *cmp.Or(last[i].ErrorCode, new(api.QueryFailed)), last[i].ErrorHint, api.Time(&last[i].CreatedAt)
		for _, count := range counts {
			if count.WidgetID == card.ID {
				one.Failures, one.People = count.Failures, count.People
			}
		}
		found = append(found, one)
	}

	return found, nil
}

func finding(kind models.Kind, ulid, name string, created time.Time) Finding {
	return Finding{Subject: Subject{Kind: kind, ULID: ulid, Name: name}, CreatedAt: api.Time(&created)}
}

// Content is everything of an organization that Unused, Duplicated and Broken look at.
type Content struct {
	datasets []models.Dataset
	widgets  []models.Widget
	boards   []models.Dashboard
	placed   map[string][]int64 // the dashboards of each card, by its ULID
	needed   map[string]bool    // the ULIDs of what other cards, and the filters of dashboards, read
}

func ReadContent(ctx context.Context) (*Content, error) {
	c := &Content{placed: map[string][]int64{}, needed: map[string]bool{}}
	var err error
	if c.datasets, err = tenant.Query[models.Dataset](ctx).OrderBy("name").OrderBy("id").Get(ctx); err != nil {
		return nil, err
	}
	if c.widgets, err = tenant.Query[models.Widget](ctx).OrderBy("name").OrderBy("id").Get(ctx); err != nil {
		return nil, err
	}
	if c.boards, err = tenant.Query[models.Dashboard](ctx).OrderBy("name").OrderBy("id").Get(ctx); err != nil {
		return nil, err
	}
	for i := range c.widgets {
		reads, err := boards.Reads(&c.widgets[i])
		if err != nil {
			continue // Broken says it
		}
		for _, source := range reads {
			c.needed[source.Widget], c.needed[source.Model] = true, true
		}
	}
	var published []int64
	for i := range c.boards {
		if id := c.boards[i].PublishedVersionID; id != nil {
			published = append(published, *id)
		}
	}
	versions, err := model.Query[models.DashboardVersion]().WhereIn("id", published).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range c.boards {
		board := &c.boards[i]
		c.place(ctx, board, func() (*boards.Document, error) { return boards.Draft(board) })
		for v := range versions {
			if versions[v].DashboardID == board.ID {
				c.place(ctx, board, func() (*boards.Document, error) { return boards.At(board, &versions[v]) })
			}
		}
	}

	return c, nil
}

func (c *Content) place(ctx context.Context, board *models.Dashboard, read func() (*boards.Document, error)) {
	document, err := read()
	if err != nil {
		tenant.Unreadable(ctx, "dashboard", board.ID, err)

		return
	}
	for i := range document.Filters {
		if from := document.Filters[i].Source; from != nil {
			c.needed[from.Dataset] = true
		}
	}
	for _, ulid := range document.Layout.Widgets() {
		if !slices.Contains(c.placed[ulid], board.ID) {
			c.placed[ulid] = append(c.placed[ulid], board.ID)
		}
	}
}

// alone are the queries that the server makes by itself: nobody looks at them.
var alone = []string{"materialize", "rollup", "warm"}

// Unused is what nobody has looked at since a moment, and that nothing else needs. What is
// newer than it did not have its chance yet.
func (c *Content) Unused(ctx context.Context, since time.Time) ([]Finding, error) {
	views, err := db.Table("usage_events").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("kind", "dashboard_view").
		WhereEq("subject_type", models.DashboardKind).GroupBy("subject_id").Select("subject_id").SelectRaw("MAX(occurred_at) AS latest").
		Get[struct {
		SubjectID int64
		Latest    time.Time
	}](ctx)
	if err != nil {
		return nil, err
	}
	seen := map[int64]time.Time{}
	for _, view := range views {
		seen[view.SubjectID] = view.Latest
	}
	// A program reads its cards, or asks for it in a file, and never opens it.
	read, err := db.Table("query_runs").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("dashboard_id").
		Where("created_at", ">=", since).WhereNotIn("source", alone).Distinct().Pluck[int64](ctx, "dashboard_id")
	if err != nil {
		return nil, err
	}
	// Somebody receives them, without opening them.
	sent, err := tenant.Query[models.DashboardSubscription](ctx).WhereEq("enabled", true).Pluck[int64](ctx, "dashboard_id")
	if err != nil {
		return nil, err
	}
	watched, err := tenant.Query[models.WidgetAlert](ctx).WhereEq("enabled", true).Pluck[int64](ctx, "widget_id")
	if err != nil {
		return nil, err
	}

	found, used := []Finding{}, map[int64]bool{}
	for i := range c.boards {
		board := &c.boards[i]
		latest, ever := seen[board.ID]
		if used[board.ID] = ever && !latest.Before(since) || slices.Contains(sent, board.ID) || slices.Contains(read, board.ID); used[board.ID] || !board.CreatedAt.Before(since) {
			continue
		}
		one := finding(models.DashboardKind, board.ULID, board.Name, board.CreatedAt)
		if ever {
			one.At = api.Time(&latest)
		}
		found = append(found, one)
	}

	ids := make([]int64, len(c.widgets))
	feeds := map[int64]bool{} // the models with cards
	for i := range c.widgets {
		ids[i] = c.widgets[i].ID
		if model := c.widgets[i].DatasetID; model != nil {
			feeds[*model] = true
		}
	}
	drawn, err := usage.Renders(ctx, ids, since)
	if err != nil {
		return nil, err
	}
	for i := range c.widgets {
		card := &c.widgets[i]
		// A dashboard that nobody opens is said by itself, and not by each of its cards.
		if len(c.placed[card.ULID]) == 0 && !c.needed[card.ULID] && drawn[card.ID] == 0 && !slices.Contains(watched, card.ID) && card.CreatedAt.Before(since) {
			found = append(found, finding(models.WidgetKind, card.ULID, card.Name, card.CreatedAt))
		}
	}

	asked, err := db.Table("query_runs").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("dataset_id").
		Where("created_at", ">=", since).WhereNotIn("source", alone).Distinct().Pluck[int64](ctx, "dataset_id")
	if err != nil {
		return nil, err
	}
	for i := range c.datasets {
		dataset := &c.datasets[i]
		if !feeds[dataset.ID] && !c.needed[dataset.ULID] && !slices.Contains(asked, dataset.ID) && dataset.CreatedAt.Before(since) {
			found = append(found, finding(models.DatasetKind, dataset.ULID, dataset.Name, dataset.CreatedAt))
		}
	}

	return found, nil
}

// Duplicated are the cards that ask and show the same, and the models that are equal. Their
// names do not count.
func (c *Content) Duplicated(ctx context.Context) []Finding {
	groups, order := map[string][]Finding{}, []string{}
	add := func(key any, one Finding) {
		written, err := json.Marshal(key, json.Deterministic(true))
		if err != nil {
			return
		}
		sum := sha256.Sum256(written)
		one.Group = hex.EncodeToString(sum[:8])
		if groups[one.Group] == nil {
			order = append(order, one.Group)
		}
		groups[one.Group] = append(groups[one.Group], one)
	}
	for i := range c.datasets {
		dataset := &c.datasets[i]
		add([]any{"dataset", dataset.DataSourceID, dataset.DefinitionHash}, finding(models.DatasetKind, dataset.ULID, dataset.Name, dataset.CreatedAt))
	}
	for i := range c.widgets {
		card := &c.widgets[i]
		var spec any
		if err := json.Unmarshal([]byte(card.Spec), &spec); err != nil {
			tenant.Unreadable(ctx, "widget", card.ID, err)

			continue
		}
		add([]any{"widget", card.Kind, card.DataSourceID, card.DatasetID, spec}, finding(models.WidgetKind, card.ULID, card.Name, card.CreatedAt))
	}
	found := []Finding{}
	for _, group := range order {
		if len(groups[group]) > 1 {
			found = append(found, groups[group]...)
		}
	}

	return found
}

// Why something is broken, beside the reasons of package moving.
const (
	NoModel       = "missing_model"
	NoCard        = "missing_card" // that it reads the answer of
	NoConnection  = "missing_connection"
	MissingFields = "missing_fields"
)

// Broken is what cannot work, from what is written: it asks nothing of the databases. What a
// connection has is what it had the last time that its tables were read.
func (c *Content) Broken(ctx context.Context) ([]Finding, error) {
	sources, err := tenant.Query[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	created := map[string]time.Time{}
	reads := map[int64]*moving.Reads{}
	for i := range sources {
		reads[sources[i].ID] = &moving.Reads{}
	}
	found := []Finding{}
	broken := func(kind models.Kind, ulid, name, reason string, missing []string) {
		one := finding(kind, ulid, name, created[ulid])
		one.Reason, one.Missing = reason, missing
		found = append(found, one)
	}
	names := map[int64]map[string]bool{} // of the fields, metrics and segments of each model
	for i := range c.datasets {
		dataset := &c.datasets[i]
		created[dataset.ULID] = dataset.CreatedAt
		if reads[dataset.DataSourceID] == nil {
			broken(models.DatasetKind, dataset.ULID, dataset.Name, NoConnection, nil)
			names[dataset.ID] = nil

			continue
		}
		reads[dataset.DataSourceID].Datasets = append(reads[dataset.DataSourceID].Datasets, *dataset)
		names[dataset.ID] = nil
		if m, err := semantic.Open(dataset); err == nil {
			known, definition := map[string]bool{}, m.Definition()
			for _, field := range definition.Fields {
				known[field.Name] = true
			}
			for _, metric := range definition.Metrics {
				known[metric.Name] = true
			}
			for _, segment := range definition.Segments {
				known[segment.Name] = true
			}
			names[dataset.ID] = known
		}
	}
	known := map[sqlgen.Source]map[string]bool{} // what the cards can read, and the names of the models
	for i := range c.datasets {
		known[sqlgen.Source{Model: c.datasets[i].ULID}] = names[c.datasets[i].ID]
	}
	for i := range c.widgets {
		known[sqlgen.Source{Widget: c.widgets[i].ULID}] = nil
	}
	for i := range c.widgets {
		card := &c.widgets[i]
		created[card.ULID] = card.CreatedAt
		if reads[card.DataSourceID] == nil {
			broken(models.WidgetKind, card.ULID, card.Name, NoConnection, nil)

			continue
		}
		if widget.Kind(card.Kind) == widget.SQL {
			reads[card.DataSourceID].Widgets = append(reads[card.DataSourceID].Widgets, *card)

			continue
		}
		spec, err := boards.Asked(card)
		if err != nil {
			broken(models.WidgetKind, card.ULID, card.Name, moving.Unreadable, nil)

			continue
		}
		if reason, missing := lacking(spec, known); reason != "" {
			broken(models.WidgetKind, card.ULID, card.Name, reason, missing)

			continue
		}
		reads[card.DataSourceID].Widgets = append(reads[card.DataSourceID].Widgets, *card)
		if card.DatasetID == nil {
			if !spec.AsksQuestion() {
				broken(models.WidgetKind, card.ULID, card.Name, NoModel, nil)
			}

			continue
		}
		has, exists := names[*card.DatasetID]
		if !exists {
			broken(models.WidgetKind, card.ULID, card.Name, NoModel, nil)

			continue
		}
		if has == nil {
			continue // its model is said to be broken
		}
		var missing []string
		for _, name := range slices.Concat(spec.Refs(), spec.Segments()) {
			if !has[name] && !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
		}
		if missing != nil {
			broken(models.WidgetKind, card.ULID, card.Name, MissingFields, missing)
		}
	}
	for i := range sources {
		schema, err := services.From(ctx).Databases.Known(ctx, &sources[i])
		if err != nil {
			return nil, err
		}
		if schema == nil {
			continue // nobody knows what it has now
		}
		problems, err := moving.Broken(ctx, &sources[i], schema.Schema, reads[sources[i].ID])
		if err != nil {
			return nil, err
		}
		for _, one := range problems {
			broken(one.Kind, one.ULID, one.Name, one.Reason, one.Missing)
		}
	}

	return found, nil
}

// lacking finds what a question reads by its id and is not there: a model, another card, or
// fields of the model.
func lacking(spec *widget.Spec, known map[sqlgen.Source]map[string]bool) (reason string, missing []string) {
	for _, source := range spec.Sources() {
		if source.Table != "" {
			continue // package moving looks at the tables
		}
		names, exists := known[source]
		switch {
		case !exists && source.Widget != "":
			return NoCard, nil
		case !exists:
			return NoModel, nil
		case names == nil:
			continue // a card, or a model that is said to be broken
		}
		for _, name := range spec.RefsTo(source) {
			if !names[name] && !slices.Contains(missing, name) {
				reason, missing = MissingFields, append(missing, name)
			}
		}
	}

	return reason, missing
}

// Counted says since when there is a count of what people look at, or nil when nothing is
// counted. Before it, nobody knows whether something was used.
func Counted(ctx context.Context) (*time.Time, error) {
	if !services.From(ctx).Settings.Usage.Enabled {
		return nil, nil
	}
	first, err := tenant.Query[models.UsageEvent](ctx).OrderBy("id").First(ctx)
	if db.IsNotFound(err) {
		return new(date.Now(ctx)), nil
	}

	return &first.OccurredAt, err
}
