package lineage

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/content"
	"app/doors"
	"app/engine/expr"
	"app/engine/lineage"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/lakes"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

// build reads the content that the member may know of, and nothing else: what is hidden
// from them is not left out of the graph later, it never gets there. The number of queries
// is always the same. What cannot be read makes the graph incomplete, and it says so: it
// must not tell that nothing depends on something.
func build(ctx context.Context) (*lineage.Graph, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	b := newBuilder(ctx)
	sources, err := first(b, content.Query[models.DataSource](ctx, may))
	if err != nil {
		return nil, err
	}
	datasets, err := first(b, content.Query[models.Dataset](ctx, may))
	if err != nil {
		return nil, err
	}
	widgets, err := first(b, content.Query[models.Widget](ctx, may))
	if err != nil {
		return nil, err
	}
	dashboards, err := first(b, content.Query[models.Dashboard](ctx, may))
	if err != nil {
		return nil, err
	}

	for i := range sources {
		b.addSource(&sources[i])
	}
	if b.copies, err = copies(ctx, may); err != nil {
		return nil, err
	}
	if b.made, err = made(ctx); err != nil {
		return nil, err
	}
	// A model may be seen by who may not know of its data source.
	if b.scopes, err = semantic.Scopes(ctx, datasets...); err != nil {
		return nil, err
	}
	known, err := rowaccess.Known(ctx, sources...)
	if err != nil {
		return nil, err
	}
	maps.Copy(b.scopes, known)
	for i := range datasets {
		b.addDataset(&datasets[i])
	}
	for i := range widgets {
		b.addWidget(&widgets[i])
	}
	b.addAnswers(widgets)
	if err := b.addDashboards(dashboards); err != nil {
		return nil, err
	}

	return b.graph, b.addReaders()
}

type builder struct {
	ctx   context.Context
	graph *lineage.Graph
	most  int // of each kind

	copies     map[string]*models.LakeTable // by their name in the lake
	made       map[generated][]string       // what each generated table is made of
	sources    map[int64]*models.DataSource
	scopes     map[int64]*sqlgen.RowScope // what the member may know of each source
	datasets   map[int64]*knownModel
	widgets    map[int64]*models.Widget
	dashboards map[int64]*models.Dashboard
}

func newBuilder(ctx context.Context) *builder {
	return &builder{
		ctx: ctx, graph: &lineage.Graph{}, most: services.From(ctx).Settings.Lineage.Objects,
		sources: map[int64]*models.DataSource{}, datasets: map[int64]*knownModel{},
		widgets: map[int64]*models.Widget{}, dashboards: map[int64]*models.Dashboard{},
	}
}

type knownModel struct {
	ulid            string
	fields, metrics map[string]bool
}

func first[M any](b *builder, query *model.Builder[M]) ([]M, error) {
	rows, err := query.OrderBy("id").Limit(b.most + 1).Get(b.ctx)

	return cut(b, rows), err
}

func cut[T any](b *builder, rows []T) []T {
	if len(rows) > b.most {
		b.graph.Incomplete = true

		return rows[:b.most]
	}

	return rows
}

func (b *builder) unreadable(what string, id int64, err error) {
	b.graph.Incomplete = true
	slog.WarnContext(b.ctx, "Part of the lineage cannot be read.", "of", what, "id", id, "error", err)
}

func (b *builder) add(kind lineage.Type, key string, ulid *string, name, href string, meta map[string]any) string {
	id := lineage.ID(kind, key)
	b.graph.Add(lineage.Ref{ID: id, Type: kind, ULID: ulid, Name: name, Href: href, Meta: meta})

	return id
}

func (b *builder) addSource(source *models.DataSource) {
	b.sources[source.ID] = source
	b.add(lineage.Source, source.ULID, &source.ULID, source.Name, "/connections/"+source.ULID,
		map[string]any{"engine": source.Engine, "restricted": source.Restricted})
}

func (b *builder) addTables(source *models.DataSource, reader string, confidence lineage.Confidence, names ...string) {
	for _, name := range names {
		if !b.scopes[source.ID].Shows(name) {
			continue
		}
		table := b.add(lineage.Table, source.ULID+":"+name, nil, name, "/connections/"+source.ULID, map[string]any{"dataSource": source.Name})
		b.graph.Link(lineage.ID(lineage.Source, source.ULID), table, lineage.Defines, lineage.Certain)
		b.graph.Link(table, reader, lineage.Reads, confidence)
		b.addTables(source, table, lineage.Inferred, b.made[generated{source.ID, name}]...)
		if copied := b.copies[name]; copied != nil && source.Engine == models.LakeEngine {
			if from := b.sources[copied.DataSourceID]; from != nil {
				b.addTables(from, table, lineage.Certain, copied.SourceTable)
			}
		}
	}
}

