// Package moving makes everything that reads one connection read another one, such as the copy of
// a database in a new server, and says before what would stop working.
package moving

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"

	"app/api"
	"app/audit"
	"app/boards"
	"app/engine/failure"
	"app/engine/lineage"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/transport"
	"app/engine/widget"
	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

// Why something would stop working.
const (
	MissingTables  = "missing_tables"
	MissingColumns = "missing_columns"
	OtherSQL       = "other_sql" // it is not written for the other database
	Unreadable     = "unreadable"
	// ShowsHidden is about a table: somebody hid it, or some of its columns, only here.
	ShowsHidden = "shows_hidden"
)

// TableKind is of a Problem that is about a table, which has no ULID.
const TableKind models.Kind = "table"

// Warnings, that are about the whole.
const (
	// OpensContent is for a connection that only some people see, and another that everybody does.
	OpensContent = "opens_content"
	// ClosesContent is the other way around.
	ClosesContent = "closes_content"
	// LeavesNames says that the names of tables and columns stay with the connection of before.
	LeavesNames = "leaves_names"
)

// Problem is a model or a card that would stop working, or a table that would show too much.
// Missing has no SQL, only names.
type Problem struct {
	Kind    models.Kind `json:"kind"`
	ULID    string      `json:"ulid"`
	Name    string      `json:"name"`
	Reason  string      `json:"reason"`
	Missing []string    `json:"missing"`
}

type Plan struct {
	Models     int       `json:"models"`
	Cards      int       `json:"cards"`
	Dashboards int       `json:"dashboards"` // published ones, that change for who reads them
	Problems   []Problem `json:"problems"`
	Warnings   []string  `json:"warnings"`
	Access     []Access  `json:"access"`
	// Review is another one when any of this is not the same.
	Review string `json:"review"`
}

type work struct {
	from, to *models.DataSource
	plan     *Plan
	datasets []models.Dataset
	widgets  []models.Widget
	boards   []models.Dashboard
	schema   *transport.Schema          // of to
	tables   map[string]map[string]bool // the columns of it, in lower case
	read     []tableName                // besides the ones of the models
}

// NewPlan reads the tables of the other connection, and changes nothing.
func NewPlan(ctx context.Context, from, to *models.DataSource) (*Plan, error) {
	schema, err := schemaOf(ctx, to)
	if err != nil {
		return nil, err
	}
	w, err := prepare(ctx, from, to, schema)
	if err != nil {
		return nil, err
	}

	return w.plan, nil
}

// schemaOf asks the database for its tables.
func schemaOf(ctx context.Context, source *models.DataSource) (*transport.Schema, error) {
	described, err := services.From(ctx).Databases.Schema(ctx, source, true)
	if err != nil {
		return nil, err
	}

	return described.Schema, nil
}

// Reads is what asks something of a connection.
type Reads struct {
	Datasets []models.Dataset
	Widgets  []models.Widget
}

// Broken are the ones of the models and cards that a connection with this schema cannot
// answer. What is in the trash does not count.
func Broken(ctx context.Context, source *models.DataSource, schema *transport.Schema, reads *Reads) ([]Problem, error) {
	w := &work{to: source, plan: &Plan{}, datasets: reads.Datasets, widgets: reads.Widgets, schema: schema, tables: columnsOf(schema)}
	err := w.look(ctx)

	return w.plan.Problems, err
}

// columnsOf has the columns of each table, in lower case.
func columnsOf(schema *transport.Schema) map[string]map[string]bool {
	tables := map[string]map[string]bool{}
	for _, table := range schema.Tables {
		columns := map[string]bool{}
		for _, column := range table.Columns {
			columns[strings.ToLower(column.Name)] = true
		}
		tables[strings.ToLower(table.Name)] = columns
	}

	return tables
}

func refuse(reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string]any{"reason": reason})
}

