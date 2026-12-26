package lakes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/engine/schedule"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/tenant"
)

// Offer is what can be copied of a table, and how it would be if nobody chose anything.
type Offer struct {
	Table   string        `json:"table"`
	Rows    *int64        `json:"rows"` // by estimate
	Columns []lake.Column `json:"columns"`
	// Left are the columns that are not copied: files, images and shapes.
	Left []string `json:"left"`
	// Key is empty for a table without one, which can only be copied whole.
	Key []string `json:"key"`
	// KeyChoices are for a database that enforces no key: Key is a guess, and somebody may make
	// another of these.
	KeyChoices []string `json:"keyChoices"`
	// Charge is for a database that charges for what it reads.
	Charge *Charge `json:"charge"`
	// Marks are the columns that can say what changed, the likely ones first.
	Marks []string `json:"marks"`
	// Notes are what to know about a column before choosing it.
	Notes map[string][]Note `json:"notes"`
}

// Charge is how many bytes a whole copy reads, and how many it may.
type Charge struct {
	Bytes int64 `json:"bytes"`
	Most  int64 `json:"most"`
}

type Note string

const (
	// FreeText is what people write, where anything personal may be and nothing finds it.
	FreeText Note = "free_text"
	Rounded  Note = "rounded" // some of its digits may be lost
)

const sampleRows = 200

// Look reads what a table has. The values that it looks at to find what is personal go nowhere.
func Look(ctx context.Context, source *models.DataSource, name string) (*Offer, error) {
	// Somebody who chooses ten tables reads how they are once.
	table, err := described(ctx, source, name, time.Minute)
	if err != nil {
		return nil, err
	}
	offer := &Offer{Table: name, Rows: table.RowCount, Columns: []lake.Column{}, Left: []string{}, Key: []string{}, KeyChoices: []string{}, Marks: []string{}, Notes: map[string][]Note{}}
	for _, field := range table.Columns {
		kind, ok := lake.TypeOf(source.Engine, field.Type)
		if !ok {
			offer.Left = append(offer.Left, field.Name)

			continue
		}
		offer.Columns = append(offer.Columns, lake.Column{Name: field.Name, Native: field.Type, Type: kind})
	}
	if len(offer.Columns) == 0 {
		return nil, refused("columns", "This table has no column that can be copied.")
	}
	offer.Key = keyOf(source.Engine, table, offer.Columns)
	if lake.KeyIsFree(source.Engine) {
		offer.Key = []string{}
		if table.Merges {
			offer.Key = append(offer.Key, readingOf(source.Engine, table).Order...)
		}
		for _, column := range offer.Columns {
			if lake.CanOrder(source.Engine, column) {
				offer.KeyChoices = append(offer.KeyChoices, column.Name)
			}
		}
	}
	if offer.Charge, err = chargeOf(ctx, source, name, offer.Columns); err != nil {
		return nil, err
	}

	sample, err := sampleOf(ctx, source, table, offer.Columns)
	if err != nil {
		return nil, err
	}
	for i := range offer.Columns {
		column := &offer.Columns[i]
		column.Personal = lake.Detect(column.Name, sample[i])
		column.Treatment = column.Personal.Suggested()
		if column.Personal == "" && column.Type == lake.Text && lake.IsProse(column.Name, sample[i]) {
			offer.Notes[column.Name] = append(offer.Notes[column.Name], FreeText)
		}
		if lake.Rounded(source.Engine, column.Native) {
			offer.Notes[column.Name] = append(offer.Notes[column.Name], Rounded)
		}
		if lake.CanMark(column.Type) && column.Personal == "" {
			offer.Marks = append(offer.Marks, column.Name)
		}
	}
	slices.SortStableFunc(offer.Marks, func(a, b string) int { return likely(a) - likely(b) })

	return offer, nil
}

