package engine

import (
	"bytes"
	"compress/gzip"
	"context"
	secrets "crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// lakeOf has a name of its own: the folders are of each test, and the store is of all of them.
func lakeOf(t *testing.T) Lake { return Lake{Folder: filepath.Join(t.TempDir(), secrets.Text())} }

// arrive leaves the rows of a query in the arrivals of a run, as whoever delivers does.
func arrive(t *testing.T, lake Lake, run, file, query string) {
	t.Helper()
	if err := os.MkdirAll(lake.Arrivals(run), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("COPY (" + query + ") TO " + quoted(filepath.Join(lake.Arrivals(run), file)) + " (FORMAT json, COMPRESSION gzip)"); err != nil {
		t.Fatal(err)
	}
}

func writing() Options {
	o := options("")
	o.Memory, o.Disk = "512MB", "512MB"

	return o
}

func deliver(t *testing.T, lake Lake, d Delivery) (*Receipt, error) {
	t.Helper()
	writer, err := OpenWriter(t.Context(), lake, writing())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()

	return writer.Deliver(t.Context(), &d)
}

// shows compares what a reader gets, as text.
func shows(t *testing.T, lake Lake, statement, want string) {
	t.Helper()
	answer, err := open(t, func(o *Options) { o.Folder = lake.Published() }).Query(t.Context(), statement, nil, 100)
	if err != nil {
		t.Errorf("%s: %v", statement, err)

		return
	}
	if got := fmt.Sprint(answer.Rows); got != want {
		t.Errorf("%s gave %s, and not %s", statement, got, want)
	}
}

var sales = []Field{{"id", "BIGINT"}, {"state", "VARCHAR"}, {"day", "DATE"}}

const all = "SELECT id, state, strftime(day, '%m-%d') FROM sales ORDER BY id, state"

func TestDeliveries(t *testing.T) {
	lake := lakeOf(t)
	for i, c := range []struct {
		what  string
		rows  string
		d     Delivery
		want  string // of all
		older int64
	}{
		{
			"the first one makes the table, with the newest row of each key",
			"(1, 'SP', DATE '2026-01-01'), (2, 'RJ', DATE '2026-01-02'), (2, 'MG', DATE '2026-01-03')",
			Delivery{Mode: Update, Key: []string{"id"}, Newest: "day"}, "[[1 SP 01-01] [2 MG 01-03]]", 1,
		},
		{
			"an update changes, adds, and does not bring back an older row",
			"(1, 'BA', DATE '2026-01-05'), (2, 'old', DATE '2026-01-01'), (3, 'SC', DATE '2026-01-05')",
			Delivery{Mode: Update, Key: []string{"ID"}, Newest: "day"}, "[[1 BA 01-05] [2 MG 01-03] [3 SC 01-05]]", 0,
		},
		{
			"without a column that says which is newer, the last one is",
			"(3, 'first', DATE '2026-01-05'), (3, 'last', DATE '2026-01-01')",
			Delivery{Mode: Update, Key: []string{"id"}}, "[[1 BA 01-05] [2 MG 01-03] [3 last 01-01]]", 1,
		},
		{
			"more rows go after the others",
			"(3, 'again', DATE '2026-01-09')",
			Delivery{Mode: Append}, "[[1 BA 01-05] [2 MG 01-03] [3 again 01-09] [3 last 01-01]]", 0,
		},
		{
			"a period takes the place of what was in it, and its end is not part of it",
			"(9, 'new', DATE '2026-01-03')",
			Delivery{Mode: Window, Period: &Period{"day", "2026-01-03", "2026-01-09"}}, "[[3 again 01-09] [3 last 01-01] [9 new 01-03]]", 0,
		},
		{
			"only the keys that still exist stay",
			"(3, '', NULL::DATE)",
			Delivery{Mode: Keep, Key: []string{"id"}}, "[[3 again 01-09] [3 last 01-01]]", 0,
		},
		{"the whole table is another", "(7, 'só', DATE '2026-02-01')", Delivery{Mode: Replace}, "[[7 só 02-01]]", 0},
		{"and it may be empty", "", Delivery{Mode: Replace}, "[]", 0},
	} {
		c.d.Run, c.d.Table, c.d.Columns = fmt.Sprintf("run-%d", i), "sales", sales
		if c.rows != "" {
			c.d.Files = []string{"1.json.gz"}
			arrive(t, lake, c.d.Run, "1.json.gz", "SELECT * FROM (VALUES "+c.rows+") v(id, state, day)")
		}
		receipt, err := deliver(t, lake, c.d)
		if err != nil || !receipt.Published || receipt.Older != c.older {
			t.Fatalf("%s: %+v, %v", c.what, receipt, err)
		}
		shows(t, lake, all, c.want)
		if t.Failed() {
			t.Fatal(c.what)
		}
	}
}

// Many accounts of the same service deliver to one table, each one its own rows.
func TestADeliveryOnlyTouchesTheRowsOfItsOwner(t *testing.T) {
	lake, times := lakeOf(t), 0
	columns := []Field{{"account", "BIGINT"}, {"id", "BIGINT"}, {"day", "DATE"}}
	send := func(owner, rows string, d Delivery) (*Receipt, error) {
		t.Helper()
		times++
		d.Run, d.Table = fmt.Sprintf("run-%d", times), "costs"
		if d.Of == nil {
			d.Of = map[string]string{"Account": owner}
		}
		if d.Columns == nil {
			d.Columns = columns
		}
		if rows != "" {
			d.Files = []string{"1.json.gz"}
			names := make([]string, len(d.Columns))
			for i, column := range d.Columns {
				names[i] = column.Name
			}
			arrive(t, lake, d.Run, "1.json.gz", "SELECT * FROM (VALUES "+rows+") v("+strings.Join(names, ", ")+")")
		}

		return deliver(t, lake, d)
	}
	has := func(want string) {
		t.Helper()
		shows(t, lake, "SELECT account, id, strftime(day, '%m-%d') FROM costs ORDER BY account, id", want)
	}
	done := func(receipt *Receipt, err error) *Receipt {
		t.Helper()
		if err != nil || !receipt.Published {
			t.Fatalf("%+v, %v", receipt, err)
		}

		return receipt
	}
	period := &Period{"day", "2026-01-01", "2026-01-03"}

	done(send("1", "(1, 1, DATE '2026-01-01'), (1, 2, DATE '2026-01-02')", Delivery{Mode: Replace}))
	done(send("2", "(2, 1, DATE '2026-01-01'), (2, 2, DATE '2026-01-02')", Delivery{Mode: Replace}))
	has("[[1 1 01-01] [1 2 01-02] [2 1 01-01] [2 2 01-02]]")
	done(send("1", "(1, 3, DATE '2026-01-02')", Delivery{Mode: Window, Period: period}))
	has("[[1 3 01-02] [2 1 01-01] [2 2 01-02]]")
	done(send("2", "(2, 2)", Delivery{Mode: Keep, Key: []string{"account", "id"}, Columns: columns[:2]}))
	has("[[1 3 01-02] [2 2 01-02]]")
	done(send("2", "(2)", Delivery{Mode: Keep, Key: []string{"id"}, Columns: columns[1:2]}))
	has("[[1 3 01-02] [2 2 01-02]]")
	done(send("1", "(1, 3, DATE '2026-01-05'), (1, 4, DATE '2026-01-05')", Delivery{Mode: Update, Key: []string{"account", "id"}}))
	has("[[1 3 01-05] [1 4 01-05] [2 2 01-02]]")
	done(send("1", "(1, 2, DATE '2026-01-07')", Delivery{Mode: Update, Key: []string{"id"}})) // 2 has one with this key
	has("[[1 2 01-07] [1 3 01-05] [1 4 01-05] [2 2 01-02]]")

	// What was lost is told of the rows of the owner, and not of the ones of everybody.
	receipt, err := send("2", "", Delivery{Mode: Replace, Checks: []Check{{ID: "size", Kind: "drop", Limit: 50, Holds: true}}})
	if err != nil || receipt.Published || receipt.Removed != 1 {
		t.Errorf("an owner that lost everything gave %+v, %v", receipt, err)
	}
	if receipt := done(send("2", "", Delivery{Mode: Replace})); receipt.Rows != 3 || receipt.Removed != 1 {
		t.Errorf("%+v", receipt)
	}

	const left = "[[1 2 01-07] [1 3 01-05] [1 4 01-05]]"
	has(left)
	for _, mode := range []Mode{Replace, Append, Update, Window, Keep} {
		for _, stranger := range []string{"2", "NULL::BIGINT"} {
			_, err := send("1", "(1, 5, DATE '2026-01-01'), ("+stranger+", 6, DATE '2026-01-01')", Delivery{Mode: mode, Key: []string{"id"}, Period: period})
			if refused := (*Refused)(nil); !errors.As(err, &refused) || !strings.Contains(err.Error(), "1 rows are of another Account") {
				t.Errorf("%s with a row of %s gave %v", mode, stranger, err)
			}
		}
	}
	// The table is of the others too, so one of them does not change its types.
	if _, err := send("1", "(1, 1, true)", Delivery{Mode: Replace, Columns: []Field{columns[0], columns[1], {"day", "BOOLEAN"}}}); !errors.Is(err, ErrChanged) {
		t.Errorf("another type gave %v", err)
	}
	if _, err := send("1' OR true --", "", Delivery{Mode: Replace}); err == nil {
		t.Error("a statement was taken as an owner")
	}
	for _, d := range []Delivery{{Mode: Replace}, {Mode: Keep, Key: []string{"id"}, Columns: columns[1:2]}} {
		d.Of = map[string]string{"nothing": "1"}
		if _, err := send("", "", d); !errors.As(err, new(*Refused)) {
			t.Errorf("%s with an owner in a column that is not there gave %v", d.Mode, err)
		}
	}
	has(left)
}

func TestTheSamePeriodAgainDoesNotRepeatRows(t *testing.T) {
	lake := lakeOf(t)
	send := func(run, from, to, rows string) error {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", "SELECT * FROM (VALUES "+rows+") v(id, state, day)")
		_, err := deliver(t, lake, Delivery{Run: run, Table: "sales", Mode: Window, Period: &Period{"day", from, to}, Columns: sales, Files: []string{"1.json.gz"}})

		return err
	}
	for i := range 2 {
		if err := send(fmt.Sprintf("first-%d", i), "2026-01-01", "2026-01-03", "(1, 'a', DATE '2026-01-01'), (2, 'b', DATE '2026-01-02')"); err != nil {
			t.Fatal(err)
		}
	}
	if err := send("next", "2026-01-02", "2026-01-04", "(2, 'c', DATE '2026-01-02'), (3, 'd', DATE '2026-01-03')"); err != nil {
		t.Fatal(err)
	}
	const want = "[[1 a 01-01] [2 c 01-02] [3 d 01-03]]"
	shows(t, lake, all, want)
	for what, row := range map[string]string{"end": "(4, 'x', DATE '2026-01-04')", "before": "(4, 'x', DATE '2026-01-01')", "empty": "(4, 'x', NULL::DATE)"} {
		if err := send(what, "2026-01-02", "2026-01-04", "(2, 'x', DATE '2026-01-02'), "+row); err == nil || !strings.Contains(err.Error(), "1 rows are not in the period") {
			t.Errorf("a row at the %s of the period gave %v", what, err)
		}
	}
	shows(t, lake, all, want)
}

func TestARowThatCameToAPeriodIsNotInTheOneOfBefore(t *testing.T) {
	lake := lakeOf(t)
	for _, c := range []struct {
		run, rows string
		mode      Mode
		want      string
	}{
		{"first", "(1, 'a', DATE '2026-01-01'), (2, 'b', DATE '2026-01-02'), (3, 'c', DATE '2026-02-01')", Update, "[[1 a 01-01] [2 b 01-02] [3 c 02-01]]"},
		{"again", "(1, 'moved', DATE '2026-02-02'), (3, 'c', DATE '2026-02-01')", Window, "[[1 moved 02-02] [2 b 01-02] [3 c 02-01]]"},
		{"before", "", Window, "[[1 moved 02-02] [3 c 02-01]]"},
	} {
		d := Delivery{Run: c.run, Table: "sales", Mode: c.mode, Key: []string{"id"}, Newest: "day", Columns: sales}
		if c.rows != "" {
			d.Files = []string{"1.json.gz"}
			arrive(t, lake, c.run, "1.json.gz", "SELECT * FROM (VALUES "+c.rows+") v(id, state, day)")
		}
		if d.Period = (&Period{"day", "2026-02-01", "2026-03-01"}); c.run == "before" {
			d.Period = &Period{"day", "2026-01-01", "2026-02-01"}
		}
		if _, err := deliver(t, lake, d); err != nil {
			t.Fatal(c.run, err)
		}
		shows(t, lake, all, c.want)
	}
}

func TestATableGoesBackToHowItWas(t *testing.T) {
	lake := lakeOf(t)
	send := func(d Delivery, rows string) (*Receipt, error) {
		t.Helper()
		if d.Columns == nil {
			d.Columns = sales
		}
		if rows != "" {
			d.Files = []string{"1.json.gz"}
			arrive(t, lake, d.Run, "1.json.gz", rows)
		}

		return deliver(t, lake, d)
	}
	must := func(d Delivery, rows string) *Receipt {
		t.Helper()
		receipt, err := send(d, rows)
		if err != nil || !receipt.Published {
			t.Fatalf("%s: %+v, %v", d.Run, receipt, err)
		}

		return receipt
	}
	must(Delivery{Run: "one", Table: "sales", Mode: Update, Key: []string{"id"}}, "SELECT 1 AS id, 'a' AS state, DATE '2026-01-01' AS day")
	must(Delivery{Run: "two", Table: "sales", Mode: Update, Key: []string{"id"}}, "SELECT 2 AS id, 'b' AS state, DATE '2026-01-02' AS day")
	must(Delivery{Run: "other", Table: "other", Mode: Replace}, "SELECT 9 AS id, 'z' AS state, DATE '2026-01-09' AS day")
	// It is another table now, with one column less.
	must(Delivery{Run: "three", Table: "sales", Mode: Replace, Columns: []Field{{"id", "BIGINT"}}}, "SELECT 3 AS id")
	must(Delivery{Run: "four", Table: "sales", Mode: Update, Key: []string{"id"}, Columns: []Field{{"id", "BIGINT"}}}, "SELECT 4 AS id")

	back := Delivery{Run: "back", Table: "sales", Mode: Back, Version: "two"}
	for i := range 2 {
		if receipt, err := deliver(t, lake, back); err != nil || !receipt.Published || receipt.Rows != 2 || receipt.Repeated != (i > 0) || receipt.Bytes == 0 {
			t.Fatalf("%+v, %v", receipt, err)
		}
		shows(t, lake, all, "[[1 a 01-01] [2 b 01-02]]")
	}
	shows(t, lake, "SELECT id FROM other", "[[9]]")
	if receipt := must(Delivery{Run: "further", Table: "sales", Mode: Back, Version: "one"}, ""); receipt.Removed != 1 {
		t.Errorf("%+v", receipt)
	}
	shows(t, lake, all, "[[1 a 01-01]]")
	must(Delivery{Run: "undone", Table: "sales", Mode: Back, Version: "back"}, "")
	shows(t, lake, all, "[[1 a 01-01] [2 b 01-02]]")
	// The rows that come next go to it as to any other.
	must(Delivery{Run: "next", Table: "sales", Mode: Update, Key: []string{"id"}}, "SELECT 2 AS id, 'c' AS state, DATE '2026-01-03' AS day")
	shows(t, lake, all, "[[1 a 01-01] [2 c 01-03]]")

	for what, d := range map[string]Delivery{
		"nobody delivered it":     {Run: "x1", Table: "sales", Mode: Back, Version: "nothing"},
		"it was to another table": {Run: "x2", Table: "sales", Mode: Back, Version: "other"},
	} {
		if _, err := deliver(t, lake, d); !errors.Is(err, ErrGone) {
			t.Errorf("%s: %v", what, err)
		}
	}
	var refused *Refused
	for what, d := range map[string]Delivery{
		"without saying where to": {Run: "x3", Table: "sales", Mode: Back},
		"with rows":               {Run: "x4", Table: "sales", Mode: Back, Version: "one", Files: []string{"1.json.gz"}},
		"a table that is not":     {Run: "x5", Table: "nothing", Mode: Back, Version: "one"},
	} {
		if _, err := deliver(t, lake, d); !errors.As(err, &refused) {
			t.Errorf("%s: %v", what, err)
		}
	}

	// What was tidied away does not come back.
	writer, err := OpenWriter(t.Context(), lake, writing())
	if err != nil {
		t.Fatal(err)
	}
	err = writer.Tidy(t.Context(), Tidying{})
	writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deliver(t, lake, Delivery{Run: "late", Table: "sales", Mode: Back, Version: "one"}); !errors.Is(err, ErrGone) {
		t.Errorf("a version that is not kept gave %v", err)
	}
	shows(t, lake, all, "[[1 a 01-01] [2 c 01-03]]")
}

func TestADeliveryIsWrittenOnce(t *testing.T) {
	lake := lakeOf(t)
	d := Delivery{Run: "one", Table: "sales", Mode: Append, Columns: sales, Files: []string{"1.json.gz"}}
	for i := range 3 {
		// The first one may have been published by a process that did not live to say so.
		arrive(t, lake, "one", "1.json.gz", "SELECT 1 AS id, 'SP' AS state, DATE '2026-01-01' AS day")
		receipt, err := deliver(t, lake, d)
		if err != nil || receipt.Rows != 1 || receipt.Repeated != (i > 0) || receipt.Bytes == 0 {
			t.Fatalf("%+v, %v", receipt, err)
		}
		if _, err := os.Stat(lake.Arrivals("one")); err == nil {
			t.Error("the files that arrived are still there")
		}
	}
	shows(t, lake, all, "[[1 SP 01-01]]")
}

func TestColumnsChange(t *testing.T) {
	lake := lakeOf(t)
	send := func(run, query string, columns ...Field) (*Receipt, error) {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", query)

		return deliver(t, lake, Delivery{Run: run, Table: "t", Mode: Update, Key: []string{"id"}, Columns: columns, Files: []string{"1.json.gz"}})
	}
	const statement = "SELECT * FROM t ORDER BY id"
	for _, c := range []struct {
		run, query string
		columns    []Field
		want       string
	}{
		{"first", "SELECT 1 AS id, 1.5 AS v", []Field{{"id", "INTEGER"}, {"v", "DECIMAL(5,2)"}}, "[[1 1.5]]"},
		{"a new one", "SELECT 2 AS id, 2.5 AS v, 'x' AS extra", []Field{{"id", "INTEGER"}, {"v", "DECIMAL(5,2)"}, {"extra", "VARCHAR"}}, "[[1 1.5 <nil>] [2 2.5 x]]"},
		{"one that did not come", "SELECT 2 AS id, 'y' AS extra", []Field{{"id", "INTEGER"}, {"extra", "VARCHAR"}}, "[[1 1.5 <nil>] [2 2.5 y]]"},
		{"larger", "SELECT 5000000000 AS id, 12345678.1234 AS v", []Field{{"id", "BIGINT"}, {"v", "DECIMAL(12,4)"}}, "[[1 1.5 <nil>] [2 2.5 y] [5000000000 12345678.1234 <nil>]]"},
		{"smaller again", "SELECT 3 AS id, 3 AS v", []Field{{"id", "INTEGER"}, {"v", "INTEGER"}}, "[[1 1.5 <nil>] [2 2.5 y] [3 3 <nil>] [5000000000 12345678.1234 <nil>]]"},
	} {
		if receipt, err := send(strings.ReplaceAll(c.run, " ", "-"), c.query, c.columns...); err != nil || !receipt.Published {
			t.Fatalf("%s: %+v, %v", c.run, receipt, err)
		}
		shows(t, lake, statement, c.want)
	}
	if _, err := send("other", "SELECT 1 AS id, 'text' AS v", Field{"id", "BIGINT"}, Field{"v", "VARCHAR"}); !errors.Is(err, ErrChanged) {
		t.Errorf("a number that became a text gave %v", err)
	}
	shows(t, lake, "SELECT count(*), max(v) FROM t", "[[4 12345678.1234]]")
}

func TestAFailedCheckKeepsTheVersionFromBefore(t *testing.T) {
	lake := lakeOf(t)
	send := func(run, rows string, anyway bool, checks ...Check) *Receipt {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", "SELECT * FROM (VALUES "+rows+") v(id, state, day)")
		receipt, err := deliver(t, lake, Delivery{Run: run, Table: "sales", Mode: Replace, Columns: sales, Files: []string{"1.json.gz"}, Checks: checks, Anyway: anyway})
		if err != nil {
			t.Fatal(err)
		}

		return receipt
	}
	const good = "(1, 'SP', NULL::DATE), (2, 'RJ', NULL), (3, 'MG', NULL), (4, 'BA', NULL)"
	unique := Check{ID: "u", Kind: "unique", Columns: []string{"id"}, Holds: true}
	if receipt := send("good", good, false, unique, Check{ID: "r", Kind: "rows", Limit: 4, Holds: true}); !receipt.Published || !receipt.Checks[1].OK || receipt.Checks[1].Found != 4 {
		t.Fatalf("%+v", receipt)
	}
	const before = "[[1 SP <nil>] [2 RJ <nil>] [3 MG <nil>] [4 BA <nil>]]"
	for run, c := range map[string]struct {
		rows  string
		check Check
		found int64
	}{
		"unique": {"(1, 'a', NULL::DATE), (1, 'b', NULL), (1, 'c', NULL), (2, 'd', NULL)", unique, 2},
		"filled": {"(1, 'a', NULL::DATE), (2, NULL, NULL), (3, 'c', NULL), (4, 'd', NULL)", Check{ID: "f", Kind: "filled", Columns: []string{"id", "state"}, Holds: true}, 1},
		"rows":   {"(1, 'a', NULL::DATE)", Check{ID: "r", Kind: "rows", Limit: 2, Holds: true}, 1},
		"drop":   {"(1, 'a', NULL::DATE)", Check{ID: "d", Kind: "drop", Limit: 50, Holds: true}, 3},
	} {
		if receipt := send(run, c.rows, false, c.check); receipt.Published || receipt.Checks[0].OK || receipt.Checks[0].Found != c.found {
			t.Errorf("%s: %+v", run, receipt)
		}
		shows(t, lake, all, before)
		if _, err := os.Stat(lake.Arrivals(run)); err != nil {
			t.Errorf("%s: what was held is gone: %v", run, err)
		}
	}
	// Two with one name: the second is looked at too.
	if receipt := send("twice", "(1, 'a', NULL::DATE), (1, 'b', NULL)", false, Check{ID: "u", Kind: "rows", Limit: 1, Holds: true}, unique); receipt.Published {
		t.Errorf("%+v", receipt)
	}
	shows(t, lake, all, before)
	warning := unique
	warning.Holds = false
	if receipt := send("warning", good, false, warning); !receipt.Published {
		t.Errorf("a check that only tells gave %+v", receipt)
	}
	// Somebody looked at what was held, and wants it.
	if receipt := send("drop", "(1, 'a', NULL::DATE)", true, Check{ID: "d", Kind: "drop", Limit: 50, Holds: true}); !receipt.Published || receipt.Checks[0].OK {
		t.Errorf("%+v", receipt)
	}
	shows(t, lake, all, "[[1 a <nil>]]")
}

func TestADeliveryCannotSayAnythingElse(t *testing.T) {
	lake := lakeOf(t)
	good := func() Delivery {
		return Delivery{Run: "r", Table: "sales", Mode: Append, Columns: sales, Key: []string{"id"}}
	}
	for what, change := range map[string]func(*Delivery){
		"run":     func(d *Delivery) { d.Run = "../../two" },
		"table":   func(d *Delivery) { d.Table = `x" AS SELECT 1; --` },
		"empty":   func(d *Delivery) { d.Table = "" },
		"mode":    func(d *Delivery) { d.Mode = "drop" },
		"file":    func(d *Delivery) { d.Files = []string{"../../../secret.json.gz"} },
		"type":    func(d *Delivery) { d.Columns = []Field{{"id", "BIGINT); DROP TABLE x; --"}} },
		"no name": func(d *Delivery) { d.Columns = []Field{{"id", "BIGINT"}, {"", "BIGINT"}} },
		"twice":   func(d *Delivery) { d.Columns = []Field{{"id", "BIGINT"}, {"ID", "BIGINT"}} },
		"key":     func(d *Delivery) { d.Key = []string{"nothing"} },
		"no key":  func(d *Delivery) { d.Mode, d.Key = Update, nil },
		"newest":  func(d *Delivery) { d.Newest = "nothing" },
		"period":  func(d *Delivery) { d.Mode = Window },
		"moment":  func(d *Delivery) { d.Mode, d.Period = Window, &Period{"day", "2026' OR 1=1 --", "2027"} },
		"check":   func(d *Delivery) { d.Checks = []Check{{ID: "x", Kind: "sql"}} },
	} {
		d := good()
		change(&d)
		var refused *Refused
		if _, err := deliver(t, lake, d); !errors.As(err, &refused) {
			t.Errorf("%s gave %v", what, err)
		}
	}
	// A name with quotes is only a name.
	d := good()
	d.Columns = []Field{{`i"d`, "BIGINT"}, {"with space", "VARCHAR"}}
	d.Key, d.Files, d.Mode = []string{`i"d`}, []string{"1.json.gz"}, Update
	arrive(t, lake, "r", "1.json.gz", `SELECT 1 AS "i""d", 'it''s' AS "with space"`)
	if _, err := deliver(t, lake, d); err != nil {
		t.Error(err)
	}
	shows(t, lake, "SELECT * FROM sales", "[[1 it's]]")
	arrive(t, lake, "nulls", "1.json.gz", `SELECT NULL AS "i""d", 'x' AS "with space"`)
	d.Run = "nulls"
	var refused *Refused
	if _, err := deliver(t, lake, d); !errors.As(err, &refused) {
		t.Errorf("a key without a value gave %v", err)
	}
}

// order runs the writer that people install, and may kill it.
func order(t *testing.T, lake Lake, o Order, alive time.Duration) *Outcome {
	t.Helper()
	program := os.Getenv("MD_LAKE_COMMAND")
	if program == "" {
		t.Skip("MD_LAKE_COMMAND is the engine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), alive)
	defer cancel()
	command := exec.CommandContext(ctx, program, "write", "-folder", lake.Folder, "-extensions", os.Getenv("MD_LAKE_EXTENSIONS"), "-temporary", t.TempDir())
	command.Env = aroundIt()
	body, _ := json.Marshal(o)
	command.Stdin = bytes.NewReader(body)
	out, err := command.Output()
	if ctx.Err() != nil {
		return nil
	}
	outcome := new(Outcome)
	if err == nil {
		err = json.Unmarshal(out, outcome)
	}
	if err != nil {
		t.Fatal(err)
	}

	return outcome
}

// Killed anywhere, a delivery is there whole or not at all, and asking again finishes it.
func TestKillingTheWriterLosesAndRepeatsNothing(t *testing.T) {
	lake := lakeOf(t)
	columns := []Field{{"id", "BIGINT"}, {"v", "BIGINT"}, {"at", "TIMESTAMP"}}
	rows := func(run string, from, to, v int) Order {
		arrive(t, lake, run, "1.json.gz", fmt.Sprintf("SELECT range AS id, %d AS v, TIMESTAMP '2026-01-01' + INTERVAL %[1]d HOUR AS at FROM range(%d, %d)", v, from, to))

		return Order{Deliver: &Delivery{Run: run, Table: "t", Mode: Update, Key: []string{"id"}, Newest: "at", Columns: columns, Files: []string{"1.json.gz"}}}
	}
	started := time.Now()
	if outcome := order(t, lake, rows("first", 0, 300_000, 0), time.Minute); outcome == nil || outcome.Failure != nil {
		t.Fatalf("%+v", outcome)
	}
	whole := time.Since(started)

	seed := uint64(time.Now().UnixNano())
	random := rand.New(rand.NewPCG(seed, 0))
	killed, published := 0, 0
	rounds := 40
	if testing.Short() {
		rounds = 5
	}
	count := func() (rows, sum int64) {
		answer, err := open(t, func(o *Options) { o.Folder = lake.Published() }).Query(t.Context(), "SELECT count(*), sum(v)::BIGINT, count(DISTINCT id) FROM t", nil, 1)
		if err != nil || answer.Rows[0][0] != answer.Rows[0][2] {
			t.Fatalf("seed %d: %v, %v", seed, answer, err)
		}

		return answer.Rows[0][0].(int64), answer.Rows[0][1].(int64)
	}
	hadRows, hadSum := count()
	for round := 1; round <= rounds; round++ {
		// Almost every row changes, a thousand are new, and a thousand stay behind.
		o := rows(fmt.Sprintf("run-%d", round), round*1000, round*1000+300_000, round)
		wantRows := int64(300_000 + round*1000)
		if order(t, lake, o, time.Duration(random.Int64N(int64(whole)*3/2))) == nil {
			killed++
		}
		if rows, sum := count(); rows == wantRows {
			published++
		} else if rows != hadRows || sum != hadSum {
			t.Fatalf("seed %d, round %d: half of a delivery is there: %d rows, %d", seed, round, rows, sum)
		}
		outcome := order(t, lake, o, time.Minute)
		if outcome == nil || outcome.Failure != nil || !strings.Contains(string(outcome.Answer), `"published":true`) {
			t.Fatalf("seed %d, round %d: %+v", seed, round, outcome)
		}
		// The ones from 1000*round on have the number of this round, and each thousand before
		// them the one of its own.
		wantSum := int64(300_000 * round)
		for before := range round {
			wantSum += int64(1000 * before)
		}
		if hadRows, hadSum = count(); hadRows != wantRows || hadSum != wantSum {
			t.Fatalf("seed %d, round %d: %d rows and %d, and not %d and %d", seed, round, hadRows, hadSum, wantRows, wantSum)
		}
	}
	t.Logf("%d of %d were killed, and %d had already published", killed, rounds, published)
	if !testing.Short() && (killed < rounds/4 || published == rounds) {
		t.Error("they were not killed in the middle: this proves nothing")
	}
}

func TestDeliveriesAtTheSameTimeWaitForEachOther(t *testing.T) {
	lake := lakeOf(t)
	var all sync.WaitGroup
	for i := range 6 {
		run := fmt.Sprintf("run-%d", i)
		arrive(t, lake, run, "1.json.gz", fmt.Sprintf("SELECT range AS id, 'x' AS state, NULL::DATE AS day FROM range(%d, %d)", i*1000, (i+1)*1000))
		all.Go(func() {
			outcome := order(t, lake, Order{Deliver: &Delivery{Run: run, Table: "sales", Mode: Append, Columns: sales, Files: []string{"1.json.gz"}}}, time.Minute)
			if outcome != nil && outcome.Failure != nil {
				t.Errorf("%+v", outcome.Failure)
			}
		})
	}
	all.Wait()
	shows(t, lake, "SELECT count(*), count(DISTINCT id) FROM sales", "[[6000 6000]]")
}

func size(t *testing.T, folder string) (bytes int64, files int) {
	t.Helper()
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			var info fs.FileInfo
			if info, err = entry.Info(); err == nil {
				bytes, files = bytes+info.Size(), files+1
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil // an engine is using the folder
		}

		return err
	}); err != nil {
		t.Error(err)
	}

	return bytes, files
}

// A month of updates takes the space of one table, and not of thirty.
func TestTidyKeepsTheSpaceOfWhatIsUsed(t *testing.T) {
	lake := lakeOf(t)
	columns := []Field{{"id", "BIGINT"}, {"v", "VARCHAR"}}
	send := func(run string, day int) {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", fmt.Sprintf("SELECT range AS id, md5((range + %d)::VARCHAR) AS v FROM range(%d, %d)", day*1_000_000, day*1000, day*1000+50_000))
		if _, err := deliver(t, lake, Delivery{Run: run, Table: "t", Mode: Update, Key: []string{"id"}, Columns: columns, Files: []string{"1.json.gz"}}); err != nil {
			t.Fatal(err)
		}
	}
	tidy := func() {
		t.Helper()
		writer, err := OpenWriter(t.Context(), lake, writing())
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		if err := writer.Tidy(t.Context(), Tidying{}); err != nil {
			t.Fatal(err)
		}
	}
	send("day-0", 0)
	first, _ := published(t, lake)
	// Nobody can say that a file of a store is from yesterday: TestMoving has one of nobody there.
	orphan := filepath.Join(lake.Published(), "files", "main", "t", "ducklake-orphan.parquet")
	if ofTests == nil {
		if err := os.WriteFile(orphan, []byte("half"), 0o644); err != nil {
			t.Fatal(err)
		}
		yesterday := time.Now().Add(-24 * time.Hour)
		if err := os.Chtimes(orphan, yesterday, yesterday); err != nil {
			t.Fatal(err)
		}
	}
	for day := 1; day <= 30; day++ {
		send(fmt.Sprintf("day-%d", day), day)
		if day%10 == 0 {
			tidy()
		}
	}
	last, files := published(t, lake)
	t.Logf("%d KB in the first day, %d KB in %d files after 30", first>>10, last>>10, files)
	if last > 3*first {
		t.Errorf("it grew from %d to %d bytes", first, last)
	}
	if _, err := os.Stat(orphan); err == nil {
		t.Error("the file of a process that died is still there")
	}
	shows(t, lake, "SELECT count(*), count(DISTINCT id) FROM t", "[[80000 80000]]")
}

func TestWhoReadsDoesNotSeeHalfOfADelivery(t *testing.T) {
	lake := lakeOf(t)
	send := func(i int) {
		run := fmt.Sprintf("run-%d", i)
		arrive(t, lake, run, "1.json.gz", fmt.Sprintf("SELECT range AS id, '%d' AS state, NULL::DATE AS day FROM range(20000)", i))
		if _, err := deliver(t, lake, Delivery{Run: run, Table: "sales", Mode: []Mode{Replace, Update}[i%2], Key: []string{"id"}, Columns: sales, Files: []string{"1.json.gz"}}); err != nil {
			t.Error(err)
		}
	}
	send(0)
	reader := open(t, func(o *Options) { o.Folder = lake.Published() })
	stop := make(chan struct{})
	var reading sync.WaitGroup
	read := 0
	reading.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			answer, err := reader.Query(t.Context(), "SELECT count(*), count(DISTINCT state) FROM sales", nil, 1)
			if err != nil || fmt.Sprint(answer.Rows) != "[[20000 1]]" {
				t.Errorf("got %v, %v", answer, err)

				return
			}
			read++
		}
	})
	for i := 1; i <= 8; i++ {
		send(i)
	}
	close(stop)
	reading.Wait()
	t.Logf("%d answers during 8 deliveries", read)
}

