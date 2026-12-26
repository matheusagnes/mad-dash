package uploads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"os"
	"regexp"
	"slices"
	"strings"

	"app/models"
	"app/rowaccess"
)

// What a delivery does with the rows that the table had. They mean the same as in the engine
// of the lake.
const (
	ReplaceRows = "replace" // these in the place of the ones that there were
	UpdateRows  = "update"  // the ones with the same key change, and the others are added
	WindowRows  = "window"  // these in the place of the ones of a period
)

// Delivery is rows for a table that is kept up to date by itself.
type Delivery struct {
	Table   string
	Mode    string
	Columns []Field
	// Key tells the rows of a delivery apart. The last one with the same key stays.
	Key []string
	// Of is whose rows these are, by column. A replace and a window take away only what is
	// theirs, and a row of somebody else refuses the delivery.
	Of map[string]string
	// Period is the one of a window.
	Period *Period
	// Still is asked when nobody else can write any more. An error leaves everything as it was.
	Still func(context.Context) error
	// Stale takes away the rows of the owner from before a moment, after these go in.
	Stale *Stale
	// Space is how much the tables of the file may take, or zero for any size.
	Space int64
}

// Stale are the rows whose column has less than a value, or nothing.
type Stale struct{ Column, Before string }

// ErrNoSpace is for a delivery that would not fit.
var ErrNoSpace = errors.New("uploads: there is no space for the delivery")

// Field is a column with its type in SQL.
type Field struct{ Name, Type string }

// Period has the days that a window has rows of. To is not in it.
type Period struct{ Column, From, To string }

// Receipt is what a delivery did.
type Receipt struct {
	Arrived int64
	Rows    int64 // that the owner has now
	Bytes   int64 // of the file
}

var fieldTypes = []string{"TEXT", "INTEGER", "REAL", "DATE", "DATETIME", "BOOLEAN"}

var deliveredName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// CanDeliver tells whether a table may have this name.
func CanDeliver(name string) bool {
	return deliveredName.MatchString(name) && rowaccess.CanImport(name[:min(len(name), 40)])
}

// Deliver puts rows in the file of the accounts of a source. All of them go in, or none.
// Doing the same delivery again changes nothing, so whoever does not know whether it ended
// does it again.
func (s *Store) Deliver(ctx context.Context, source *models.DataSource, d *Delivery, rows iter.Seq2[[]any, error]) (*Receipt, error) {
	return file{s.Databases.AccountsFile(ctx, source)}.deliver(ctx, d, rows)
}

func (f file) deliver(ctx context.Context, d *Delivery, rows iter.Seq2[[]any, error]) (*Receipt, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	columns := make([]Column, len(d.Columns))
	for i, column := range d.Columns {
		columns[i] = Column{Name: column.Name}
	}
	staged, err := f.stageAs(ctx, columns, d.define(), d.within(ctx, f, rows))
	if err != nil {
		return nil, err
	}
	defer staged.done()
	receipt, err := d.put(ctx, staged.connection)
	if err != nil {
		return nil, err
	}
	receipt.Bytes, err = used(ctx, staged.connection)

	return receipt, err
}

func (d *Delivery) check() error {
	has := func(name string) bool {
		return slices.ContainsFunc(d.Columns, func(c Field) bool { return c.Name == name })
	}
	if !CanDeliver(d.Table) || len(d.Columns) == 0 {
		return fmt.Errorf("uploads: %q is not a table for a delivery", d.Table)
	}
	for i, column := range d.Columns {
		if !deliveredName.MatchString(column.Name) || !slices.Contains(fieldTypes, column.Type) ||
			slices.ContainsFunc(d.Columns[:i], func(c Field) bool { return c.Name == column.Name }) {
			return fmt.Errorf("uploads: %q %q is not a column for a delivery", column.Name, column.Type)
		}
	}
	needed := slices.Clone(d.Key)
	for name := range d.Of {
		needed = append(needed, name)
	}
	if d.Period != nil {
		needed = append(needed, d.Period.Column)
	}
	for _, name := range needed {
		if !has(name) {
			return fmt.Errorf("uploads: the delivery has no column %q", name)
		}
	}
	switch {
	case d.Mode == ReplaceRows, d.Mode == UpdateRows && len(d.Key) > 0, d.Mode == WindowRows && d.Period != nil:
		return nil
	}

	return fmt.Errorf("uploads: the mode %q needs something else", d.Mode)
}