// sampleOf are some values of each column.
func sampleOf(ctx context.Context, source *models.DataSource, table *transport.Table, columns []lake.Column) ([][]any, error) {
	sample := make([][]any, len(columns))
	add := func(row []any) error {
		for i := range sample {
			sample[i] = append(sample[i], row[i])
		}

		return nil
	}
	databases := services.From(ctx).Databases
	if source.Engine == transport.BigQuery && table.Type != "view" {
		names := make([]string, len(columns))
		for i, column := range columns {
			names[i] = column.Name
		}
		rows, err := databases.Peek(ctx, source, table.Name, names, sampleRows)
		for _, row := range rows {
			add(row)
		}

		return sample, err
	}
	reading := lake.Table{Engine: source.Engine, Name: table.Name, Columns: columns}
	query, args := reading.Page(lake.Range{}, nil, sampleRows)

	return sample, databases.Extract(ctx, source, query, args, add)
}

func chargeOf(ctx context.Context, source *models.DataSource, name string, columns []lake.Column) (*Charge, error) {
	query, args := (&lake.Table{Engine: source.Engine, Name: name, Columns: columns}).All(lake.Range{})
	bytes, most, err := services.From(ctx).Databases.Charge(ctx, source, query, args)
	if err != nil || most == 0 {
		return nil, err
	}
	limits, err := Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}

	return &Charge{Bytes: bytes, Most: cmp.Or(limits.MaxBytes, most)}, nil
}

// likely is lower for the names that usually say when a row changed.
func likely(name string) int {
	name = strings.ToLower(name)
	for i, word := range []string{"updat", "atualiz", "alter", "modif", "actualiz", "chang"} {
		if strings.Contains(name, word) {
			return i
		}
	}

	return 10
}

// described reads the tables of a source again when what is remembered is older than that.
func described(ctx context.Context, source *models.DataSource, name string, oldest time.Duration) (*transport.Table, error) {
	if !slices.Contains(lake.Engines, source.Engine) {
		return nil, refused("dataSourceUlid", "Tables of this kind of database cannot be copied yet.")
	}
	databases := services.From(ctx).Databases
	schema, err := databases.Schema(ctx, source, false)
	if err == nil && date.Now(ctx).Sub(schema.At) >= oldest {
		schema, err = databases.Schema(ctx, source, true)
	}
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(schema.Tables, func(table transport.Table) bool { return table.Name == name })
	if i < 0 {
		return nil, refused("sourceTable", "The data source has no table with this name.")
	}

	return &schema.Tables[i], nil
}

// keyOf are the columns that no two rows have the same values in: the primary key, or an index
// that is as good as one.
func keyOf(engine string, table *transport.Table, copied []lake.Column) []string {
	may := func(name string) bool {
		i := slices.IndexFunc(copied, func(column lake.Column) bool { return column.Name == name })

		return i >= 0 && lake.CanOrder(engine, copied[i])
	}
	key := []string{}
	for _, field := range table.Columns {
		if field.IsPrimary {
			key = append(key, field.Name)
		}
	}
	// The order of the index, or the database would sort the whole table for each page.
	for _, index := range table.Indexes {
		if index.Unique && len(index.Columns) == len(key) && !slices.ContainsFunc(index.Columns, func(name string) bool { return !slices.Contains(key, name) }) {
			key = index.Columns

			break
		}
	}
	if len(key) > 0 {
		if slices.ContainsFunc(key, func(name string) bool { return !may(name) }) {
			return []string{}
		}

		return key
	}
	for _, index := range table.Indexes {
		filled := func(name string) bool {
			return may(name) && slices.ContainsFunc(table.Columns, func(field transport.Field) bool { return field.Name == name && !field.AllowNull })
		}
		if index.Unique && len(index.Columns) > 0 && !slices.ContainsFunc(index.Columns, func(name string) bool { return !filled(name) }) {
			return index.Columns
		}
	}

	return []string{}
}

// Invalid tells what is wrong with a schedule or with some hours.
func Invalid(field string, err error) error {
	if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
		return refused(wrong.In(field), wrong.Message)
	}

	return err
}

func refused(field, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.LakeInvalid, message, map[string]string{"field": field})
}

// Wish is how somebody wants a table to be copied.
type Wish struct {
	Label string
	// Treatments are by column. The ones that are not here are not copied. Without any, everything
	// is, but what is personal.
	Treatments map[string]lake.Treatment
	// Personal is what the person says that a column is, when they know better.
	Personal      map[string]lake.Personal
	Mode          string
	ChangedColumn string
	// Key is what tells one row from another, where the database does not enforce it. Without one it
	// is the one that the table has, or a guess.
	Key    []string
	Checks []lake.Check
	// More are checks that go with the others, chosen or not.
	More   []lake.Check
	Rhythm *lake.Rhythm
}

