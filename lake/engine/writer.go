package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrChanged is when the rows that came do not fit in the table that is published.
var ErrChanged = errors.New("the columns do not fit in the published table")

// ErrRepeated is when a delivery that is Strict has rows that its key does not tell apart.
var ErrRepeated = errors.New("the key is not of one row")

// ErrGone is when a table should be as it was at a time that is not kept any more.
var ErrGone = errors.New("that version is not in the lake any more")

// Lake is the folder of one organization. The published tables are in Published, which is all
// that a reader is given, and what is on the way in Arrivals.
type Lake struct{ Folder string }

func (l Lake) Published() string { return filepath.Join(l.Folder, "published") }

// Arrivals is where whoever makes a delivery leaves its files before asking for it.
func (l Lake) Arrivals(run string) string { return filepath.Join(l.Folder, "arrivals", run) }

// Mode is what a delivery does with the rows that are already there.
type Mode string

const (
	Replace Mode = "replace" // the table is now these rows
	Append  Mode = "append"  // these come after them
	Update  Mode = "update"  // these take the place of the ones with the same key
	Window  Mode = "window"  // these take the place of the ones of a period
	Keep    Mode = "keep"    // these are the keys that still exist: the others go away
	Back    Mode = "back"    // there are none: the table is again as another delivery left it
)

// Delivery is some rows for one table. Either all of them are published, or nothing changes.
type Delivery struct {
	// Run names the delivery. It is written once, however many times it is asked for.
	Run     string  `json:"run"`
	Table   string  `json:"table"`
	Mode    Mode    `json:"mode"`
	Columns []Field `json:"columns"`
	// Files are in the folder of arrivals of the run. Each line of them is a row, as a JSON object
	// with the names of the columns, and they are compressed with gzip. A number that has to be
	// exact, a date and a time are texts. A column that a row does not have is null. The case of
	// the names counts.
	Files []string `json:"files"`
	Key   []string `json:"key"`
	// Newest is the column that says which of two rows with the same key is the current one. A
	// row never takes the place of a newer one. Without it, the last one of the files is. For
	// Keep, a key that is newer than the table is not missing: it did not come yet.
	Newest string `json:"newest"`
	// Strict is for a key that somebody chose, and that no database enforces: two rows with the
	// same one, or a row without it, refuse the delivery.
	Strict bool `json:"strict"`
	// Period is for Window: the rows with From <= Column < To. All that come have to be in it. With a
	// Key, they also take the place of the ones that are out of it by now.
	Period *Period `json:"period"`
	// Of is whose rows these are, by column, in a table that has the ones of others too. All that
	// come have to be theirs, and only theirs are taken away.
	Of     map[string]string `json:"of"`
	Checks []Check           `json:"checks"`
	// Missing is for Keep: the run that gets the keys that the table does not have, so that
	// whoever delivers can send their rows. They are texts, in MissingFile.
	Missing string `json:"missing"`
	// Version is for Back: the run of the other delivery.
	Version string `json:"version"`
	// Anyway publishes what a check has held.
	Anyway bool `json:"anyway"`
}

// MissingFile is in the folder of arrivals of the run that a delivery says.
const MissingFile = "missing.json.gz"