// copies are the tables of the lake that the member may know of.
func copies(ctx context.Context, may *permissions.Permissions) (map[string]*models.LakeTable, error) {
	query, err := lakes.Tables(ctx, may)
	if err != nil {
		return nil, err
	}
	tables, err := query.Get(ctx)
	byName := map[string]*models.LakeTable{}
	for i := range tables {
		byName[tables[i].Name] = &tables[i]
	}

	return byName, err
}

type generated struct {
	source int64
	table  string
}

// made has the tables of the transforms. Whoever may not see one, or what it reads, does not get it
// from addTables.
func made(ctx context.Context) (map[generated][]string, error) {
	all, err := tenant.Query[models.Transform](ctx).Get(ctx)
	reads := map[generated][]string{}
	for i := range all {
		reads[generated{all[i].DataSourceID, all[i].Name}] = all[i].Reads.V
	}

	return reads, err
}

func (b *builder) addDataset(dataset *models.Dataset) {
	var definition enginemodel.Definition
	stored, err := ordered.Decode([]byte(dataset.Definition))
	if err == nil {
		definition, err = enginemodel.Parse(stored)
	}
	if err != nil {
		b.unreadable("dataset", dataset.ID, err)
	}

	mode, href := "tables", "/models/"+dataset.ULID
	isSQL := definition.IsSQL()
	if rows := b.scopes[dataset.DataSourceID]; err == nil && rows != sqlgen.EveryRow {
		m, err := sqlgen.Prepare(definition)
		if err != nil {
			b.unreadable("dataset", dataset.ID, err)
		} else {
			definition, _ = semantic.Known(m, rows)
		}
	}
	if isSQL {
		mode = "sql"
	}
	id := b.add(lineage.Dataset, dataset.ULID, &dataset.ULID, dataset.Name, href, map[string]any{"mode": mode})
	if source := b.sources[dataset.DataSourceID]; source != nil {
		b.graph.Link(lineage.ID(lineage.Source, source.ULID), id, lineage.Reads, lineage.Certain)
		if definition.IsSQL() {
			b.addTables(source, id, lineage.Inferred, lineage.Tables(definition.SQL, source.Engine)...)
		}
		for _, table := range definition.Tables {
			b.addTables(source, id, lineage.Certain, strings.ToLower(strings.TrimPrefix(table.Schema+"."+table.Name, ".")))
		}
	}

	known := &knownModel{ulid: dataset.ULID, fields: map[string]bool{}, metrics: map[string]bool{}}
	b.datasets[dataset.ID] = known
	for _, field := range definition.Fields {
		known.fields[field.Name] = true
		part := b.add(lineage.Field, dataset.ULID+":"+field.Name, nil, cmp.Or(field.Label, field.Name), href,
			map[string]any{"ref": field.Name, "dataset": dataset.Name, "type": field.Type})
		b.graph.Link(id, part, lineage.Defines, lineage.Certain)
	}
	for _, field := range definition.Fields {
		if field.Expression == "" {
			continue
		}
		expression, err := expr.Parse(field.Expression)
		if err != nil {
			b.unreadable("dataset", dataset.ID, err)

			continue
		}
		for _, name := range expr.Fields(expression) {
			b.graph.Link(lineage.ID(lineage.Field, dataset.ULID+":"+name), lineage.ID(lineage.Field, dataset.ULID+":"+field.Name),
				lineage.UsesField, lineage.Certain)
		}
	}
	for _, segment := range definition.Segments {
		part := b.add(lineage.Segment, dataset.ULID+":"+segment.Name, nil, cmp.Or(segment.Label, segment.Name), href,
			map[string]any{"ref": segment.Name, "dataset": dataset.Name})
		b.graph.Link(id, part, lineage.Defines, lineage.Certain)
		for _, filter := range segment.Filter {
			b.graph.Link(lineage.ID(lineage.Field, dataset.ULID+":"+filter.Field), part, lineage.UsesField, lineage.Certain)
		}
	}
	for _, metric := range definition.Metrics {
		known.metrics[metric.Name] = true
		part := b.add(lineage.Metric, dataset.ULID+":"+metric.Name, nil, cmp.Or(metric.Label, metric.Name), href,
			map[string]any{"ref": metric.Name, "dataset": dataset.Name, "agg": metric.Agg})
		b.graph.Link(id, part, lineage.Defines, lineage.Certain)
		if metric.Expression == "" {
			b.graph.Link(lineage.ID(lineage.Field, dataset.ULID+":"+metric.Field), part, lineage.UsesField, lineage.Certain)
		}
		for _, filter := range metric.Filter {
			if filter.Segment != "" {
				b.graph.Link(lineage.ID(lineage.Segment, dataset.ULID+":"+filter.Segment), part, lineage.UsesSegment, lineage.Certain)

				continue
			}
			b.graph.Link(lineage.ID(lineage.Field, dataset.ULID+":"+filter.Field), part, lineage.UsesField, lineage.Certain)
		}
	}
	for _, metric := range definition.Metrics {
		if metric.Expression == "" {
			continue
		}
		expression, err := expr.ParseMetric(metric.Expression)
		if err != nil {
			b.unreadable("dataset", dataset.ID, err)

			continue
		}
		groups, totals := expr.Metrics(expression)
		for _, name := range slices.Concat(groups, totals) {
			b.graph.Link(lineage.ID(lineage.Metric, dataset.ULID+":"+name), lineage.ID(lineage.Metric, dataset.ULID+":"+metric.Name),
				lineage.UsesMetric, lineage.Certain)
		}
	}
}