// within stops at what does not fit, before it fills the disk.
func (d *Delivery) within(ctx context.Context, f file, rows iter.Seq2[[]any, error]) iter.Seq2[[]any, error] {
	if d.Space == 0 {
		return rows
	}

	return func(yield func([]any, error) bool) {
		used, err := f.used(ctx)
		if err == nil && used >= d.Space {
			err = ErrNoSpace
		}
		if err != nil {
			yield(nil, err)

			return
		}
		for row, err := range rows {
			for _, cell := range row {
				if text, ok := cell.(string); ok {
					used += int64(len(text))
				}
				used += 4
			}
			if used > d.Space {
				yield(nil, ErrNoSpace)

				return
			}
			if !yield(row, err) {
				return
			}
		}
	}
}

// used is what the tables take. The file itself never gets smaller: what is deleted leaves
// pages for what comes later.
func used(ctx context.Context, connection *sql.Conn) (int64, error) {
	var pages, free, size int64
	for name, value := range map[string]*int64{"page_count": &pages, "freelist_count": &free, "page_size": &size} {
		if err := connection.QueryRowContext(ctx, "pragma main."+name).Scan(value); err != nil {
			return 0, err
		}
	}

	return (pages - free) * size, nil
}

func (f file) used(ctx context.Context) (int64, error) {
	if _, err := os.Stat(f.path); os.IsNotExist(err) {
		return 0, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return 0, err
	}
	defer done()
	total, err := used(ctx, connection)
	if info, statErr := os.Stat(f.path + "-wal"); statErr == nil {
		total += info.Size()
	}

	return total, err
}

func (d *Delivery) define() string {
	parts := make([]string, len(d.Columns))
	for i, column := range d.Columns {
		parts[i] = quoted(column.Name) + " " + column.Type
	}

	return "(" + strings.Join(parts, ", ") + ")"
}

// put moves the rows to the table. Nobody sees them before the commit.
func (d *Delivery) put(ctx context.Context, connection *sql.Conn) (*Receipt, error) {
	receipt := &Receipt{}
	if err := d.settle(ctx, connection, receipt); err != nil {
		return nil, err
	}
	// Whoever reads then goes on with the table of before. It works the same without it.
	_, _ = connection.ExecContext(ctx, "pragma journal_mode = wal")
	_, _ = connection.ExecContext(ctx, "pragma journal_size_limit = 4194304")
	if err := leaveNothing(ctx, connection); err != nil {
		return nil, err
	}
	if err := run(ctx, connection, "begin immediate"); err != nil {
		return nil, err
	}
	if d.Still != nil {
		if err := d.Still(ctx); err != nil {
			return nil, err
		}
	}
	if err := d.fit(ctx, connection); err != nil {
		return nil, err
	}
	names := make([]string, len(d.Columns))
	for i, column := range d.Columns {
		names[i] = quoted(column.Name)
	}
	main, list := "main."+quoted(d.Table), strings.Join(names, ", ")
	where, values := d.theirs()
	switch d.Mode {
	case WindowRows:
		column := quoted(d.Period.Column)
		where, values = where+" and "+column+" >= ? and "+column+" < ?", append(values, d.Period.From, d.Period.To)
		fallthrough
	case ReplaceRows:
		if _, err := connection.ExecContext(ctx, "delete from "+main+" where "+where, values...); err != nil {
			return nil, err
		}
	case UpdateRows:
		// The names of the index are of the whole file.
		index := quoted("key_of_" + d.Table)
		if err := run(ctx, connection, "create index if not exists main."+index+" on "+quoted(d.Table)+" ("+d.keys("")+")"); err != nil {
			return nil, err
		}
		if err := run(ctx, connection, "delete from "+main+" where exists (select 1 from temp.staged s where "+d.sameKey("s", main)+")"); err != nil {
			return nil, err
		}
	}
	if err := run(ctx, connection, "insert into "+main+" ("+list+") select "+list+" from temp.staged order by rowid"); err != nil {
		return nil, err
	}
	where, values = d.theirs()
	if d.Stale != nil {
		column := quoted(d.Stale.Column)
		old := "delete from " + main + " where " + where + " and (" + column + " is null or " + column + " < ?)"
		if _, err := connection.ExecContext(ctx, old, append(slices.Clone(values), d.Stale.Before)...); err != nil {
			return nil, err
		}
	}
	if err := connection.QueryRowContext(ctx, "select count(*) from "+main+" where "+where, values...).Scan(&receipt.Rows); err != nil {
		return nil, err
	}

	return receipt, run(ctx, connection, "commit")
}