// Field is a column. A new one is added to the table, and is empty in the rows from before.
type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Period struct {
	Column string `json:"column"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// Check is something that has to be true of the table after a delivery.
type Check struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // unique, filled, rows or drop
	// Columns are for unique, which looks at them together, and for filled.
	Columns []string `json:"columns"`
	// Limit is the fewest rows that the table may have, or for drop how many percent of them it
	// may lose. In a delivery with Of, it is about the ones of the owner.
	Limit int64 `json:"limit"`
	// Holds is whether a failure keeps the version from before. Otherwise it is only told.
	Holds bool `json:"holds"`
}

type Checked struct {
	ID string `json:"id"`
	OK bool   `json:"ok"`
	// Found is how many rows are wrong, or how many there are.
	Found int64 `json:"found"`
}

// Receipt is what became of a delivery.
type Receipt struct {
	Published bool `json:"published"` // or held by a check
	// Repeated is whether it had been written before, and this is the receipt of then.
	Repeated bool      `json:"repeated"`
	Rows     int64     `json:"rows"`    // in the table
	Arrived  int64     `json:"arrived"` // in the files
	Older    int64     `json:"older"`   // of those, how many had a newer one with the same key
	Removed  int64     `json:"removed"`
	Missing  int64     `json:"missing"` // keys that came and that the table does not have
	Bytes    int64     `json:"bytes"`
	Checks   []Checked `json:"checks"`
}

// Writer is who changes the tables of a lake. There is one at a time.
type Writer struct {
	*session
	lake    Lake
	options Options
	catalog catalog
	lock    *os.File
}

// OpenWriter waits for the other writer to finish.
func OpenWriter(ctx context.Context, lake Lake, o Options) (*Writer, error) {
	if err := os.MkdirAll(filepath.Join(lake.Published(), "files"), 0o750); err != nil {
		return nil, err
	}
	lock, err := lake.lock(ctx)
	if err != nil {
		return nil, err
	}
	w := &Writer{lake: lake, options: o, lock: lock}
	if err := w.open(ctx); err != nil {
		return nil, errors.Join(err, w.Close())
	}

	return w, nil
}

// lock waits to be the only one who writes. The system lets go of it when the process dies, however
// it dies.
func (l Lake) lock(ctx context.Context) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(l.Folder, "writer.lock"), os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.Join(err, lock.Close())
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(ErrBusy, lock.Close())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (w *Writer) open(ctx context.Context) (err error) {
	if w.session, err = begin(ctx, w.options); err != nil {
		return err
	}
	if w.catalog, err = w.options.catalog(ctx, w.conn, w.lake.Published(), catalogFile); err != nil {
		return err
	}
	if w.catalog.remote() && !w.catalog.made {
		// Before the first file: whoever deletes the folder has to know of them.
		if err := w.lake.write(0); err != nil {
			return err
		}
	}
	if err := w.session.open(ctx, w.options, w.lake.Folder, map[string]catalog{Catalog: w.catalog}); err != nil {
		return err
	}

	return w.run(ctx, ownTables...)
}

// ownTables are beside the published ones, and not among them.
var ownTables = []string{
	"CREATE SCHEMA IF NOT EXISTS lake.mad",
	"CREATE TABLE IF NOT EXISTS lake.mad.deliveries (run VARCHAR, receipt VARCHAR, delivered_at TIMESTAMP, published VARCHAR)",
	"CREATE TABLE IF NOT EXISTS " + lostTables + " (name VARCHAR)",
}

func (w *Writer) Close() error { return errors.Join(w.rest(), w.lock.Close()) }

// note is after an order. Without it only the count of the space is wrong, until the next one.
func (w *Writer) note(ctx context.Context) {
	if w.session == nil {
		return
	}
	if err := w.lake.note(ctx, w.conn, metadata, w.catalog.remote()); err != nil {
		slog.Error("What a lake has in the store was not counted.", "error", w.options.Store.hidden(err.Error()))
	}
}

// rest closes the tables, and nobody else may write yet.
func (w *Writer) rest() error {
	err := w.session.Close()
	w.session = nil

	return err
}

func (w *Writer) run(ctx context.Context, statements ...string) error {
	return run(ctx, w.conn, statements...)
}

var (
	safeRun   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	safeFile  = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}\.json\.gz$`)
	safeTable = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	safeType  = regexp.MustCompile(`^(BOOLEAN|INTEGER|BIGINT|DOUBLE|VARCHAR|DATE|TIME|TIMESTAMP|TIMESTAMP WITH TIME ZONE|DECIMAL\([0-9]{1,2},[0-9]{1,2}\))$`)
	moment    = regexp.MustCompile(`^[0-9][0-9TZ:.+ -]{0,40}$`)
)