func TestDropTakesATableAway(t *testing.T) {
	lake := lakeOf(t)
	for _, table := range []string{"sales", "other", "forgotten"} {
		arrive(t, lake, table, "1.json.gz", "SELECT 1 AS id, 'x' AS state, NULL::DATE AS day")
		if _, err := deliver(t, lake, Delivery{Run: table, Table: table, Mode: Append, Columns: sales, Files: []string{"1.json.gz"}}); err != nil {
			t.Fatal(err)
		}
	}
	if outcome := Carry(t.Context(), lake, writing(), Order{Drop: "sales"}); outcome.Failure != nil {
		t.Fatalf("%+v", outcome.Failure)
	}
	tidy := func(tables ...string) *Failure {
		return Carry(t.Context(), lake, writing(), Order{Tidy: &Tidying{Versions: time.Hour, Grace: time.Hour, Tables: tables}}).Failure
	}
	if failure := tidy("other"); failure != nil {
		t.Fatalf("%+v", failure)
	}
	shows(t, lake, "SELECT count(*) FROM forgotten", "[[1]]") // it came after the list, for all that is known
	writer, err := OpenWriter(t.Context(), lake, writing())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.run(t.Context(), "UPDATE lake.mad.deliveries SET delivered_at = delivered_at - INTERVAL 2 DAY"), writer.Close()); err != nil {
		t.Fatal(err)
	}
	if failure := tidy(); failure != nil {
		t.Errorf("without a list: %+v", failure)
	}
	if failure := Carry(t.Context(), lake, writing(), Order{Tidy: &Tidying{Tables: []string{}}}).Failure; failure == nil || failure.Code != "refused" {
		t.Errorf("an empty list gave %+v", failure)
	}
	shows(t, lake, "SELECT count(*) FROM forgotten", "[[1]]")
	if failure := tidy("other"); failure != nil {
		t.Fatalf("%+v", failure)
	}
	shows(t, lake, "SELECT count(*) FROM other", "[[1]]")
	for _, gone := range []string{"sales", "forgotten"} {
		if _, err := open(t, func(o *Options) { o.Folder = lake.Published() }).Query(t.Context(), "SELECT * FROM "+gone, nil, 1); err == nil {
			t.Errorf("the table %s is still there", gone)
		}
	}
	if outcome := Carry(t.Context(), lake, writing(), Order{Clear: true}); outcome.Failure != nil {
		t.Fatalf("%+v", outcome.Failure)
	}
	if _, err := open(t, func(o *Options) { o.Folder = lake.Published() }).Query(t.Context(), "SELECT * FROM other", nil, 1); err == nil {
		t.Error("there is still a table after all of them went away")
	}
}