func prepare(ctx context.Context, from, to *models.DataSource, schema *transport.Schema) (*work, error) {
	if from.ID == to.ID {
		return nil, refuse("same_source", "It already reads from this connection.")
	}
	if to.CustomerID != nil && (from.CustomerID == nil || *from.CustomerID != *to.CustomerID) {
		// Whoever has a link to what is there would read the numbers of somebody else.
		return nil, refuse("other_customer", "The other connection is of another customer.")
	}
	if from.ByRole() || to.ByRole() {
		return nil, refuse("roles", "In one of the connections the database decides what each person reads, so nobody can tell here what would change.")
	}
	if from.RowSecurityEnabled && !to.RowSecurityEnabled {
		// Whoever only reads some rows of one would read every row of the other.
		return nil, refuse("unprotected", "The other connection has no rules about rows, and this one has. Protect it first.")
	}
	w := &work{from: from, to: to, plan: &Plan{Problems: []Problem{}, Warnings: []string{}, Access: []Access{}}, schema: schema, tables: columnsOf(schema)}
	var err error
	// What is in the trash moves too: it may come back.
	if w.datasets, err = tenant.WithTrash[models.Dataset](ctx).WhereEq("data_source_id", from.ID).OrderBy("id").LockForUpdate().Get(ctx); err != nil {
		return nil, err
	}
	if w.widgets, err = tenant.WithTrash[models.Widget](ctx).WhereEq("data_source_id", from.ID).OrderBy("id").LockForUpdate().Get(ctx); err != nil {
		return nil, err
	}
	published, err := tenant.WithTrash[models.Dashboard](ctx).WhereNotNull("published_version_id").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range published {
		if reads, err := boards.Uses(ctx, &published[i], from); err != nil {
			tenant.Unreadable(ctx, "dashboard", published[i].ID, err)
		} else if reads {
			w.boards = append(w.boards, published[i])
			w.plan.Dashboards++
		}
	}
	if err := errors.Join(w.look(ctx), w.compareCatalog(ctx), w.compareRules(ctx)); err != nil {
		return nil, err
	}

	switch {
	case from.Restricted && !to.Restricted:
		w.plan.Warnings = append(w.plan.Warnings, OpensContent)
	case !from.Restricted && to.Restricted:
		w.plan.Warnings = append(w.plan.Warnings, ClosesContent)
	}
	named, err := tenant.Query[models.TableMetadata](ctx).WhereEq("data_source_id", from.ID).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if named {
		w.plan.Warnings = append(w.plan.Warnings, LeavesNames)
	}
	reviewed, err := json.Marshal([]any{from.ID, to.ID, w.plan, ids(w.datasets, func(d *models.Dataset) int64 { return d.ID }), ids(w.widgets, func(d *models.Widget) int64 { return d.ID })})
	sum := sha256.Sum256(reviewed)
	w.plan.Review = hex.EncodeToString(sum[:])

	return w, err
}

func ids[M any](rows []M, id func(*M) int64) []int64 {
	found := make([]int64, len(rows))
	for i := range rows {
		found[i] = id(&rows[i])
	}

	return found
}

// look finds what the other database cannot answer. What is in the trash does not count.
func (w *work) look(ctx context.Context) error {
	definitions := map[int64]*models.Dataset{}
	for i := range w.datasets {
		dataset := &w.datasets[i]
		definitions[dataset.ID] = dataset
		if dataset.DeletedAt != nil {
			continue
		}
		w.plan.Models++
		m, err := semantic.Open(dataset)
		if err != nil {
			w.add(models.DatasetKind, dataset.ULID, dataset.Name, Unreadable, nil)

			continue
		}
		definition := m.Definition()
		if _, err := sqlgen.Accept(definition, w.to.Engine); err != nil {
			if err := w.refused(err, models.DatasetKind, dataset.ULID, dataset.Name); err != nil {
				return err
			}

			continue
		}
		w.compare(models.DatasetKind, dataset.ULID, dataset.Name, definition)
	}
	for i := range w.widgets {
		card := &w.widgets[i]
		if err := w.lookAtTables(ctx, card); err != nil {
			return err
		}
		if card.DeletedAt != nil {
			continue
		}
		w.plan.Cards++
		if widget.Kind(card.Kind) != widget.SQL {
			continue // the rest are names of its model, or of other cards
		}
		spec, err := ordered.Decode([]byte(card.Spec))
		if err != nil {
			w.add(models.WidgetKind, card.ULID, card.Name, Unreadable, nil)

			continue
		}
		parsed, err := widget.ParseFor(widget.SQL, spec, nil, w.to.Engine)
		if err != nil {
			if err := w.refused(err, models.WidgetKind, card.ULID, card.Name); err != nil {
				return err
			}

			continue
		}
		w.compareSQL(models.WidgetKind, card.ULID, card.Name, parsed.SQL)
	}

	return nil
}