func (b *builder) addWidget(w *models.Widget) {
	b.widgets[w.ID] = w
	id := b.add(lineage.Widget, w.ULID, &w.ULID, w.Name, "/widgets/"+w.ULID+"/edit", map[string]any{"kind": w.Kind})
	spec, err := specOf(w)
	if err != nil {
		b.unreadable("widget", w.ID, err)
		spec = &widget.Spec{}
	}

	var dataset *knownModel
	if w.DatasetID != nil {
		dataset = b.datasets[*w.DatasetID]
	}
	if dataset == nil {
		// Its model may be hidden or in the trash. The data source feeds it all the same.
		if source := b.sources[w.DataSourceID]; source != nil {
			b.graph.Link(lineage.ID(lineage.Source, source.ULID), id, lineage.Reads, lineage.Certain)
			b.addTables(source, id, lineage.Inferred, lineage.Tables(spec.SQL, source.Engine)...)
			for _, param := range spec.Params {
				if param.Type == widget.ByTable {
					for _, option := range param.Options {
						b.addTables(source, id, lineage.Inferred, strings.ToLower(fmt.Sprint(option)))
					}
				}
			}
		}

		return
	}
	b.graph.Link(lineage.ID(lineage.Dataset, dataset.ulid), id, lineage.Reads, lineage.Certain)
	for _, name := range spec.Refs() {
		if dataset.fields[name] {
			b.graph.Link(lineage.ID(lineage.Field, dataset.ulid+":"+name), id, lineage.UsesField, lineage.Certain)
		} else if dataset.metrics[name] {
			b.graph.Link(lineage.ID(lineage.Metric, dataset.ulid+":"+name), id, lineage.UsesMetric, lineage.Certain)
		}
	}
	for _, name := range spec.Segments() {
		b.graph.Link(lineage.ID(lineage.Segment, dataset.ulid+":"+name), id, lineage.UsesSegment, lineage.Certain)
	}
}

func specOf(w *models.Widget) (*widget.Spec, error) {
	stored, err := ordered.Decode([]byte(w.Spec))
	if err != nil {
		return nil, err
	}

	return widget.Parse(widget.Kind(w.Kind), stored)
}