const mostTables = 200 // of an organization

// Create begins to copy a table, and leaves its first run in the queue.
func Create(ctx context.Context, source *models.DataSource, name string, wish *Wish) (*models.LakeTable, error) {
	return create(ctx, source, name, wish, asWished)
}

// also is what has to be done, or not, together with a change to a table.
type also func(ctx context.Context, table *models.LakeTable) error

func asWished(context.Context, *models.LakeTable) error { return nil }

func create(ctx context.Context, source *models.DataSource, name string, wish *Wish, and also) (*models.LakeTable, error) {
	if _, err := Must(ctx); err != nil {
		return nil, err
	}
	table := &models.LakeTable{DataSourceID: source.ID, SourceTable: name, CreatedBy: tenant.Author(ctx)}
	if err := wish.on(ctx, source, table); err != nil {
		return nil, err
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		taken, err := tenant.Query[models.LakeTable](ctx).Pluck[string](ctx, "name")
		if err != nil {
			return err
		}
		if len(taken) >= mostTables {
			return refused("sourceTable", fmt.Sprintf("An organization can copy at most %d tables.", mostTables))
		}
		base := lake.TableName(name)
		table.Name = base
		for i := 2; slices.Contains(taken, table.Name); i++ {
			table.Name = fmt.Sprintf("%s_%d", base, i)
		}
		if err := open(ctx); err != nil {
			return err
		}
		if err := tenant.Create(ctx, table); err != nil {
			return err
		}
		if err := audit.Record(ctx, models.LakeAdded, audit.OfLakeTable(table), chosen(table)); err != nil {
			return err
		}
		if err := and(ctx, table); err != nil {
			return err
		}

		return add(ctx, table, table.CreatedBy, models.LakeWhole)
	})
	if err != nil {
		return nil, err
	}

	return table, StartWaiting(ctx)
}

// Edit changes how a table is copied. Whatever changes the rows asks for all of them again.
func Edit(ctx context.Context, source *models.DataSource, table *models.LakeTable, wish *Wish) error {
	return edit(ctx, source, table, wish, asWished)
}

func edit(ctx context.Context, source *models.DataSource, table *models.LakeTable, wish *Wish, and also) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	edited := *table
	if err := wish.on(ctx, source, &edited); err != nil {
		return err
	}
	same := table.Mode == edited.Mode && equal(table.ChangedColumn, edited.ChangedColumn) &&
		slices.Equal(table.Key.V, edited.Key.V) && slices.Equal(copied(table), copied(&edited))
	values := db.Values{
		"label": edited.Label, "columns": edited.Columns, "changes": edited.Changes, "checks": edited.Checks, "rhythm": edited.Rhythm, "next_at": edited.NextAt,
	}
	if !same {
		values["key"], values["mode"], values["changed_column"], values["mark"] = edited.Key, edited.Mode, edited.ChangedColumn, nil
		values["forget_past"] = table.ForgetPast || stricter(table.Columns.V, edited.Columns.V)
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := and(ctx, &edited); err != nil {
			return err
		}
		if !same {
			// It would publish the columns of before.
			open, err := tenant.Query[models.LakeRun](ctx).WhereEq("open_table_id", table.ID).Exists(ctx)
			if err != nil {
				return err
			}
			if open {
				return api.Fail(http.StatusConflict, api.LakeRunning, "This table is being copied. Wait for it to end, or cancel it.")
			}
		}
		if err := model.Update(ctx, table, values); err != nil {
			return err
		}
		if err := audit.Record(ctx, models.LakeEdited, audit.OfLakeTable(table), chosen(table)); err != nil || same {
			return err
		}

		return add(ctx, table, tenant.Author(ctx), models.LakeWhole)
	})
	if err != nil || same {
		return err
	}

	return StartWaiting(ctx)
}