func TestTheKeysThatTheTableDoesNotHaveAreTold(t *testing.T) {
	lake := lakeOf(t)
	columns := []Field{{"Id", "DECIMAL(20,0)"}, {"kind", "VARCHAR"}, {"v", "VARCHAR"}}
	key := []string{"kind", "Id"}
	send := func(d Delivery, rows string) *Receipt {
		t.Helper()
		d.Table, d.Key, d.Files = "t", key, []string{"1.json.gz"}
		arrive(t, lake, d.Run, "1.json.gz", "SELECT * FROM (VALUES "+rows+`) v("Id", kind, v)`)
		receipt, err := deliver(t, lake, d)
		if err != nil {
			t.Fatal(err)
		}

		return receipt
	}
	send(Delivery{Run: "all", Mode: Replace, Columns: columns}, "('1', 'a', 'x'), ('2', 'a', 'y')")
	for range 2 {
		receipt := send(Delivery{Run: "keys", Mode: Keep, Columns: columns[:2], Missing: "rows"}, "('1', 'a', ''), ('1', 'b', ''), ('18446744073709551615', 'a', '')")
		if receipt.Missing != 2 || receipt.Removed != 1 {
			t.Errorf("%+v", receipt)
		}
	}
	file, err := os.Open(filepath.Join(lake.Arrivals("rows"), MissingFile))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	plain, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(plain)
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	slices.Sort(lines)
	if want := []string{`{"kind":"a","Id":"18446744073709551615"}`, `{"kind":"b","Id":"1"}`}; err != nil || !slices.Equal(lines, want) {
		t.Errorf("the keys are %q (%v)", lines, err)
	}
	if _, err := deliver(t, lake, Delivery{Run: "x", Table: "t", Mode: Update, Key: key, Columns: columns, Missing: "rows"}); err == nil {
		t.Error("only a delivery of keys knows which ones are missing")
	}
}