// settle checks the rows that arrived, and leaves one for each key: a list that changes while
// it is read gives the same row in two pages.
func (d *Delivery) settle(ctx context.Context, connection *sql.Conn, receipt *Receipt) error {
	if len(d.Key) > 0 {
		if err := run(ctx, connection,
			"create index temp.staged_key on staged ("+d.keys("")+")",
			"delete from temp.staged where rowid not in (select max(rowid) from temp.staged group by "+d.keys("")+")",
		); err != nil {
			return err
		}
	}
	if err := connection.QueryRowContext(ctx, "select count(*) from temp.staged").Scan(&receipt.Arrived); err != nil {
		return err
	}
	where, values := d.theirs()
	if d.Period != nil {
		column := quoted(d.Period.Column)
		where, values = where+" and "+column+" is not null and "+column+" >= ? and "+column+" < ?", append(values, d.Period.From, d.Period.To)
	}
	strange := 0
	if err := connection.QueryRowContext(ctx, "select count(*) from temp.staged where not ("+where+")", values...).Scan(&strange); err != nil {
		return err
	}
	if strange > 0 {
		// The next delivery would not take them away.
		return fmt.Errorf("uploads: %d rows are not of the owner or of the period of the delivery", strange)
	}

	return nil
}

// theirs is the condition of the rows of the owner.
func (d *Delivery) theirs() (string, []any) {
	where, values := "1 = 1", []any{}
	for _, column := range d.Columns {
		if value, ok := d.Of[column.Name]; ok {
			where, values = where+" and "+quoted(column.Name)+" is ?", append(values, value)
		}
	}

	return where, values
}

func (d *Delivery) keys(prefix string) string {
	names := make([]string, len(d.Key))
	for i, name := range d.Key {
		names[i] = prefix + quoted(name)
	}

	return strings.Join(names, ", ")
}

func (d *Delivery) sameKey(a, b string) string {
	same := make([]string, len(d.Key))
	for i, name := range d.Key {
		same[i] = a + "." + quoted(name) + " is " + b + "." + quoted(name)
	}

	return strings.Join(same, " and ")
}