// chosen is what the trail says of a table: how many columns are copied, and how many of them
// say something about a person and go as they are.
func chosen(table *models.LakeTable) audit.Details {
	columns, personal := 0, 0
	for _, column := range table.Columns.V {
		if column.Treatment != lake.LeaveOut {
			columns++
		}
		if column.Treatment == lake.Keep && column.Personal != "" {
			personal++
		}
	}

	return audit.Details{"columns": columns, "personal": personal}
}

func copied(table *models.LakeTable) []lake.Column {
	return (&lake.Table{Columns: table.Columns.V}).Copied(lake.Range{})
}

func equal(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// stricter tells whether something that is in the lake must not be there any more.
func stricter(before, after []lake.Column) bool {
	return slices.ContainsFunc(before, func(old lake.Column) bool {
		if old.Treatment == lake.LeaveOut {
			return false
		}
		i := slices.IndexFunc(after, func(column lake.Column) bool { return column.Name == old.Name })

		return i < 0 || after[i].Treatment != old.Treatment && after[i].Treatment != lake.Keep
	})
}

// Delete stops copying a table and takes it out of the lake.
func Delete(ctx context.Context, table *models.LakeTable) error {
	engine, err := Must(ctx)
	if err != nil {
		return err
	}
	home := tenant.Organization(ctx).ULID
	runs, err := tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereIn("status", withFiles).Pluck[string](ctx, "ulid")
	if err != nil {
		return err
	}
	// The row first: without it nothing asks for the table again, and the next tidying would
	// delete what this does not.
	err = audit.Change(ctx, models.LakeRemoved, audit.OfLakeTable(table), nil, func(ctx context.Context) error {
		_, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", table.ID).Delete(ctx)

		return err
	})
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := discardFiles(engine, home, run); err != nil {
			return err
		}
	}
	if table.PublishedAt == nil {
		return nil
	}
	tell(ctx)
	if err := engine.Drop(ctx, home, table.Name); err != nil {
		slog.WarnContext(ctx, "A table was not taken out of the lake. The next tidying does it.", "table", table.ULID, "error", err)
	}

	return nil
}

// on writes the wish in a table, with what the database says that it has now.
func (w *Wish) on(ctx context.Context, source *models.DataSource, table *models.LakeTable) error {
	offer, err := Look(ctx, source, table.SourceTable)
	if err != nil {
		return err
	}
	offer.as(table.Columns.V)
	var columns []lake.Column
	kept := 0
	for _, column := range offer.Columns {
		found := column.Personal
		if said, ok := w.Personal[column.Name]; ok {
			column.Personal = said
		}
		treatment, wanted := w.Treatments[column.Name]
		if !wanted {
			treatment = lake.LeaveOut
			if w.Treatments == nil {
				treatment = found.Suggested()
			}
		}
		if column.Treatment = treatment; treatment != lake.LeaveOut {
			kept++
		}
		// What was found counts too, or whoever may not would only have to call it something else.
		for _, personal := range []lake.Personal{found, column.Personal} {
			if !personal.Allows(treatment, true) {
				return refused("columns", fmt.Sprintf("Even a part of the column %q would tell what it is. Leave it out.", column.Name))
			}
			if !personal.Allows(treatment, tenant.Role(ctx).Includes(models.Admin)) {
				return api.Fail(http.StatusForbidden, api.AuthForbidden, fmt.Sprintf("The column %q has personal data. Only an administrator can copy it like this.", column.Name),
					map[string]string{"reason": "lake_personal_data", "field": column.Name})
			}
		}
		columns = append(columns, column)
	}
	// The ones that are not in the source any more stay, unless somebody takes them out.
	for _, column := range table.Columns.V {
		if there := func(one lake.Column) bool { return one.Name == column.Name }; column.Treatment == lake.LeaveOut || slices.ContainsFunc(columns, there) {
			continue
		}
		if treatment, said := w.Treatments[column.Name]; !said || treatment != lake.LeaveOut {
			columns = append(columns, column)
		} else {
			delete(w.Treatments, column.Name)
		}
	}
	for name := range w.Treatments {
		if !slices.ContainsFunc(columns, func(column lake.Column) bool { return column.Name == name }) {
			return refused("columns", fmt.Sprintf("The table has no column %q that can be copied.", name))
		}
	}
	if kept == 0 {
		return refused("columns", "Choose at least one column.")
	}
	treatment := func(name string) lake.Treatment {
		return columns[slices.IndexFunc(columns, func(column lake.Column) bool { return column.Name == name })].Treatment
	}
	// A mask is the same for many rows, and nothing can be told apart by it.
	key, err := w.key(source.Engine, offer, table)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(key, func(name string) bool { return treatment(name) == lake.LeaveOut || treatment(name) == lake.Mask }) {
		key = []string{}
	}
	table.ChangedColumn = nil
	if w.Mode == models.LakeChanged {
		if len(key) == 0 {
			return refused("mode", "Without the key of the table there is no telling which rows changed. Copy it whole, or keep the columns of its key.")
		}
		if !slices.Contains(offer.Marks, w.ChangedColumn) || treatment(w.ChangedColumn) != lake.Keep {
			return refused("changedColumn", "Choose a date or a number that grows, and that is copied as it is.")
		}
		table.ChangedColumn = &w.ChangedColumn
	}
	checks, err := w.checks(columns, key)
	if err != nil {
		return err
	}
	table.Label, table.Mode = w.Label, w.Mode
	table.Columns, table.Key, table.Checks = db.NewJSON(columns), db.NewJSON(key), db.NewJSON(checks)
	fields := map[string]*transport.Field{}
	for _, column := range offer.Columns {
		fields[column.Source()] = &transport.Field{Name: column.Source(), Type: column.Native}
	}
	table.Changes = noted(differences(source.Engine, table, fields))
	table.Rhythm, table.NextAt = nil, nil
	if w.Rhythm != nil {
		next, err := w.Rhythm.Next(date.Now(ctx))
		if err != nil {
			return Invalid("schedule", err)
		}
		table.Rhythm, table.NextAt = new(db.NewJSON(*w.Rhythm)), &next
	}

	return nil
}