// lookAtTables finds the tables that the question of a card reads by itself, without a model.
func (w *work) lookAtTables(ctx context.Context, card *models.Widget) error {
	spec, err := boards.Asked(card)
	if err != nil {
		if card.DeletedAt == nil && widget.Kind(card.Kind) != widget.SQL {
			w.add(models.WidgetKind, card.ULID, card.Name, Unreadable, nil)
		}

		return nil
	}
	var noTables, noColumns []string
	for _, source := range spec.Sources() {
		if source.Table == "" {
			continue
		}
		name := tableName{"", source.Table}
		if at := strings.LastIndex(source.Table, "."); at >= 0 {
			name = tableName{source.Table[:at], source.Table[at+1:]}
		}
		if !slices.Contains(w.read, name) {
			w.read = append(w.read, name)
		}
		if card.DeletedAt != nil {
			continue
		}
		dataset, _, err := boards.TableIn(ctx, w.schema, w.to, source.Table)
		if err != nil {
			return err
		}
		if dataset == nil {
			noTables = append(noTables, source.Table)

			continue
		}
		m, err := semantic.Open(dataset)
		if err != nil {
			return err
		}
		for _, field := range spec.RefsTo(source) {
			if m.Field(field) == nil && m.Metric(field) == nil {
				noColumns = append(noColumns, source.Table+"."+field)
			}
		}
	}
	if noTables != nil {
		w.add(models.WidgetKind, card.ULID, card.Name, MissingTables, noTables)
	} else if noColumns != nil {
		w.add(models.WidgetKind, card.ULID, card.Name, MissingColumns, noColumns)
	}

	return nil
}

func (w *work) refused(err error, kind models.Kind, ulid, name string) error {
	if _, ok := errors.AsType[*failure.Error](err); !ok {
		return err
	}
	w.add(kind, ulid, name, OtherSQL, nil)

	return nil
}

func (w *work) add(kind models.Kind, ulid, name, reason string, missing []string) {
	w.plan.Problems = append(w.plan.Problems, Problem{kind, ulid, name, reason, append([]string{}, missing...)})
}

func (w *work) compareSQL(kind models.Kind, ulid, name, sql string) {
	var missing []string
	for _, table := range lineage.Tables(sql, w.to.Engine) {
		if w.columns("", table) == nil && !slices.Contains(missing, table) {
			missing = append(missing, table)
		}
	}
	if missing != nil {
		w.add(kind, ulid, name, MissingTables, missing)
	}
}

