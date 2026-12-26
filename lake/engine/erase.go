package engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ErrLeft is when something of a person was still found after erasing them.
var ErrLeft = errors.New("something of the person is still in the lake")

// Erasure is about a person: the rows that have one of these signs go away, and nothing of them
// stays in a file, in an older version or in the catalog.
type Erasure struct {
	Signs []Sign `json:"signs"`
	// Grace is how long the queries that began before may go on. The files wait for them.
	Grace time.Duration `json:"grace"`
}

// Sign is a value that says that a row is of the person. Capital letters and spaces around it do
// not count.
type Sign struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Value  string `json:"value"`
}

// Seen is where a value is.
type Seen struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Rows   int64  `json:"rows"`
}

// Erased tells how many rows each sign has, or had, in the same order.
type Erased struct {
	Rows []int64 `json:"rows"`
	// Mentions are the texts that have a value inside of them, such as a note that somebody wrote.
	// Only looking tells them.
	Mentions []Seen `json:"mentions"`
	// Left are the rows of each table, after erasing.
	Left map[string]int64 `json:"left"`
}

func (s Sign) value() string { return strings.ToLower(strings.TrimSpace(s.Value)) }

func (s Sign) condition() string {
	return "lower(trim(CAST(" + identifier(s.Column) + " AS VARCHAR))) = " + quoted(s.value())
}

// shortest is how long a value has to be for finding it inside of a text to mean anything.
const shortest = 5

// Look tells where the person is, and changes nothing.
func (w *Writer) Look(ctx context.Context, e Erasure) (*Erased, error) {
	found, err := w.count(ctx, e)
	if err != nil {
		return nil, err
	}
	values := map[string]bool{}
	for _, sign := range e.Signs {
		if value := sign.value(); len(value) >= shortest {
			values[value] = true
		}
	}
	if len(values) == 0 {
		return found, nil
	}
	texts, err := w.texts(ctx)
	if err != nil {
		return nil, err
	}
	for _, one := range texts {
		column := "lower(" + identifier(one.Column) + ")"
		var inside []string
		for _, value := range slices.Sorted(maps.Keys(values)) {
			inside = append(inside, "contains("+column+", "+quoted(value)+") AND trim("+column+") <> "+quoted(value))
		}
		one.Rows, err = count(ctx, w.conn, "SELECT count(*) FROM lake.main."+identifier(one.Table)+" WHERE "+strings.Join(inside, " OR "))
		if err != nil {
			return nil, err
		}
		if one.Rows > 0 {
			found.Mentions = append(found.Mentions, one)
		}
	}

	return found, nil
}

