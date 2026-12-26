package engine

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const person = "ana.aaaa@example.com"

// registry is a lake where one person is in two tables, in the versions from before and in the
// rows that a delivery took away. Her name is the first one of the alphabet.
func registry(t *testing.T) Lake {
	t.Helper()
	lake := lakeOf(t)
	people := []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}
	const everybody = "SELECT range AS id, 'Person ' || range AS name, 'p' || range || '@example.com' AS email FROM range(5000)"
	send := func(run, table string, mode Mode, columns []Field, query string) {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", query)
		if _, err := deliver(t, lake, Delivery{Run: run, Table: table, Mode: mode, Key: []string{"id"}, Columns: columns, Files: []string{"1.json.gz"}}); err != nil {
			t.Fatal(err)
		}
	}
	send("one", "people", Replace, people, everybody+" UNION ALL SELECT 7000, 'Aaaa Zeroth', 'Ana.AAAA@example.com '")
	send("two", "people", Update, people, "SELECT 7000 AS id, 'Aaaa Zeroth' AS name, '"+person+"' AS email UNION ALL SELECT 7001, 'Aaaa Zeroth', '"+person+"'")
	send("three", "people", Update, people, "SELECT 1 AS id, 'Person one' AS name, 'one@example.com' AS email")
	notes := []Field{{"id", "BIGINT"}, {"person", "BIGINT"}, {"note", "VARCHAR"}}
	send("four", "notes", Replace, notes, "SELECT 1 AS id, 7000 AS person, 'call "+person+" on Monday' AS note UNION ALL SELECT 2, 7001, 'paid' UNION ALL SELECT 3, 1, 'fine'")

	return lake
}