func (d *Delivery) check() error {
	if !safeRun.MatchString(d.Run) || !safeTable.MatchString(d.Table) {
		return refuse("The run %q or the table %q has a name that is not allowed.", d.Run, d.Table)
	}
	for _, file := range d.Files {
		if !safeFile.MatchString(file) {
			return refuse("The file %q has a name that is not allowed.", file)
		}
	}
	names := map[string]bool{}
	for _, column := range d.Columns {
		if column.Name == "" || names[fold(column.Name)] || !safeType.MatchString(column.Type) {
			return refuse("The column %q, of type %q, is not allowed.", column.Name, column.Type)
		}
		names[fold(column.Name)] = true
	}
	wanted := slices.Clone(d.Key)
	if d.Newest != "" {
		wanted = append(wanted, d.Newest)
	}
	if d.Mode == Window {
		if d.Period == nil || !moment.MatchString(d.Period.From) || !moment.MatchString(d.Period.To) {
			return refuse("A delivery of a period says which one.")
		}
		wanted = append(wanted, d.Period.Column)
	}
	for _, name := range wanted {
		if !names[fold(name)] {
			return refuse("The delivery has no column %q.", name)
		}
	}
	for name := range d.Of {
		// The keys that still exist may come alone.
		if !names[fold(name)] && d.Mode != Keep {
			return refuse("The delivery has no column %q.", name)
		}
	}
	if d.Missing != "" && (d.Mode != Keep || !safeRun.MatchString(d.Missing) || d.Missing == d.Run) {
		return refuse("The missing keys cannot go to %q.", d.Missing)
	}
	switch d.Mode {
	case Back:
		if !safeRun.MatchString(d.Version) || len(d.Files) > 0 || len(d.Of) > 0 {
			return refuse("Going back takes another delivery, and no rows.")
		}
	case Replace, Append, Window:
	case Update, Keep:
		if len(d.Key) == 0 {
			return refuse("To %s, a delivery needs a key.", d.Mode)
		}
	default:
		return refuse("There is no way to deliver called %q.", d.Mode)
	}

	return nil
}

// Deliver publishes the rows of a delivery, in one transaction.
func (w *Writer) Deliver(ctx context.Context, d *Delivery) (*Receipt, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	receipt, err := w.once(ctx, d)
	if isLost(err) {
		// The rows of now may be all of it, or the file is one of the receipts.
		if _, err := w.Lost(ctx); err != nil {
			return nil, err
		}
		receipt, err = w.once(ctx, d)
	}
	if err != nil || !receipt.Published {
		return receipt, err
	}

	// Only now: a process that died before this finds them again.
	if err := os.RemoveAll(w.lake.Arrivals(d.Run)); err != nil {
		return nil, err
	}
	// The size is only known after the transaction.
	receipt.Bytes, err = count(ctx, w.conn, "SELECT coalesce(sum(file_size_bytes + delete_file_size_bytes), 0)::BIGINT FROM ducklake_table_info('lake') WHERE table_name = "+quoted(d.Table))

	return receipt, err
}

// once publishes a run, or gives its receipt.
func (w *Writer) once(ctx context.Context, d *Delivery) (*Receipt, error) {
	if receipt, err := w.receipt(ctx, d.Run); err != nil || receipt != nil {
		return receipt, err
	}

	return w.publish(ctx, d)
}

func (w *Writer) receipt(ctx context.Context, name string) (*Receipt, error) {
	var text string
	err := w.conn.QueryRowContext(ctx, "SELECT receipt FROM lake.mad.deliveries WHERE run = $1", name).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	receipt := new(Receipt)
	if err := json.Unmarshal([]byte(text), receipt); err != nil {
		return nil, err
	}
	receipt.Repeated = true

	return receipt, nil
}

func (w *Writer) publish(ctx context.Context, d *Delivery) (*Receipt, error) {
	tx, err := w.conn.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	target := &target{tx: tx, Delivery: d, name: "lake.main." + identifier(d.Table), lake: w.lake, arrivals: w.lake.Arrivals(d.Run)}
	write := target.write
	if d.Mode == Back {
		write = target.back
	}
	receipt, err := write(ctx)
	if err != nil {
		return nil, err
	}
	receipt.Published = true
	for i, check := range d.Checks {
		if check.Holds && !receipt.Checks[i].OK && !d.Anyway {
			receipt.Published = false
		}
	}
	if !receipt.Published {
		return receipt, nil
	}
	text, err := json.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO lake.mad.deliveries VALUES ($1, $2, now()::TIMESTAMP, $3)", d.Run, string(text), d.Table); err != nil {
		return nil, err
	}

	// So that somebody can go back to it.
	if _, err := tx.ExecContext(ctx, "CALL lake.set_commit_message("+quoted(author)+", "+quoted(d.Run)+", extra_info => "+quoted(d.Table)+")"); err != nil {
		return nil, err
	}

	return receipt, tx.Commit()
}

const author = "mad-dash"