func TestArrivalsThatNobodyAsksForAreDeleted(t *testing.T) {
	lake := lakeOf(t)
	for run, age := range map[string]time.Duration{"old": 48 * time.Hour, "new": 0} {
		arrive(t, lake, run, "1.json.gz", "SELECT 1 AS id")
		then := time.Now().Add(-age)
		if err := os.Chtimes(lake.Arrivals(run), then, then); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		arrivals time.Duration
		old      bool
	}{{0, true}, {24 * time.Hour, false}} {
		if outcome := Carry(t.Context(), lake, writing(), Order{Tidy: &Tidying{Arrivals: c.arrivals}}); outcome.Failure != nil {
			t.Fatalf("%+v", outcome.Failure)
		}
		if _, err := os.Stat(lake.Arrivals("old")); (err == nil) != c.old {
			t.Errorf("after %v: %v", c.arrivals, err)
		}
		if _, err := os.Stat(lake.Arrivals("new")); err != nil {
			t.Error(err)
		}
	}
}

// TestLarge has as many rows as MD_LAKE_ROWS says, and tells what they cost.
func TestLarge(t *testing.T) {
	total, _ := strconv.Atoi(os.Getenv("MD_LAKE_ROWS"))
	if total == 0 {
		t.Skip("MD_LAKE_ROWS is how many rows")
	}
	const part = 1_000_000
	lake := lakeOf(t)
	send := func(run string, from, to int, mode Mode) {
		t.Helper()
		o := Order{Deliver: &Delivery{Run: run, Table: "sales", Mode: mode, Key: []string{"id"}, Newest: "sold_at", Columns: []Field{
			{"id", "BIGINT"}, {"customer", "BIGINT"}, {"state", "VARCHAR"}, {"email", "VARCHAR"}, {"total", "DECIMAL(12,2)"}, {"sold_at", "TIMESTAMP"},
		}, Checks: []Check{{ID: "u", Kind: "unique", Columns: []string{"id"}, Holds: true}}}}
		for start := from; start < to; start += part {
			file := fmt.Sprintf("%06d.json.gz", start/part)
			arrive(t, lake, run, file, fmt.Sprintf(`SELECT range AS id, hash(range) %% 500000 AS customer, ['SP', 'RS', 'MG', 'BA', 'PR', 'SC', 'RJ'][1 + range %% 7] AS state,
				'customer' || range %% 500000 || '@example.com' AS email, (range %% 100000) / 100.0 AS total, TIMESTAMP '2020-01-01' + INTERVAL (range * 3) SECOND AS sold_at
				FROM range(%d, %d)`, start, min(start+part, to)))
			o.Deliver.Files = append(o.Deliver.Files, file)
		}
		arrived, _ := size(t, lake.Arrivals(run))
		body, _ := json.Marshal(o)
		command := exec.Command(os.Getenv("MD_LAKE_COMMAND"), "write", "-folder", lake.Folder, "-extensions", os.Getenv("MD_LAKE_EXTENSIONS"), "-temporary", t.TempDir(), "-disk", "512MB")
		command.Env, command.Stdin = aroundIt(), bytes.NewReader(body)
		started := time.Now()
		out, err := command.Output()
		if err != nil || !strings.Contains(string(out), `"published":true`) {
			t.Fatalf("%s (%v)", out, err)
		}
		peak := command.ProcessState.SysUsage().(*syscall.Rusage).Maxrss / 1024
		t.Logf("%s %d rows, %d MB that arrived: %v, with %d MB of memory", mode, to-from, arrived>>20, time.Since(started).Round(time.Millisecond), peak)
		if peak > 1536 {
			t.Errorf("the writer had %d MB", peak)
		}
	}
	send("all", 0, total, Replace)
	send("some", total-part/2, total+part/2, Update)
	bytes, files := published(t, lake)
	t.Logf("%d MB in %d files", bytes>>20, files)

	// What each engine has when nobody chose.
	temporary := t.TempDir()
	p := start(t, lake.Published(), "-disk", "2GiB", "-temporary", temporary)
	const byMonth = "SELECT state, date_trunc('month', sold_at) AS month, sum(total) FROM sales GROUP BY ALL"
	for _, statement := range []string{
		"SELECT count(*) FROM sales",
		byMonth,
		"SELECT customer, count(DISTINCT state), sum(total) FROM sales GROUP BY 1 ORDER BY 3 DESC LIMIT 10",
		"SELECT * FROM sales WHERE id = 1234567",
	} {
		stop, most := make(chan struct{}), make(chan int64)
		go func() {
			var peak int64
			for {
				select {
				case <-stop:
					most <- peak

					return
				case <-time.After(20 * time.Millisecond):
					bytes, _ := size(t, temporary)
					peak = max(peak, bytes)
				}
			}
		}()
		times := make([]time.Duration, 5)
		for i := range times {
			from := time.Now()
			if status, body, err := p.ask(statement); err != nil || status != 200 {
				t.Error(status, body, err)
			}
			times[i] = time.Since(from)
		}
		close(stop)
		t.Logf("median %v, with %d MB of temporary disk: %s", median(times), <-most>>20, statement)
	}
	t.Logf("the reader had %d MB", p.peak())
	together(t, p, byMonth)
}

