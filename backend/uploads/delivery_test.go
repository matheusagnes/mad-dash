package uploads

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func give(rows ...[]any) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for _, row := range rows {
			if !yield(row, nil) {
				return
			}
		}
	}
}

var sales = []Field{{"account_id", "TEXT"}, {"date", "DATE"}, {"id", "TEXT"}, {"amount", "REAL"}}

func (f file) has(t *testing.T, query string) string {
	t.Helper()
	connection, done, err := f.open(t.Context(), "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	rows, err := connection.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		found = append(found, text)
	}

	return strings.Join(found, " ")
}

const everything = `SELECT account_id || '/' || date || '/' || id || '=' || coalesce(amount, '-') FROM ads ORDER BY 1`

func deliver(t *testing.T, f file, d Delivery, rows ...[]any) *Receipt {
	t.Helper()
	receipt, err := f.deliver(t.Context(), &d, give(rows...))
	if err != nil {
		t.Fatal(err)
	}

	return receipt
}

func TestADeliveryOnlyTouchesWhatIsOfItsOwner(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "org", "shelf.sqlite")}
	ofA, ofB := map[string]string{"account_id": "a"}, map[string]string{"account_id": "b"}
	first := Delivery{Table: "ads", Mode: WindowRows, Columns: sales, Key: []string{"account_id", "date", "id"}, Of: ofA, Period: &Period{"date", "2026-01-01", "2026-01-03"}}
	deliver(t, f, first, []any{"a", "2026-01-01", "1", 10.0}, []any{"a", "2026-01-02", "1", 20.0}, []any{"a", "2026-01-02", "1", 21.0})
	second := first
	second.Of = ofB
	deliver(t, f, second, []any{"b", "2026-01-01", "1", 5.0})
	if got := f.has(t, everything); got != "a/2026-01-01/1=10.0 a/2026-01-02/1=21.0 b/2026-01-01/1=5.0" {
		t.Error(got)
	}

	// The same again changes nothing, and a day that has less now loses the rest.
	first.Period = &Period{"date", "2026-01-02", "2026-01-04"}
	for range 2 {
		receipt := deliver(t, f, first, []any{"a", "2026-01-03", "1", 30.0})
		if receipt.Arrived != 1 || receipt.Rows != 2 || receipt.Bytes == 0 {
			t.Errorf("%+v", receipt)
		}
		if got := f.has(t, everything); got != "a/2026-01-01/1=10.0 a/2026-01-03/1=30.0 b/2026-01-01/1=5.0" {
			t.Error(got)
		}
	}
	replace := Delivery{Table: "ads", Mode: ReplaceRows, Columns: sales, Of: ofB}
	deliver(t, f, replace)
	if got := f.has(t, everything); got != "a/2026-01-01/1=10.0 a/2026-01-03/1=30.0" {
		t.Error(got)
	}
	update := Delivery{Table: "ads", Mode: UpdateRows, Columns: sales, Of: ofA, Key: []string{"account_id", "id"}}
	for range 2 {
		deliver(t, f, update, []any{"a", "2026-02-01", "1", 1.0}, []any{"a", "2026-02-02", "2", nil})
		if got := f.has(t, everything); got != "a/2026-02-01/1=1.0 a/2026-02-02/2=-" {
			t.Error(got)
		}
	}
}

func TestADeliveryThatIsWrongChangesNothing(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "shelf.sqlite")}
	good := Delivery{Table: "ads", Mode: WindowRows, Columns: sales, Of: map[string]string{"account_id": "a"}, Period: &Period{"date", "2026-01-01", "2026-01-03"}}
	deliver(t, f, good, []any{"a", "2026-01-01", "1", 10.0})
	lost := errors.New("the service went away")
	for what, one := range map[string]struct {
		change func(*Delivery)
		rows   iter.Seq2[[]any, error]
	}{
		"a row of somebody else": {nil, give([]any{"b", "2026-01-01", "1", 1.0})},
		"a row after the period": {nil, give([]any{"a", "2026-01-03", "1", 1.0})},
		"a row without a day":    {nil, give([]any{"a", nil, "1", 1.0})},
		"an error in the middle": {nil, func(yield func([]any, error) bool) {
			_ = yield([]any{"a", "2026-01-02", "1", 1.0}, nil) && yield(nil, lost)
		}},
		"nobody wants it anymore": {func(d *Delivery) { d.Still = func(context.Context) error { return lost } }, give([]any{"a", "2026-01-02", "1", 1.0})},
		"no space":                {func(d *Delivery) { d.Space = 10 }, give([]any{"a", "2026-01-02", "1", 1.0})},
		"another type of name":    {func(d *Delivery) { d.Table = "sqlite_master" }, give()},
		"a column that is SQL":    {func(d *Delivery) { d.Columns = append(slices.Clone(sales), Field{`x" TEXT); --`, "TEXT"}) }, give()},
		"a type that is SQL":      {func(d *Delivery) { d.Columns = append(slices.Clone(sales), Field{"x", "TEXT DEFAULT 1"}) }, give()},
		"an update without a key": {func(d *Delivery) { d.Mode, d.Key = UpdateRows, nil }, give()},
	} {
		d := good
		if one.change != nil {
			one.change(&d)
		}
		if _, err := f.deliver(t.Context(), &d, one.rows); err == nil {
			t.Errorf("%s went in", what)
		}
		if got := f.has(t, everything); got != "a/2026-01-01/1=10.0" {
			t.Errorf("%s: %s", what, got)
		}
	}
}