func (w *Wish) key(engine string, offer *Offer, table *models.LakeTable) ([]string, error) {
	switch {
	case !lake.KeyIsFree(engine):
		return offer.Key, nil
	case w.Key == nil && table.ID == 0:
		return offer.Key, nil
	case w.Key == nil:
		return table.Key.V, nil
	}
	for i, name := range w.Key {
		if !slices.Contains(offer.KeyChoices, name) || slices.Contains(w.Key[:i], name) {
			return nil, refused("key", fmt.Sprintf("The column %q cannot be a part of the key.", name))
		}
	}

	return w.Key, nil
}

// checks are the ones that somebody chose, or the ones that catch the worst.
func (w *Wish) checks(columns []lake.Column, key []string) ([]lake.Check, error) {
	if w.Checks == nil {
		checks := []lake.Check{{ID: "drop", Kind: "drop", Columns: []string{}, Limit: 50, Holds: true}}
		if len(key) > 0 {
			checks = append(checks, lake.Check{ID: "key", Kind: "unique", Columns: key, Holds: true})
		}
		if len(w.More) == 0 {
			return checks, nil
		}
		w.Checks = checks
	}
	w.Checks, w.More = slices.Concat(w.Checks, w.More), nil
	for i := range w.Checks {
		check := &w.Checks[i]
		for next := i + 1; check.ID == ""; next++ {
			if id := fmt.Sprint(next); !slices.ContainsFunc(w.Checks, func(other lake.Check) bool { return other.ID == id }) {
				check.ID = id
			}
		}
		if check.Columns == nil {
			check.Columns = []string{}
		}
		for _, name := range check.Columns {
			if !slices.ContainsFunc(columns, func(column lake.Column) bool { return column.Name == name && column.Treatment != lake.LeaveOut }) {
				return nil, refused("checks", fmt.Sprintf("The column %q of a check is not copied.", name))
			}
		}
		if needs := check.Kind == "unique" || check.Kind == "filled"; needs == (len(check.Columns) == 0) {
			return nil, refused("checks", "A check of unique or filled values needs columns, and the others have none.")
		}
		if check.Limit < 0 || check.Kind == "drop" && check.Limit > 100 {
			return nil, refused("checks", "The limit of a check is out of range.")
		}
	}

	return w.Checks, nil
}