// addAnswers links the widgets to what else their questions read. One that reads the answer of
// another comes after both are in the graph.
func (b *builder) addAnswers(widgets []models.Widget) {
	for i := range widgets {
		w := &widgets[i]
		spec, err := specOf(w)
		if err != nil {
			continue // addWidget told it
		}
		id := lineage.ID(lineage.Widget, w.ULID)
		for _, card := range spec.Display.Style.Borrowed() {
			b.graph.Link(lineage.ID(lineage.Widget, card), id, lineage.Reads, lineage.Certain)
		}
		for _, source := range spec.Sources() {
			switch {
			case source.Widget != "":
				b.graph.Link(lineage.ID(lineage.Widget, source.Widget), id, lineage.Reads, lineage.Certain)
			case source.Model != "":
				b.graph.Link(lineage.ID(lineage.Dataset, source.Model), id, lineage.Reads, lineage.Certain)
				for _, name := range spec.RefsTo(source) {
					if field := lineage.ID(lineage.Field, source.Model+":"+name); b.graph.Has(field) {
						b.graph.Link(field, id, lineage.UsesField, lineage.Certain)
					}
				}
			case b.sources[w.DataSourceID] != nil:
				b.addTables(b.sources[w.DataSourceID], id, lineage.Certain, strings.ToLower(source.Table))
			}
		}
	}
}

// addDashboards places the widgets of the draft and of what is published: until it is
// published again, people still see a widget that left the draft. What is in a draft is
// only for editors.
func (b *builder) addDashboards(dashboards []models.Dashboard) error {
	var published []int64
	for i := range dashboards {
		if id := dashboards[i].PublishedVersionID; id != nil {
			published = append(published, *id)
		}
	}
	versions := map[int64]*models.DashboardVersion{}
	if published != nil {
		found, err := model.Query[models.DashboardVersion]().WhereIn("id", published).Get(b.ctx)
		if err != nil {
			return err
		}
		for i := range found {
			versions[found[i].DashboardID] = &found[i]
		}
	}

	editor := tenant.Role(b.ctx).Includes(models.Editor)
	for i := range dashboards {
		board := &dashboards[i]
		b.dashboards[board.ID] = board
		version := versions[board.ID]
		id := b.add(lineage.Dashboard, board.ULID, &board.ULID, board.Name, "/dashboards/"+board.ULID, map[string]any{"published": version != nil})
		place := func(document *boards.Document, err error, origin lineage.Origin) {
			if err != nil {
				b.unreadable("dashboard", board.ID, err)

				return
			}
			for _, ulid := range document.Layout.Widgets() {
				b.graph.Place(lineage.ID(lineage.Widget, ulid), id, origin)
			}
		}
		if editor {
			document, err := boards.Draft(board)
			place(document, err, lineage.Draft)
		}
		if version != nil {
			document, err := boards.At(board, version)
			place(document, err, lineage.Published)
		}
	}

	return nil
}

// addReaders adds who receives the dashboards and the widgets.
func (b *builder) addReaders() error {
	for _, add := range []func() error{b.addSubscriptions, b.addAlerts, b.addOutlets, b.addPublicLinks, b.addEmbedTokens, b.addShares} {
		if err := add(); err != nil {
			return err
		}
	}

	return nil
}

// rows narrows the query to the content in the graph.
func rows[T, M any](b *builder, query *db.Query, column string, of map[int64]M) ([]T, error) {
	if len(of) == 0 {
		return nil, nil
	}
	found, err := query.WhereIn(column, slices.Collect(maps.Keys(of))).OrderBy("id").Limit(b.most + 1).Get[T](b.ctx)

	return cut(b, found), err
}

func (b *builder) addSubscriptions() error {
	found, err := rows[struct {
		ID           int64
		ULID         string `db:"ulid"`
		DashboardID  int64
		ScheduleKind string
		Enabled      bool
		Recipients   string
	}](b, db.Table("dashboard_subscriptions").WhereEq("organization_id", tenant.Organization(b.ctx).ID).WhereEq("personal", false).WhereNull("deleted_at").
		Select("id", "ulid", "dashboard_id", "schedule_kind", "enabled", "recipients"), "dashboard_id", b.dashboards)
	for _, one := range found {
		var recipients []jsontext.Value
		if err := json.Unmarshal([]byte(one.Recipients), &recipients); err != nil {
			b.unreadable("subscription", one.ID, err)
		}
		b.reaches(b.dashboards[one.DashboardID], lineage.Subscription, one.ULID, &one.ULID, one.ScheduleKind,
			map[string]any{"scheduleKind": one.ScheduleKind, "enabled": one.Enabled, "recipients": len(recipients)})
	}

	return err
}