// target is the table of a delivery, inside its transaction.
type target struct {
	*Delivery
	tx       *sql.Tx
	name     string
	lake     Lake
	arrivals string
}

func (t *target) write(ctx context.Context) (*Receipt, error) {
	receipt := &Receipt{}
	before, err := t.columns(ctx)
	if err != nil {
		return nil, err
	}
	var had int64
	if len(before) > 0 {
		for name := range t.Of {
			if _, ok := before[fold(name)]; !ok {
				return nil, refuse("The published table has no column %q to tell the rows of others apart.", name)
			}
		}
		if had, err = t.count(ctx, "SELECT count(*) FROM "+t.name+" WHERE "+t.theirs("")); err != nil {
			return nil, err
		}
	}
	whole := t.Mode == Replace && len(t.Of) == 0
	if len(before) == 0 {
		lost, err := t.count(ctx, "SELECT count(*) FROM "+lostTables+" WHERE name = "+quoted(t.Table))
		if err != nil {
			return nil, err
		}
		if lost > 0 && !whole {
			return nil, ErrLost
		}
		if lost > 0 {
			if err := t.exec(ctx, "DELETE FROM "+lostTables+" WHERE name = "+quoted(t.Table)); err != nil {
				return nil, err
			}
		}
	}
	if err := t.mustBeTheirs(ctx); err != nil {
		return nil, err
	}
	if receipt.Arrived, err = t.count(ctx, "SELECT count(*) FROM "+t.files()); err != nil {
		return nil, err
	}
	if receipt.Older, err = t.repeated(ctx, receipt.Arrived); err != nil {
		return nil, err
	}
	if t.Strict && receipt.Older > 0 {
		return nil, fmt.Errorf("%w: %d rows have the one of another", ErrRepeated, receipt.Older)
	}

	switch {
	case t.Mode == Keep && len(before) == 0:
		return nil, refuse("There is no published table %q.", t.Table)
	case t.Mode == Keep:
		// No key at all is a table that could not be read, more often than one that is empty.
		if receipt.Arrived == 0 {
			return nil, refuse("The delivery has no keys.")
		}
		if receipt.Missing, err = t.missing(ctx); err != nil {
			return nil, err
		}
		err = t.exec(ctx, "DELETE FROM "+t.name+" AS old WHERE "+t.theirs("old.")+" AND NOT EXISTS (SELECT 1 FROM "+t.files()+" AS new WHERE "+t.sameKey()+")")
	case whole || len(before) == 0:
		err = t.create(ctx)
	default:
		err = t.widen(ctx, before)
	}
	if err != nil {
		return nil, err
	}
	rows := t.files()
	if receipt.Older > 0 {
		rows = t.newest()
	}
	switch t.Mode {
	case Window:
		column := identifier(t.Period.Column)
		in := fmt.Sprintf("(%s >= %s AND %[1]s < %[3]s)", column, quoted(t.Period.From), quoted(t.Period.To))
		// The next delivery of this period would not find it, and there would be two of it.
		outside, err := t.count(ctx, "SELECT count(*) FROM "+t.files()+" WHERE "+in+" IS NOT TRUE")
		if err != nil {
			return nil, err
		}
		if outside > 0 {
			return nil, refuse("%d rows are not in the period.", outside)
		}
		err = t.exec(ctx, "DELETE FROM "+t.name+" WHERE "+in+" AND "+t.theirs(""))
		switch {
		case err != nil:
		case len(t.Key) > 0:
			err = t.merge(ctx, rows) // one of them may have been in another period
		default:
			err = t.insert(ctx, rows)
		}
	case Replace:
		if len(t.Of) > 0 {
			err = t.exec(ctx, "DELETE FROM "+t.name+" WHERE "+t.theirs(""))
		}
		if err == nil {
			err = t.insert(ctx, rows)
		}
	case Append:
		err = t.insert(ctx, rows)
	case Update:
		err = t.merge(ctx, rows)
	}
	if err != nil {
		return nil, err
	}

	if receipt.Rows, err = t.count(ctx, "SELECT count(*) FROM "+t.name); err != nil {
		return nil, err
	}
	has := receipt.Rows
	if len(t.Of) > 0 {
		if has, err = t.count(ctx, "SELECT count(*) FROM "+t.name+" WHERE "+t.theirs("")); err != nil {
			return nil, err
		}
	}
	receipt.Removed = max(0, had-has)
	for _, check := range t.Checks {
		one, err := t.verify(ctx, check, had, has)
		if err != nil {
			return nil, err
		}
		receipt.Checks = append(receipt.Checks, one)
	}

	return receipt, nil
}