func TestATableFollowsItsColumns(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "shelf.sqlite")}
	d := Delivery{Table: "ads", Mode: ReplaceRows, Columns: sales, Of: map[string]string{"account_id": "a"}}
	deliver(t, f, d, []any{"a", "2026-01-01", "1", 10.0})
	other := d
	other.Of = map[string]string{"account_id": "b"}
	// One more, one that changed its type, and one that did not come.
	other.Columns = []Field{{"account_id", "TEXT"}, {"id", "TEXT"}, {"amount", "TEXT"}, {"email", "TEXT"}}
	deliver(t, f, other, []any{"b", "2", "many", "bia@example.com"})
	if got := f.has(t, `SELECT account_id || coalesce(date, '-') || amount || coalesce(email, '-') FROM ads ORDER BY 1`); got != "a2026-01-0110.0- b-manybia@example.com" {
		t.Error(got)
	}
	if got := f.has(t, `SELECT name || ':' || type FROM pragma_table_info('ads')`); got != "account_id:TEXT date:DATE id:TEXT amount:TEXT email:TEXT" {
		t.Error(got)
	}
}

// What a person did not want read is not left in a free page of the file either.
func TestWhatIsForgottenIsGoneFromTheDisk(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "shelf.sqlite")}
	columns := append(slices.Clone(sales), Field{"email", "TEXT"})
	a := Delivery{Table: "ads", Mode: ReplaceRows, Columns: columns, Of: map[string]string{"account_id": "a"}}
	b := a
	b.Of = map[string]string{"account_id": "b"}
	fill := func() {
		var ofA, ofB [][]any
		for i := range 500 {
			ofA = append(ofA, []any{"a", "2026-01-01", fmt.Sprint(i), 1.0, fmt.Sprintf("someone%d@a.example", i)})
			ofB = append(ofB, []any{"b", "2026-01-01", fmt.Sprint(i), 1.0, fmt.Sprintf("someone%d@b.example", i)})
		}
		deliver(t, f, a, ofA...)
		deliver(t, f, b, ofB...)
	}
	onDisk := func(text string) bool {
		for _, part := range []string{"", "-wal"} {
			if content, err := os.ReadFile(f.path + part); err == nil && bytes.Contains(content, []byte(text)) {
				return true
			}
		}

		return false
	}
	forget := func(what Forgotten) {
		t.Helper()
		if err := f.forget(t.Context(), what); err != nil {
			t.Fatal(err)
		}
	}
	fill()
	if !onDisk("@a.example") {
		t.Fatal("nothing was written")
	}
	forget(Forgotten{Table: "ads", Column: "email", Of: a.Of})
	if onDisk("@a.example") || !onDisk("@b.example") {
		t.Error("the column of one account")
	}
	forget(Forgotten{Table: "ads", Of: b.Of})
	if onDisk("@b.example") || f.has(t, "SELECT count(*) FROM ads") != "500" {
		t.Error("the rows of one account")
	}
	fill()
	forget(Forgotten{Table: "ads", Column: "email"})
	if onDisk("@a.example") || onDisk("@b.example") {
		t.Error("the column of everybody")
	}
	forget(Forgotten{Table: "ads"})
	forget(Forgotten{Table: "ads"}) // there is none any more
	if got := f.has(t, "SELECT count(*) FROM sqlite_master WHERE name = 'ads'"); got != "0" {
		t.Error(got)
	}
}

func TestTheSpaceComesBack(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "shelf.sqlite")}
	fill := func(account string) error {
		var rows [][]any
		for i := range 2000 {
			rows = append(rows, []any{account, "2026-01-01", strings.Repeat("x", 100) + fmt.Sprint(i), 1.0})
		}
		_, err := f.deliver(t.Context(), &Delivery{Table: "ads", Mode: ReplaceRows, Columns: sales, Of: map[string]string{"account_id": account}, Space: 700 << 10}, give(rows...))

		return err
	}
	if err := fill("a"); err != nil {
		t.Fatal(err)
	}
	if err := fill("b"); err != nil {
		t.Fatal(err)
	}
	if err := fill("c"); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
	if err := f.forget(t.Context(), Forgotten{Table: "ads", Of: map[string]string{"account_id": "a"}}); err != nil {
		t.Fatal(err)
	}
	if err := fill("c"); err != nil {
		t.Error("the space of the account that is gone did not come back:", err)
	}
}

func TestWhatDidNotComeAgainIsTakenAway(t *testing.T) {
	f := file{filepath.Join(t.TempDir(), "shelf.sqlite")}
	columns := append(slices.Clone(sales), Field{"read_at", "DATETIME"})
	update := Delivery{Table: "ads", Mode: UpdateRows, Columns: columns, Key: []string{"account_id", "id"}, Of: map[string]string{"account_id": "a"}}
	other := update
	other.Of = map[string]string{"account_id": "b"}
	deliver(t, f, other, []any{"b", "2026-01-01", "1", 1.0, "2026-01-01 00:00:00"})
	deliver(t, f, update, []any{"a", "2026-01-01", "1", 1.0, "2026-01-01 00:00:00"}, []any{"a", "2026-01-01", "2", 1.0, "2026-01-01 00:00:00"})
	update.Stale = &Stale{"read_at", "2026-01-08 00:00:00"}
	receipt := deliver(t, f, update, []any{"a", "2026-01-01", "2", 2.0, "2026-01-08 00:00:00"})
	if got := f.has(t, everything); got != "a/2026-01-01/2=2.0 b/2026-01-01/1=1.0" || receipt.Rows != 1 {
		t.Error(got, receipt.Rows)
	}
}