func (w *work) compare(kind models.Kind, ulid, name string, d enginemodel.Definition) {
	if d.IsSQL() {
		w.compareSQL(kind, ulid, name, d.SQL)

		return
	}
	var noTables, noColumns []string
	tables := map[string]map[string]bool{}
	for _, table := range d.Tables {
		full := table.Name
		if table.Schema != "" {
			full = table.Schema + "." + table.Name
		}
		if tables[table.Alias] = w.columns(table.Schema, table.Name); tables[table.Alias] == nil {
			noTables = append(noTables, full)
		}
	}
	need := func(alias, column string) {
		known := tables[alias]
		full := alias + "." + column
		if column != "" && known != nil && !known[strings.ToLower(column)] && !slices.Contains(noColumns, full) {
			noColumns = append(noColumns, full)
		}
	}
	for _, table := range d.Tables {
		for _, column := range table.Key {
			need(table.Alias, column)
		}
	}
	for _, join := range d.Joins {
		for _, pair := range join.On {
			need(join.Left, pair.Left)
			need(join.Right, pair.Right)
		}
	}
	for _, field := range d.Fields {
		need(field.Table, field.Column)
	}
	if noTables != nil {
		w.add(kind, ulid, name, MissingTables, noTables)
	} else if noColumns != nil {
		w.add(kind, ulid, name, MissingColumns, noColumns)
	}
}

// columns finds a table as databases do, without its schema when it is the usual one.
func (w *work) columns(schema, name string) map[string]bool {
	name = strings.ToLower(name)
	if schema != "" {
		if found := w.tables[strings.ToLower(schema)+"."+name]; found != nil {
			return found
		}
	}
	if found := w.tables[name]; found != nil {
		return found
	}

	return w.tables[name[strings.LastIndex(name, ".")+1:]]
}

// Apply moves everything, or nothing. With problems, somebody has to say that they are known.
func Apply(ctx context.Context, from, to *models.DataSource, review string, broken bool) (*Plan, error) {
	// A slow database must not keep everybody else waiting for the lock.
	schema, err := schemaOf(ctx, to)
	if err != nil {
		return nil, err
	}
	stale := func() error {
		return api.Fail(http.StatusConflict, api.VersionConflict, "Something changed since the plan was made. Read it again.", map[string]string{"reason": "review_stale"})
	}
	var plan *Plan
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Everything is read again here, so that nothing that somebody saved in between is lost.
		both := []int64{min(from.ID, to.ID), max(from.ID, to.ID)}
		for _, id := range both {
			if err := tenant.Hold(ctx, "data_sources", id); db.IsNotFound(err) {
				return stale()
			} else if err != nil {
				return err
			}
		}
		now, err := tenant.Query[models.DataSource](ctx).WhereIn("id", both).Get(ctx)
		if err != nil {
			return err
		}
		if len(now) != 2 && from.ID != to.ID {
			return stale()
		}
		for i := range now {
			if now[i].ID == from.ID {
				from = &now[i]

				continue
			}
			was, err := rowaccess.Fingerprint(to)
			if err != nil {
				return err
			}
			if is, err := rowaccess.Fingerprint(&now[i]); err != nil || is != was {
				return cmp.Or(err, stale()) // the tables are the ones of another database
			}
			to = &now[i]
		}
		w, err := prepare(ctx, from, to, schema)
		if err != nil {
			return err
		}
		plan = w.plan
		switch {
		case plan.Review != review:
			return stale()
		case plan.opens():
			return refuse("unprotected", "Somebody would read more in the other connection. Change its rules first.")
		case len(plan.Problems) > 0 && !broken:
			return refuse("problems", "Something would stop working. Read the plan, and say that you know it.")
		}

		return w.move(ctx)
	})
	if err != nil {
		return nil, err
	}

	return plan, nil
}

func (w *work) move(ctx context.Context) error {
	for i := range w.datasets {
		if err := semantic.Move(ctx, &w.datasets[i], w.to.ID); err != nil {
			return err
		}
	}
	for i := range w.widgets {
		edited := w.widgets[i]
		edited.DataSourceID = w.to.ID
		if err := boards.SaveWidget(ctx, &w.widgets[i], &edited); err != nil {
			return err
		}
	}
	for i := range w.boards {
		if err := boards.Repoint(ctx, &w.boards[i], w.from, w.to); err != nil {
			return err
		}
	}

	return audit.Record(ctx, models.SourceReplaced, audit.OfDataSource(w.from), audit.Details{
		"to": w.to.Name, "models": w.plan.Models, "cards": w.plan.Cards, "published": w.plan.Dashboards,
	})
}