// fit makes the table, or gives it the columns that are new. What it had stays, and is empty
// in them. A column that did not come stays too: another account may have it.
func (d *Delivery) fit(ctx context.Context, connection *sql.Conn) error {
	had, err := fieldsOf(ctx, connection, d.Table)
	if err != nil {
		return err
	}
	main := "main." + quoted(d.Table)
	if had == nil || d.Mode == ReplaceRows && len(d.Of) == 0 {
		return run(ctx, connection, "drop table if exists "+main, "create table "+main+" "+d.define())
	}
	wanted, changed := slices.Clone(had), false
	for _, column := range d.Columns {
		i := slices.IndexFunc(wanted, func(c Field) bool { return c.Name == column.Name })
		switch {
		case i < 0:
			if err := run(ctx, connection, "alter table "+main+" add column "+quoted(column.Name)+" "+column.Type); err != nil {
				return err
			}
		case wanted[i].Type != column.Type:
			wanted[i], changed = column, true
		}
	}
	if !changed {
		return nil
	}
	// SQLite does not change the type of a column.
	now, err := fieldsOf(ctx, connection, d.Table)
	if err != nil {
		return err
	}
	whole := Delivery{Columns: append(wanted, now[len(had):]...)}
	names := make([]string, len(now))
	for i, column := range now {
		names[i] = quoted(column.Name)
	}
	list := strings.Join(names, ", ")

	return run(ctx, connection,
		`create table main."rebuilt" `+whole.define(),
		`insert into main."rebuilt" (`+list+`) select `+list+` from `+main,
		"drop table "+main,
		`alter table main."rebuilt" rename to `+quoted(d.Table),
	)
}

func fieldsOf(ctx context.Context, connection *sql.Conn, table string) ([]Field, error) {
	rows, err := connection.QueryContext(ctx, "select name, type from pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var fields []Field
	for rows.Next() {
		var field Field
		if err := rows.Scan(&field.Name, &field.Type); err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}

	return fields, rows.Err()
}

// leaveNothing writes over what leaves a page. It is for every write, and not only for the
// ones that delete: rows also move from a page to another, and a copy would stay in the first.
func leaveNothing(ctx context.Context, connection *sql.Conn) error {
	return run(ctx, connection, "pragma secure_delete = on")
}

// Forgotten is what to take away from a table: the rows of an owner, or a column. Without an
// owner it is for everybody.
type Forgotten struct {
	Table  string
	Column string
	Of     map[string]string
}

// Forget takes things away for good: the pages that had them are written over.
func (s *Store) Forget(ctx context.Context, source *models.DataSource, what Forgotten) error {
	return file{s.Databases.AccountsFile(ctx, source)}.forget(ctx, what)
}

func (f file) forget(ctx context.Context, what Forgotten) error {
	if _, err := os.Stat(f.path); os.IsNotExist(err) {
		return nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return err
	}
	defer done()
	fields, err := fieldsOf(ctx, connection, what.Table)
	if err != nil || fields == nil {
		return err
	}
	main := "main." + quoted(what.Table)
	d := &Delivery{Columns: fields, Of: what.Of}
	where, values := d.theirs()
	if what.Column != "" && !slices.ContainsFunc(fields, func(c Field) bool { return c.Name == what.Column }) {
		return nil
	}
	if err := leaveNothing(ctx, connection); err != nil {
		return err
	}
	statement := "delete from " + main + " where " + where
	switch {
	case what.Column != "" && len(what.Of) == 0:
		statement = "alter table " + main + " drop column " + quoted(what.Column)
	case what.Column != "":
		statement = "update " + main + " set " + quoted(what.Column) + " = null where " + where
	case len(what.Of) == 0:
		statement = "drop table " + main
	}
	if _, err := connection.ExecContext(ctx, statement, values...); err != nil {
		return err
	}
	// What is still in the log is what was there before.
	_, _ = connection.ExecContext(ctx, "pragma wal_checkpoint(truncate)")

	return nil
}

// Rename writes a value in the rows of an owner, for what is about all of them.
func (s *Store) Rename(ctx context.Context, source *models.DataSource, table, column, value string, of map[string]string) error {
	f := file{s.Databases.AccountsFile(ctx, source)}
	if _, err := os.Stat(f.path); os.IsNotExist(err) {
		return nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return err
	}
	defer done()
	fields, err := fieldsOf(ctx, connection, table)
	if err != nil || !slices.ContainsFunc(fields, func(c Field) bool { return c.Name == column }) {
		return err
	}
	where, values := (&Delivery{Columns: fields, Of: of}).theirs()
	_, err = connection.ExecContext(ctx, "update main."+quoted(table)+" set "+quoted(column)+" = ? where "+where, append([]any{value}, values...)...)

	return err
}