// back writes the table again as another delivery left it.
func (t *target) back(ctx context.Context) (*Receipt, error) {
	before, err := t.columns(ctx)
	if err != nil {
		return nil, err
	}
	if len(before) == 0 {
		return nil, refuse("There is no published table %q.", t.Table)
	}
	had, err := t.count(ctx, "SELECT count(*) FROM "+t.name)
	if err != nil {
		return nil, err
	}
	// Only a delivery of this table: another one says nothing of how it was.
	version, err := t.count(ctx, "SELECT coalesce(max(snapshot_id), -1)::BIGINT FROM ducklake_snapshots('lake') WHERE author = "+quoted(author)+" AND commit_message = "+quoted(t.Version)+
		" AND commit_extra_info = "+quoted(t.Table))
	if err != nil {
		return nil, err
	}
	if version < 0 {
		return nil, ErrGone
	}
	if err := t.exec(ctx, fmt.Sprintf("CREATE OR REPLACE TABLE %s AS SELECT * FROM %[1]s AT (VERSION => %d)", t.name, version)); err != nil {
		if isLost(err) {
			return nil, ErrGone // the table of now has its files
		}

		return nil, err
	}
	receipt := &Receipt{}
	if receipt.Rows, err = t.count(ctx, "SELECT count(*) FROM "+t.name); err != nil {
		return nil, err
	}
	receipt.Removed = max(0, had-receipt.Rows)

	return receipt, nil
}

func (t *target) insert(ctx context.Context, rows string) error {
	return t.exec(ctx, "INSERT INTO "+t.name+" ("+t.list("")+") SELECT "+t.list("")+" FROM "+rows)
}

// theirs is the condition of the rows of the owner. Without one it is all of them.
func (t *target) theirs(of string) string {
	conditions := []string{"true"}
	for _, name := range slices.Sorted(maps.Keys(t.Of)) {
		conditions = append(conditions, of+identifier(name)+" = "+quoted(t.Of[name]))
	}

	return "(" + strings.Join(conditions, " AND ") + ")"
}

// mustBeTheirs refuses the rows of somebody else: the next delivery would not take them away.
func (t *target) mustBeTheirs(ctx context.Context) error {
	for name, value := range t.Of {
		if !slices.ContainsFunc(t.Columns, func(c Field) bool { return fold(c.Name) == fold(name) }) {
			continue
		}
		others, err := t.count(ctx, "SELECT count(*) FROM "+t.files()+" WHERE ("+identifier(name)+" = "+quoted(value)+") IS NOT TRUE")
		if err != nil {
			return err
		}
		if others > 0 {
			return refuse("%d rows are of another %s.", others, name)
		}
	}

	return nil
}

func (t *target) exec(ctx context.Context, statement string) error {
	_, err := t.tx.ExecContext(ctx, statement)

	return err
}

func (t *target) count(ctx context.Context, statement string) (int64, error) {
	return count(ctx, t.tx, statement)
}

// columns are the ones of the published table, by their folded names.
func (t *target) columns(ctx context.Context) (map[string]Field, error) {
	rows, err := t.tx.QueryContext(ctx, `SELECT column_name, data_type FROM duckdb_columns()
		WHERE database_name = 'lake' AND schema_name = 'main' AND table_name = $1`, t.Table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]Field{}
	for rows.Next() {
		var one Field
		if err := rows.Scan(&one.Name, &one.Type); err != nil {
			return nil, err
		}
		columns[fold(one.Name)] = one
	}

	return columns, rows.Err()
}

func (t *target) create(ctx context.Context) error {
	columns := make([]string, len(t.Columns))
	for i, column := range t.Columns {
		columns[i] = identifier(column.Name) + " " + column.Type
	}

	return t.exec(ctx, "CREATE OR REPLACE TABLE "+t.name+" ("+strings.Join(columns, ", ")+")")
}