func (w *Writer) texts(ctx context.Context) ([]Seen, error) {
	rows, err := w.conn.QueryContext(ctx, `SELECT table_name, column_name FROM duckdb_columns()
		WHERE database_name = 'lake' AND schema_name = 'main' AND data_type = 'VARCHAR' ORDER BY ALL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var texts []Seen
	for rows.Next() {
		var one Seen
		if err := rows.Scan(&one.Table, &one.Column); err != nil {
			return nil, err
		}
		texts = append(texts, one)
	}

	return texts, rows.Err()
}

// count refuses what is not there: whoever asks would think that the person is not either.
func (w *Writer) count(ctx context.Context, e Erasure) (*Erased, error) {
	if len(e.Signs) == 0 {
		return nil, refuse("There is nobody to look for.")
	}
	found := &Erased{Rows: make([]int64, len(e.Signs)), Mentions: []Seen{}}
	lost, err := w.marked(ctx)
	if err != nil {
		return nil, err
	}
	// One question for each table: there is a sign for each of its columns when somebody looks.
	of := map[string][]int{}
	for i, sign := range e.Signs {
		if sign.value() == "" {
			return nil, refuse("There is no value to look for in %q.", sign.Column)
		}
		if slices.Contains(lost, sign.Table) {
			continue // it has no rows until all of them come again
		}
		there, err := count(ctx, w.conn, `SELECT count(*) FROM duckdb_columns() WHERE database_name = 'lake' AND schema_name = 'main'
			AND table_name = `+quoted(sign.Table)+` AND lower(column_name) = lower(`+quoted(sign.Column)+`)`)
		if err != nil {
			return nil, err
		}
		if there == 0 {
			return nil, refuse("There is no published column %q in %q.", sign.Column, sign.Table)
		}
		of[sign.Table] = append(of[sign.Table], i)
	}
	for table, signs := range of {
		counts, into := make([]string, len(signs)), make([]any, len(signs))
		for at, i := range signs {
			counts[at], into[at] = "count(*) FILTER (WHERE "+e.Signs[i].condition()+")", &found.Rows[i]
		}
		if err := w.conn.QueryRowContext(ctx, "SELECT "+strings.Join(counts, ", ")+" FROM lake.main."+identifier(table)).Scan(into...); err != nil {
			return nil, err
		}
	}

	return found, nil
}

// Erase may be asked again: it goes on from wherever another process stopped. The writer can do
// nothing else after it.
func (w *Writer) Erase(ctx context.Context, e Erasure) (*Erased, error) {
	// A table without its files cannot be read, and nobody can be taken out of it.
	lost, err := w.Lost(ctx)
	if err != nil {
		return nil, err
	}
	found, err := w.count(ctx, e)
	if err != nil {
		return nil, err
	}
	// The place where the lake was before has the person too.
	if err := w.leave(ctx); err != nil {
		return nil, err
	}
	signs := map[string][]string{}
	for _, sign := range e.Signs {
		if !slices.Contains(lost, sign.Table) {
			signs[sign.Table] = append(signs[sign.Table], sign.condition())
		}
	}
	// The table is made again even without such a row, because the files and the catalog may have
	// what a delivery took away. The least and the greatest value of each column are there too, and
	// they stay when the row goes.
	for _, table := range slices.Sorted(maps.Keys(signs)) {
		name := "lake.main." + identifier(table)
		if err := w.run(ctx, "CREATE OR REPLACE TABLE "+name+" AS SELECT * FROM "+name+" WHERE ("+strings.Join(signs[table], " OR ")+") IS NOT TRUE"); err != nil {
			return nil, err
		}
	}
	if err := w.run(ctx, "CALL ducklake_expire_snapshots('lake', older_than => now())"); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(e.Grace):
	}
	if err := w.run(ctx, sweep...); err != nil {
		return nil, err
	}
	if err := w.prove(ctx, e); err != nil {
		return nil, err
	}

	found.Left = map[string]int64{}
	for table := range signs {
		if found.Left[table], err = count(ctx, w.conn, "SELECT count(*) FROM lake.main."+identifier(table)); err != nil {
			return nil, err
		}
	}

	w.note(ctx)

	return found, w.compact(ctx, e)
}

// sweep deletes the files that the current version does not have, when no older one is kept.
var sweep = []string{
	"CALL ducklake_cleanup_old_files('lake', cleanup_all => true)",
	"CALL ducklake_delete_orphaned_files('lake', cleanup_all => true)",
}

// metadata is what DuckLake calls the catalog of the lake.
const metadata = "__ducklake_metadata_lake."

// prove looks again, in what a query reads and in what it does not.
func (w *Writer) prove(ctx context.Context, e Erasure) error {
	left, err := w.count(ctx, e)
	if err != nil {
		return err
	}
	for i, rows := range left.Rows {
		if rows > 0 {
			return fmt.Errorf("%w: %d rows of %s", ErrLeft, rows, e.Signs[i].Table)
		}
	}
	// A table that was made again has no rows that are only marked as deleted, so what is left to
	// ask is whether there is a file of nobody.
	known := map[string]bool{}
	rows, err := w.conn.QueryContext(ctx, "SELECT path FROM "+metadata+"ducklake_data_file UNION ALL SELECT path FROM "+metadata+"ducklake_delete_file")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		known[filepath.Base(path)] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	return w.each(ctx, func(path string) error {
		if !known[filepath.Base(path)] {
			return fmt.Errorf("%w: a file that no table has", ErrLeft)
		}

		return nil
	})
}

// each gives the files that there are, without asking the catalog.
func (w *Writer) each(ctx context.Context, give func(path string) error) error {
	// The ones on the disk too: a lake that is in the store has none there.
	err := filepath.WalkDir(filepath.Join(w.lake.Published(), "files"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return ignoreMissing(err)
		}

		return give(path)
	})
	if err != nil || !w.catalog.remote() {
		return err
	}
	rows, err := w.conn.QueryContext(ctx, "SELECT file FROM glob("+quoted(w.catalog.files+"**")+")")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		if err := give(path); err != nil {
			return err
		}
	}

	return rows.Err()
}

// compact writes the catalog again. SQLite leaves what was deleted in its pages and in its log, and
// DuckDB has no way to ask it for this.
func (w *Writer) compact(ctx context.Context, e Erasure) error {
	elsewhere, err := w.described(ctx, e)
	if err != nil {
		return err
	}
	if err := w.rest(); err != nil {
		return err
	}
	if err := settle(ctx, w.catalog.path, "VACUUM"); err != nil {
		return err
	}
	for _, sign := range e.Signs {
		value := sign.value()
		if len(value) < shortest || elsewhere[value] {
			continue
		}
		for _, name := range []string{w.catalog.path, w.catalog.path + "-wal"} {
			has, err := inside(name, value)
			if err != nil {
				return err
			}
			if has {
				return fmt.Errorf("%w: the catalog has it", ErrLeft)
			}
		}
	}

	return nil
}

// described are the values that the catalog has because of a column that nobody asked about.
// Whoever looked was told of it. For a column of the person it is something that was left.
func (w *Writer) described(ctx context.Context, e Erasure) (map[string]bool, error) {
	elsewhere := map[string]bool{}
	for _, sign := range e.Signs {
		for _, stats := range []string{"ducklake_table_column_stats", "ducklake_file_column_stats"} {
			rows, err := w.conn.QueryContext(ctx, `SELECT DISTINCT t.table_name, c.column_name FROM `+metadata+stats+` s
				JOIN `+metadata+`ducklake_table t ON t.table_id = s.table_id
				JOIN `+metadata+`ducklake_column c ON c.table_id = s.table_id AND c.column_id = s.column_id
				WHERE contains(lower(s.min_value), $1) OR contains(lower(s.max_value), $1)`, sign.value())
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var table, column string
				if err := rows.Scan(&table, &column); err != nil {
					rows.Close()

					return nil, err
				}
				if slices.ContainsFunc(e.Signs, func(s Sign) bool {
					return s.Table == table && fold(s.Column) == fold(column) && s.value() == sign.value()
				}) && len(sign.value()) >= shortest {
					rows.Close()

					return nil, fmt.Errorf("%w: the catalog has it for %s", ErrLeft, table)
				}
				elsewhere[sign.value()] = true
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return nil, err
			}
		}
	}

	return elsewhere, nil
}

// inside tells whether the bytes of a file have a text, however its letters are written.
func inside(path, text string) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	reader, wanted := bufio.NewReaderSize(file, 1<<20), []byte(text)
	block, kept := make([]byte, 1<<20), 0
	for {
		n, err := io.ReadFull(reader, block[kept:])
		part := bytes.ToLower(block[:kept+n])
		if bytes.Contains(part, wanted) {
			return true, nil
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = nil
			}

			return false, err
		}
		kept = copy(block, block[len(block)-4*len(wanted):])
	}
}