// Nobody but the rows says whether a key that a person chose is one.
func TestAStrictKeyIsProved(t *testing.T) {
	lake := lakeOf(t)
	columns := []Field{{"id", "BIGINT"}, {"at", "TIMESTAMP"}}
	runs := 0
	send := func(d Delivery, rows string) (*Receipt, error) {
		runs++
		d.Run, d.Table, d.Key, d.Columns, d.Files, d.Strict = strconv.Itoa(runs), "t", []string{"id"}, columns, []string{"1.json.gz"}, true
		arrive(t, lake, d.Run, d.Files[0], "SELECT * FROM (VALUES "+rows+") t (id, \"at\")")

		return deliver(t, lake, d)
	}
	if _, err := send(Delivery{Mode: Replace}, "(1, '2026-01-01'), (2, '2026-01-02')"); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []string{"(3, '2026-01-01'), (3, '2026-01-02')", "(3, '2026-01-01'), (NULL, '2026-01-02')"} {
		if receipt, err := send(Delivery{Mode: Replace}, rows); !errors.Is(err, ErrRepeated) {
			t.Errorf("%s: %+v, %v", rows, receipt, err)
		}
	}
	shows(t, lake, "SELECT id FROM t ORDER BY id", "[[1] [2]]")

	// 3 was written after the last copy, and 4 and 5 should have been in it.
	receipt, err := send(Delivery{Mode: Keep, Newest: "at", Missing: "rows"}, "(1, '2026-01-01'), (3, '2026-01-03'), (4, '2026-01-01'), (5, NULL)")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Missing != 2 || receipt.Removed != 1 {
		t.Errorf("got %+v", receipt)
	}
}
