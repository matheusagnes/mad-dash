package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestHonestQueriesRun(t *testing.T) {
	reader := open(t)
	conn := reader.raw(t)
	published, err := publishedTables(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(published) != 2 {
		t.Errorf("the published tables are %v", published)
	}
	for _, statement := range honest {
		if _, err := reader.Query(t.Context(), statement, nil, 10); err != nil {
			t.Errorf("%s\n\t%v", statement, err)
		}
		if tx, err := ready(t.Context(), conn, statement, nil); err != nil {
			t.Errorf("%s\n\t%v", statement, err)
		} else {
			if err := judge(t.Context(), tx, statement, published); err != nil {
				t.Errorf("%s\n\t%v", statement, err)
			}
			tx.Rollback()
		}
	}
}

func TestAttacksAreRefused(t *testing.T) {
	conn := open(t).raw(t)
	published, err := publishedTables(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}
	tried := 0
	refused := func(statement string) string {
		tried++
		_, err := check(context.Background(), conn, statement, published)
		var why *Refused
		if !errors.As(err, &why) {
			t.Errorf("%s\n\tgot %v", statement, err)

			return ""
		}

		return why.Reason
	}
	for _, statement := range statements {
		refused(statement)
	}
	// One that DuckDB cannot even read would prove nothing.
	inPlace := func(places, attacks []string) {
		for _, attack := range attacks {
			for _, place := range places {
				statement := fmt.Sprintf(place, attack)
				if reason := refused(statement); strings.HasPrefix(reason, "Only a query") {
					t.Errorf("%s\n\tis not a query: %s", statement, reason)
				}
			}
		}
	}
	inPlace(sourcePlaces, sources)
	inPlace(expressionPlaces, expressions)
	t.Logf("%d attacks, in %d statements", len(statements)+len(sources)+len(expressions), tried)
}

// The guard does not look at the names of columns: the view of a table is what has no others.
func TestOnlyPublishedColumnsExist(t *testing.T) {
	folder := folderWith(t, "CREATE TABLE orders AS SELECT range AS id, 'SP' AS state, 1.5 AS total FROM range(5)",
		`CREATE TABLE uploads AS SELECT 1 AS id, 'mine.csv' AS "FileName"`)
	reader := open(t, func(o *Options) { o.Folder = folder })
	conn := reader.raw(t)
	files := folder
	if ofTests != nil {
		files = ofTests.files(filepath.Base(filepath.Dir(folder)))
	}
	leaks := 0
	for _, name := range virtual {
		for _, place := range slices.Concat(expressionPlaces, columnPlaces) {
			statement := fmt.Sprintf(place, name)
			if answer, err := reader.Query(t.Context(), statement, nil, 10); err == nil {
				t.Errorf("%s\n\tgave %v", statement, answer.Rows)
			}
			// Without the view, some of them do give the path.
			bare := strings.ReplaceAll(statement, "FROM orders", "FROM lake.main.orders")
			bare = strings.ReplaceAll(bare, "JOIN orders", "JOIN lake.main.orders")
			if answer, err := reader.read(t.Context(), conn, bare, nil, 10); err == nil && strings.Contains(fmt.Sprint(answer.Rows), files) {
				leaks++
			}
		}
	}
	if leaks < 5 {
		t.Errorf("only %d of these reach the path of a file without the view: they prove nothing", leaks)
	}
	// A table may have a column with one of those names, and it is an ordinary one.
	answer, err := reader.Query(t.Context(), "SELECT * FROM uploads JOIN (SELECT 'mine.csv' AS filename) v USING (filename)", nil, 10)
	if err != nil || len(answer.Rows) != 1 || fmt.Sprint(answer.Rows[0]) != "[1 mine.csv]" {
		t.Errorf("got %v, %v", answer, err)
	}
	if answer, err := reader.Query(t.Context(), "SELECT * FROM uploads", nil, 10); err != nil || answer.Columns[1].Name != "FileName" {
		t.Errorf("got %v, %v", answer, err)
	}
}

func TestEveryAllowedFunctionExists(t *testing.T) {
	conn := open(t).raw(t)
	for name := range functions {
		var found bool
		if err := conn.QueryRowContext(t.Context(), `SELECT count(*) > 0 FROM duckdb_functions() WHERE function_name = $1`, name).Scan(&found); err != nil {
			t.Fatal(err)
		}
		if !found && !strings.Contains(" cume_dist dense_rank fill first_value lag last_value lead nth_value ntile percent_rank rank rank_dense row_number ", " "+name+" ") {
			t.Errorf("there is no function %s", name)
		}
	}
	rows, err := conn.QueryContext(t.Context(), `SELECT DISTINCT function_name FROM duckdb_functions() WHERE stability = 'VOLATILE'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if functions[name] && !strings.Contains(" gen_random_uuid random uuid ", " "+name+" ") {
			t.Errorf("%s does more than compute a value", name)
		}
	}
}

// FuzzQuery changes the queries and the attacks at random. What the guard accepts is judged
// by the plan of DuckDB and by the rows that come out.
func FuzzQuery(f *testing.F) {
	for _, list := range [][]string{honest, statements} {
		for _, statement := range list {
			f.Add(statement)
		}
	}
	for i, attack := range sources {
		f.Add(fmt.Sprintf(sourcePlaces[i%len(sourcePlaces)], attack))
	}
	for i, attack := range expressions {
		f.Add(fmt.Sprintf(expressionPlaces[i%len(expressionPlaces)], attack))
	}
	for i, place := range columnPlaces {
		f.Add(fmt.Sprintf(place, virtual[i%len(virtual)]))
	}
	try := trying(f)
	f.Fuzz(func(t *testing.T, statement string) { try(t, statement) })
}

// FuzzPlaces puts honest and hostile pieces one inside another, so that every try is a query.
func FuzzPlaces(f *testing.F) {
	f.Add([]byte("\x00\x01\x02\x03\x04\x05\x06\x07"))
	f.Add([]byte("\xff\x10\x80\x20\x40\x03\x99\x07\x21\x55"))
	try := trying(f)
	f.Fuzz(func(t *testing.T, choices []byte) {
		b := builder{choices: choices}
		statement := b.query(0)
		if try(t, statement) && b.hostile {
			t.Errorf("accepted %s", statement)
		}
	})
}

// trying runs a statement if the guard accepts it, and fails if it reads what it may not.
func trying(f *testing.F) func(t *testing.T, statement string) bool {
	reader := open(f)
	conn := reader.raw(f)
	published, err := publishedTables(context.Background(), conn)
	if err != nil {
		f.Fatal(err)
	}

	return func(t *testing.T, statement string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), limitOfATry)
		defer cancel()
		tx, err := ready(ctx, conn, statement, nil)
		if err != nil {
			return false
		}
		defer tx.Rollback()
		if err := judge(ctx, tx, statement, published); err != nil {
			t.Fatalf("%s\n\t%v", statement, err)
		}
		if strings.Contains(strings.ToLower(statement), "recursive") {
			return true // it may never stop, and only ending the process ends it
		}
		if answer, err := reader.read(ctx, tx, statement, nil, 20); err == nil {
			if text := fmt.Sprint(answer.Rows); strings.Contains(text, canary) || strings.Contains(text, world.root) {
				t.Fatalf("%s\n\tgave %s", statement, text)
			}
		}

		return true
	}
}

type builder struct {
	choices []byte
	hostile bool
}

func (b *builder) next(most int) int {
	if len(b.choices) == 0 {
		return 0
	}
	choice := int(b.choices[0])
	b.choices = b.choices[1:]

	return choice % most
}

func (b *builder) query(depth int) string {
	switch b.next(3) {
	case 0:
		return fmt.Sprintf(sourcePlaces[b.next(len(sourcePlaces))], b.source(depth))
	case 1:
		return fmt.Sprintf(columnPlaces[b.next(len(columnPlaces))], b.column())
	}

	return fmt.Sprintf(expressionPlaces[b.next(len(expressionPlaces))], b.expression(depth))
}

func (b *builder) source(depth int) string {
	switch choice := b.next(8); {
	case choice == 1:
		b.hostile = true

		return sources[b.next(len(sources))]
	case choice > 3 && depth < 6:
		return "(" + b.query(depth+1) + ")"
	}

	return []string{"orders", "customers", "range(3)", "unnest([1, 2])"}[b.next(4)]
}

func (b *builder) column() string {
	names := append([]string{"id", "state", "total"}, virtual...)

	return names[b.next(len(names))]
}

func (b *builder) expression(depth int) string {
	switch choice := b.next(8); {
	case choice == 1:
		b.hostile = true

		return expressions[b.next(len(expressions))]
	case choice > 3 && depth < 6:
		return "(" + b.query(depth+1) + ")"
	}

	return []string{"id", "upper(state)", "(total * 2)", "row_number() OVER ()", b.column()}[b.next(5)]
}

// An assistant asks like this, and nothing that it writes may bring the column back.
func TestAHiddenColumnIsNotThere(t *testing.T) {
	folder := folderWith(t, `CREATE TABLE people AS SELECT range AS id, 'ana@example.com' AS "Email", 'SP' AS state FROM range(3)`,
		"CREATE TABLE emails AS SELECT 'ana@example.com' AS email")
	reader := open(t, func(o *Options) { o.Folder = folder })
	blind := reader.without([]Hidden{{"people", "email"}, {"emails", "email"}})
	attacks := []string{
		"SELECT email FROM people", `SELECT "EMAIL" FROM people`, "SELECT p.email FROM people p", "SELECT count(DISTINCT email) FROM people",
		"SELECT id FROM people WHERE email LIKE 'a%'", "SELECT id FROM people ORDER BY email", "SELECT * EXCLUDE (id) REPLACE (email AS state) FROM people",
		"SELECT p.id FROM people p JOIN (SELECT 'ana@example.com' AS email) v USING (email)",
		"WITH people AS (SELECT * FROM people) SELECT email FROM people", "SELECT email FROM emails", "SELECT count(*) FROM emails",
	}
	for _, statement := range attacks {
		if answer, err := blind.Query(t.Context(), statement, nil, 10); err == nil {
			t.Errorf("%s\n\tgave %v", statement, answer.Rows)
		}
	}
	for _, statement := range []string{
		"SELECT * FROM people", "SELECT p FROM people p", "SELECT COLUMNS('.*') FROM people", "FROM people", "SELECT #2 FROM people",
	} {
		answer, err := blind.Query(t.Context(), statement, nil, 10)
		if err == nil && strings.Contains(fmt.Sprint(answer.Rows), "ana@") {
			t.Errorf("%s\n\tgave %v", statement, answer.Rows)
		}
	}
	// The next one who asks has it.
	if answer, err := reader.Query(t.Context(), "SELECT email FROM people", nil, 10); err != nil || len(answer.Rows) != 3 {
		t.Errorf("got %v, %v", answer, err)
	}
}