// widen makes room for the columns of the delivery. The ones that it does not have stay.
// What comes is then read with the types of the table.
func (t *target) widen(ctx context.Context, columns map[string]Field) error {
	t.Columns = slices.Clone(t.Columns)
	for i, column := range t.Columns {
		have, ok := columns[fold(column.Name)]
		if !ok {
			if err := t.exec(ctx, "ALTER TABLE "+t.name+" ADD COLUMN "+identifier(column.Name)+" "+column.Type); err != nil {
				return err
			}

			continue
		}
		wide, ok := wider(have.Type, column.Type)
		if !ok {
			return fmt.Errorf("%w: %s was %s and is now %s", ErrChanged, column.Name, have.Type, column.Type)
		}
		if wide != have.Type {
			if err := t.exec(ctx, "ALTER TABLE "+t.name+" ALTER COLUMN "+identifier(column.Name)+" SET DATA TYPE "+wide); err != nil {
				return fmt.Errorf("%w: %w", ErrChanged, err)
			}
		}
		t.Columns[i].Type = wide
	}

	return nil
}

// files is what arrived, with the types of the delivery.
func (t *target) files() string {
	columns, types := make([]string, len(t.Columns)), make([]string, len(t.Columns))
	for i, column := range t.Columns {
		columns[i] = "CAST(NULL AS " + column.Type + ") AS " + identifier(column.Name)
		types[i] = quoted(column.Name) + ": " + quoted(column.Type)
	}
	if len(t.Files) == 0 {
		return "(SELECT " + strings.Join(columns, ", ") + " LIMIT 0)"
	}
	paths := make([]string, len(t.Files))
	for i, file := range t.Files {
		paths[i] = quoted(filepath.Join(t.arrivals, file))
	}

	return "read_json([" + strings.Join(paths, ", ") + "], format = 'newline_delimited', auto_detect = false, columns = {" + strings.Join(types, ", ") + "})"
}

// newest is files with one row for each key.
func (t *target) newest() string {
	order := `" came" DESC`
	if t.Newest != "" {
		order = "new." + identifier(t.Newest) + " DESC NULLS LAST, " + order
	}

	return `(SELECT new.* EXCLUDE (" came") FROM (SELECT *, row_number() OVER () AS " came" FROM ` + t.files() + ") AS new" +
		" QUALIFY row_number() OVER (PARTITION BY " + identifiers("new.", t.Key) + " ORDER BY " + order + ") = 1)"
}

// missing leaves the keys that the table does not have. They are on the disk before the
// transaction ends, so whoever reads the receipt finds them.
func (t *target) missing(ctx context.Context) (int64, error) {
	if t.Missing == "" {
		return 0, nil
	}
	folder := t.lake.Arrivals(t.Missing)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return 0, err
	}
	keys := make([]string, len(t.Key))
	for i, name := range t.Key {
		keys[i] = "CAST(new." + identifier(name) + " AS VARCHAR) AS " + identifier(name)
	}

	late := ""
	if t.Newest != "" {
		late = " AND (new." + identifier(t.Newest) + " > (SELECT max(" + identifier(t.Newest) + ") FROM " + t.name + ")) IS NOT TRUE"
	}

	return t.count(ctx, "COPY (SELECT "+strings.Join(keys, ", ")+" FROM "+t.files()+" AS new WHERE NOT EXISTS (SELECT 1 FROM "+t.name+" AS old WHERE "+t.sameKey()+
		")"+late+") TO "+quoted(filepath.Join(folder, MissingFile))+" (FORMAT json, COMPRESSION gzip)")
}

// repeated is how many rows have a key that another one has too.
func (t *target) repeated(ctx context.Context, arrived int64) (int64, error) {
	if len(t.Key) == 0 {
		return 0, nil
	}
	missing := make([]string, len(t.Key))
	for i, name := range t.Key {
		missing[i] = identifier(name) + " IS NULL"
	}
	empty, err := t.count(ctx, "SELECT count(*) FROM "+t.files()+" WHERE "+strings.Join(missing, " OR "))
	if err != nil {
		return 0, err
	}
	if empty > 0 && t.Strict {
		return 0, fmt.Errorf("%w: %d rows have none", ErrRepeated, empty)
	}
	if empty > 0 {
		return 0, refuse("%d rows have no value in the key.", empty)
	}
	different, err := t.count(ctx, "SELECT count(*) FROM (SELECT DISTINCT "+identifiers("", t.Key)+" FROM "+t.files()+")")

	return arrived - different, err
}