// remains are the files of a lake that have a text, in their rows or in their bytes. It does not ask
// the catalog which files there are.
func remains(t *testing.T, lake Lake, text string) []string {
	t.Helper()
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var found []string
	err = filepath.WalkDir(lake.Folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		has, err := inside(path, strings.ToLower(text))
		if err != nil {
			return err
		}
		if filepath.Ext(path) == ".parquet" && !has {
			rows := 0
			if err := db.QueryRow("SELECT count(*) FROM read_parquet("+quoted(path)+") AS r WHERE contains(lower(r::VARCHAR), lower($1))", text).Scan(&rows); err != nil {
				return err
			}
			has = rows > 0
		}
		if has {
			found = append(found, path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return append(found, remainsInStore(t, lake, text)...)
}

func TestAPersonIsErasedFromEveryFile(t *testing.T) {
	lake := registry(t)
	signs := []Sign{{"people", "Email", " " + strings.ToUpper(person)}, {"notes", "person", "7000"}, {"notes", "person", "7001"}}
	reader := open(t, func(o *Options) { o.Folder = lake.Published() })
	for _, text := range []string{person, "Aaaa Zeroth"} {
		if len(remains(t, lake, text)) < 2 {
			t.Fatalf("%q is not where it should be before, so this test proves nothing", text)
		}
	}

	ask := func(o Order) *Erased {
		t.Helper()
		outcome := Carry(t.Context(), lake, writing(), o)
		if outcome.Failure != nil {
			t.Fatalf("%+v", outcome.Failure)
		}
		found := new(Erased)
		if err := json.Unmarshal(outcome.Answer, found); err != nil {
			t.Fatal(err)
		}

		return found
	}
	if found := ask(Order{Look: &Erasure{Signs: signs}}); fmt.Sprint(*found) != "{[2 1 1] [{notes note 1}] map[]}" {
		t.Errorf("she is in %+v", *found)
	}
	shows(t, lake, "SELECT count(*) FROM people", "[[5002]]")
	if found := ask(Order{Erase: &Erasure{Signs: signs}}); fmt.Sprint(*found) != "{[2 1 1] [] map[notes:1 people:5000]}" {
		t.Errorf("it erased %+v", *found)
	}

	for _, text := range []string{person, "Aaaa Zeroth"} {
		if left := remains(t, lake, text); len(left) > 0 {
			t.Errorf("%q is still in %v", text, left)
		}
	}
	const everybody = "SELECT count(*), count(DISTINCT id), min(name) FROM people"
	shows(t, lake, everybody, "[[5000 5000 Person 0]]")
	shows(t, lake, "SELECT id, note FROM notes", "[[3 fine]]")
	if answer, err := reader.Query(t.Context(), everybody, nil, 1); err != nil || fmt.Sprint(answer.Rows) != "[[5000 5000 Person 0]]" {
		t.Errorf("whoever was reading got %v, %v", answer, err)
	}

	// Asking again is how a server that stopped goes on.
	if found := ask(Order{Erase: &Erasure{Signs: signs}}); fmt.Sprint(found.Rows) != "[0 0 0]" {
		t.Errorf("the second time it erased %v", found.Rows)
	}
	arrive(t, lake, "later", "1.json.gz", "SELECT 9000 AS id, 'Late' AS name, 'late@example.com' AS email")
	if _, err := deliver(t, lake, Delivery{Run: "later", Table: "people", Mode: Update, Key: []string{"id"}, Columns: []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}, Files: []string{"1.json.gz"}}); err != nil {
		t.Errorf("nothing can be delivered after it: %v", err)
	}
	shows(t, lake, "SELECT count(*) FROM people", "[[5001]]")
}

// What an older version still had is erased too, by whoever asks for a person that no table has.
func TestAPersonWhoWasAlreadyTakenAwayIsErasedToo(t *testing.T) {
	lake := registry(t)
	arrive(t, lake, "keys", "1.json.gz", "SELECT range AS id FROM range(5000)")
	if _, err := deliver(t, lake, Delivery{Run: "keys", Table: "people", Mode: Keep, Key: []string{"id"}, Columns: []Field{{"id", "BIGINT"}}, Files: []string{"1.json.gz"}}); err != nil {
		t.Fatal(err)
	}
	if len(remains(t, lake, "Aaaa Zeroth")) == 0 {
		t.Fatal("taking the row away was enough, so this test proves nothing")
	}
	outcome := Carry(t.Context(), lake, writing(), Order{Erase: &Erasure{Signs: []Sign{{"people", "email", person}}}})
	if outcome.Failure != nil {
		t.Fatalf("%+v", outcome.Failure)
	}
	if left := remains(t, lake, "Aaaa Zeroth"); len(left) > 0 {
		t.Errorf("she is still in %v", left)
	}
}

func TestErasingFailsWhenSomethingWasLeft(t *testing.T) {
	lake := registry(t)
	writer, err := OpenWriter(t.Context(), lake, writing())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	// The versions from before still have her, because nothing but looking is done here.
	asked := Erasure{Signs: []Sign{{"people", "email", person}}}
	if err := writer.prove(t.Context(), asked); !errors.Is(err, ErrLeft) {
		t.Errorf("rows that are there gave %v", err)
	}
	if err := writer.run(t.Context(), "DELETE FROM lake.main.people WHERE id >= 7000"); err != nil {
		t.Fatal(err)
	}
	if err := writer.compact(t.Context(), asked); !errors.Is(err, ErrLeft) {
		t.Errorf("a catalog that has her gave %v", err)
	}
}

func TestOnlyWhatIsPublishedCanBeErased(t *testing.T) {
	lake := registry(t)
	for name, signs := range map[string][]Sign{
		"nobody":          nil,
		"no value":        {{"people", "email", "  "}},
		"another table":   {{"deliveries", "run", "one"}},
		"no such column":  {{"people", "phone", "1"}},
		"a statement":     {{"people", `email" IS NOT NULL OR "email`, "x"}},
		"another catalog": {{"mad.deliveries", "run", "one"}},
	} {
		for what, o := range map[string]Order{"look": {Look: &Erasure{Signs: signs}}, "erase": {Erase: &Erasure{Signs: signs}}} {
			if failure := Carry(t.Context(), lake, writing(), o).Failure; failure == nil || failure.Code != "refused" {
				t.Errorf("to %s %s gave %+v", what, name, failure)
			}
		}
	}
	injected := Order{Erase: &Erasure{Signs: []Sign{{"people", "email", "x' OR 'a' = 'a"}}}}
	if failure := Carry(t.Context(), lake, writing(), injected).Failure; failure != nil {
		t.Errorf("%+v", failure)
	}
	shows(t, lake, "SELECT count(*) FROM people", "[[5002]]")
}

// Killed anywhere, asking again finishes it and nobody else loses a row.
func TestKillingTheOneWhoErases(t *testing.T) {
	lake := registry(t)
	o := Order{Erase: &Erasure{Signs: []Sign{{"people", "email", person}, {"notes", "person", "7000"}}}}
	for alive := 20 * time.Millisecond; ; alive += 40 * time.Millisecond {
		if outcome := order(t, lake, o, alive); outcome != nil {
			if outcome.Failure != nil {
				t.Fatalf("%+v", outcome.Failure)
			}

			break
		}
		if alive > time.Minute {
			t.Fatal("it never ends")
		}
	}
	if left := remains(t, lake, person); len(left) > 0 {
		t.Errorf("she is still in %v", left)
	}
	shows(t, lake, "SELECT count(*), count(DISTINCT id) FROM people", "[[5000 5000]]")
}