func (b *builder) addAlerts() error {
	found, err := rows[struct {
		ULID       string `db:"ulid"`
		WidgetID   int64
		MetricPath string
		Enabled    bool
	}](b, db.Table("widget_alerts").WhereEq("organization_id", tenant.Organization(b.ctx).ID).WhereEq("personal", false).WhereNull("deleted_at").
		Select("ulid", "widget_id", "metric_path", "enabled"), "widget_id", b.widgets)
	for _, one := range found {
		w := b.widgets[one.WidgetID]
		alert := b.add(lineage.Alert, one.ULID, &one.ULID, one.MetricPath, "/widgets/"+w.ULID+"/edit",
			map[string]any{"enabled": one.Enabled, "metricPath": one.MetricPath})
		b.graph.Link(lineage.ID(lineage.Widget, w.ULID), alert, lineage.Distributes, lineage.Certain)
	}

	return err
}

func (b *builder) addOutlets() error {
	found, err := rows[struct {
		ULID     string `db:"ulid"`
		WidgetID int64
		Name     string
		Enabled  bool
	}](b, db.Table("widget_outlets").WhereEq("organization_id", tenant.Organization(b.ctx).ID).
		Select("ulid", "widget_id", "name", "enabled"), "widget_id", b.widgets)
	for _, one := range found {
		w := b.widgets[one.WidgetID]
		outlet := b.add(lineage.Outlet, one.ULID, &one.ULID, one.Name, "/widgets/"+w.ULID+"/edit", map[string]any{"enabled": one.Enabled})
		b.graph.Link(lineage.ID(lineage.Widget, w.ULID), outlet, lineage.Distributes, lineage.Certain)
	}

	return err
}

// addPublicLinks leaves out the ones that open nothing any more. A link is named by its
// dashboard: its token lets anybody in.
func (b *builder) addPublicLinks() error {
	today, err := doors.Day(b.ctx)
	if err != nil {
		return err
	}
	found, err := rows[struct{ DashboardID int64 }](b, db.Table("public_links").WhereEq("organization_id", tenant.Organization(b.ctx).ID).
		WhereNotNull("dashboard_id").WhereEq("enabled", true).WhereNull("revoked_at").WhereRaw(outside.Lasting, today).Select("dashboard_id"), "dashboard_id", b.dashboards)
	links := map[int64]int{}
	for _, one := range found {
		board := b.dashboards[one.DashboardID]
		b.reaches(board, lineage.PublicLink, fmt.Sprintf("%s:%d", board.ULID, links[board.ID]), nil, board.Name, map[string]any{"active": true})
		links[board.ID]++
	}

	return err
}

// addEmbedTokens is only for editors, as the list of the tokens is: a subject is a person
// at a customer.
func (b *builder) addEmbedTokens() error {
	if !tenant.Role(b.ctx).Includes(models.Editor) {
		return nil
	}
	found, err := rows[struct {
		JTI         string `db:"jti"`
		DashboardID int64
		Subject     *string
		ExpiresAt   time.Time
	}](b, db.Table("embed_tokens").WhereEq("organization_id", tenant.Organization(b.ctx).ID).
		WhereNotNull("dashboard_id").WhereNull("revoked_at").WhereGt("expires_at", date.Now(b.ctx)).
		Select("jti", "dashboard_id", "subject", "expires_at"), "dashboard_id", b.dashboards)
	for _, one := range found {
		name := one.JTI
		if one.Subject != nil {
			name = *one.Subject
		}
		b.reaches(b.dashboards[one.DashboardID], lineage.EmbedToken, one.JTI, &one.JTI, name,
			map[string]any{"subject": one.Subject, "expiresAt": api.Time(&one.ExpiresAt)})
	}

	return err
}

func (b *builder) addShares() error {
	found, err := rows[struct {
		ULID        string `db:"ulid"`
		DashboardID int64
		Mode        string
	}](b, db.Table("dashboard_shares").Select("ulid", "dashboard_id", "mode"), "dashboard_id", b.dashboards)
	for _, one := range found {
		b.reaches(b.dashboards[one.DashboardID], lineage.Share, one.ULID, &one.ULID, one.Mode, map[string]any{"mode": one.Mode})
	}

	return err
}

func (b *builder) reaches(board *models.Dashboard, kind lineage.Type, key string, ulid *string, name string, meta map[string]any) {
	reader := b.add(kind, key, ulid, name, "/dashboards/"+board.ULID, meta)
	b.graph.Link(lineage.ID(lineage.Dashboard, board.ULID), reader, lineage.Distributes, lineage.Certain)
}