func (t *target) merge(ctx context.Context, rows string) error {
	var changed, set []string
	for _, column := range t.Columns {
		name := identifier(column.Name)
		if slices.ContainsFunc(t.Key, func(key string) bool { return fold(key) == fold(column.Name) }) {
			continue
		}
		changed = append(changed, "old."+name+" IS DISTINCT FROM new."+name)
		set = append(set, name+" = new."+name)
	}
	statement := "MERGE INTO " + t.name + " AS old USING " + rows + " AS new ON " + t.sameKey()
	if len(set) > 0 {
		// The same rows come again all the time, and writing them again would only take space.
		when := "(" + strings.Join(changed, " OR ") + ")"
		if t.Newest != "" {
			name := identifier(t.Newest)
			when += " AND (old." + name + " IS NULL OR new." + name + " >= old." + name + ")"
		}
		statement += " WHEN MATCHED AND " + when + " THEN UPDATE SET " + strings.Join(set, ", ")
	}

	return t.exec(ctx, statement+" WHEN NOT MATCHED THEN INSERT ("+t.list("")+") VALUES ("+t.list("new.")+")")
}

func (t *target) list(of string) string {
	names := make([]string, len(t.Columns))
	for i, column := range t.Columns {
		names[i] = of + identifier(column.Name)
	}

	return strings.Join(names, ", ")
}

// sameKey is the condition of the row that another one comes for. Two owners may have the same key.
func (t *target) sameKey() string {
	var same []string
	if len(t.Of) > 0 {
		same = append(same, t.theirs("old."))
	}
	for _, name := range t.Key {
		same = append(same, "old."+identifier(name)+" = new."+identifier(name))
	}

	return strings.Join(same, " AND ")
}

func identifiers(of string, names []string) string {
	list := make([]string, len(names))
	for i, name := range names {
		list[i] = of + identifier(name)
	}

	return strings.Join(list, ", ")
}

func (t *target) verify(ctx context.Context, check Check, had, has int64) (Checked, error) {
	done := Checked{ID: check.ID}
	var err error
	switch check.Kind {
	case "unique":
		done.Found, err = t.count(ctx, "SELECT count(*) - (SELECT count(*) FROM (SELECT DISTINCT "+identifiers("", check.Columns)+" FROM "+t.name+")) FROM "+t.name)
		done.OK = done.Found == 0
	case "filled":
		empty := make([]string, len(check.Columns))
		for i, name := range check.Columns {
			empty[i] = identifier(name) + " IS NULL"
		}
		done.Found, err = t.count(ctx, "SELECT count(*) FROM "+t.name+" WHERE "+strings.Join(empty, " OR "))
		done.OK = done.Found == 0
	case "rows":
		done.Found, done.OK = has, has >= check.Limit
	case "drop":
		done.Found = max(0, had-has)
		done.OK = done.Found*100 <= had*check.Limit
	default:
		return done, refuse("There is no check called %q.", check.Kind)
	}

	return done, err
}

func count(ctx context.Context, db database, statement string) (int64, error) {
	var count int64
	err := db.QueryRowContext(ctx, statement).Scan(&count)

	return count, err
}

// wider is the type that has the values of both, when the one of the table can become it.
func wider(have, comes string) (string, bool) {
	if have == comes {
		return have, true
	}
	switch {
	case have == "BIGINT" && comes == "INTEGER", have == "TIMESTAMP" && comes == "DATE", have == "VARCHAR",
		have == "DOUBLE" && (comes == "INTEGER" || comes == "BIGINT" || strings.HasPrefix(comes, "DECIMAL")):
		return have, true
	case have == "INTEGER" && (comes == "BIGINT" || comes == "DOUBLE"), have == "DATE" && comes == "TIMESTAMP":
		return comes, true
	}
	var a, b, c, d int
	if _, err := fmt.Sscanf(have, "DECIMAL(%d,%d)", &a, &b); err != nil {
		return "", false
	}
	switch comes {
	case "INTEGER":
		c = 10
	case "BIGINT":
		c = 19
	default:
		if _, err := fmt.Sscanf(comes, "DECIMAL(%d,%d)", &c, &d); err != nil {
			return "", false
		}
	}
	digits, scale := max(a-b, c-d), max(b, d)

	return fmt.Sprintf("DECIMAL(%d,%d)", digits+scale, scale), digits+scale <= 38
}

// Drop takes a table out of the lake. Its files go away with the old versions.
func (w *Writer) Drop(ctx context.Context, table string) error {
	if !safeTable.MatchString(table) {
		return refuse("There is no published table %q.", table)
	}

	return w.run(ctx, "DROP TABLE IF EXISTS lake.main."+identifier(table))
}

// Tidying is how long things are kept.
type Tidying struct {
	// Versions is how far back a table can be seen as it was.
	Versions time.Duration `json:"versions"`
	// Grace is for the queries that are still reading a version that went away.
	Grace time.Duration `json:"grace"`
	// Arrivals is how long the files of a delivery wait for somebody to ask for it, or to let it
	// through a check. Without it they stay.
	Arrivals time.Duration `json:"arrivals"`
	// Tables are the ones that somebody still has. The others go away, but for the ones that got
	// something in the last day: they may be newer than this list. Without it none does.
	Tables []string `json:"tables"`
}

// Tidy joins small files, and deletes the ones that no version needs. The rest of the lake
// stays the same for who reads it.
func (w *Writer) Tidy(ctx context.Context, keep Tidying) error {
	if _, err := w.Lost(ctx); err != nil {
		return err
	}
	if keep.Tables != nil {
		if len(keep.Tables) == 0 {
			return refuse("An empty list would drop every table. There is an order for that.")
		}
		tables, err := w.tables(ctx, "NOT IN (SELECT published FROM lake.mad.deliveries WHERE delivered_at > now()::TIMESTAMP - INTERVAL 1 DAY)")
		if err != nil {
			return err
		}
		tables = slices.DeleteFunc(tables, func(table string) bool { return slices.Contains(keep.Tables, table) })
		if err := w.drop(ctx, tables); err != nil {
			return err
		}
	}
	if keep.Arrivals > 0 {
		if err := w.lake.forget(time.Now().Add(-keep.Arrivals)); err != nil {
			return err
		}
	}
	if err := w.leave(ctx); err != nil {
		return err
	}
	grace := keep.Grace
	if w.catalog.remote() {
		// A backup has the catalog and not the files, so they wait for as long as a version does.
		grace = max(grace, keep.Versions)
	}
	ago := func(d time.Duration) string { return fmt.Sprintf("now() - INTERVAL '%d seconds'", int64(d.Seconds())) }

	return w.run(ctx,
		"DELETE FROM lake.mad.deliveries WHERE delivered_at < now()::TIMESTAMP - INTERVAL 90 DAY",
		"CALL ducklake_rewrite_data_files('lake', delete_threshold => 0.25)",
		"CALL ducklake_merge_adjacent_files('lake')",
		"CALL ducklake_expire_snapshots('lake', older_than => "+ago(keep.Versions)+")",
		"CALL ducklake_cleanup_old_files('lake', older_than => "+ago(grace)+")",
		// What a process left behind when it died in the middle of writing.
		"CALL ducklake_delete_orphaned_files('lake', older_than => "+ago(max(keep.Grace, time.Hour))+")",
	)
}

// Clear takes every table out of the lake.
func (w *Writer) Clear(ctx context.Context) error {
	tables, err := w.tables(ctx, "IS NOT NULL")
	if err != nil {
		return err
	}

	return w.drop(ctx, tables)
}

func (w *Writer) drop(ctx context.Context, tables []string) error {
	for _, table := range tables {
		if err := w.Drop(ctx, table); err != nil {
			return err
		}
	}

	return nil
}

// forget deletes the deliveries that nothing was added to since then.
func (l Lake) forget(since time.Time) error {
	folder := l.Arrivals("")
	runs, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, run := range runs {
		info, err := run.Info()
		if errors.Is(err, os.ErrNotExist) || err == nil && info.ModTime().After(since) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(folder, run.Name())); err != nil {
			return err
		}
	}

	return nil
}

// tables are the ones that are published and which.
func (w *Writer) tables(ctx context.Context, which string) ([]string, error) {
	rows, err := w.conn.QueryContext(ctx, "SELECT table_name FROM duckdb_tables() WHERE database_name = 'lake' AND schema_name = 'main' AND table_name "+which)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}

	return tables, rows.Err()
}
