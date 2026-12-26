package contract

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"app/engine/ordered"
	"app/engine/reference"
)

// The product goes on without PHP, so what it did not have is not a difference: an answer may
// have one more field, and a table one more column. What it did have is still compared, and so
// is the shape around it. Whether somebody may see what is new is asked in tests/feature.

// familiar leaves out the fields that PHP did not give in that place. An answer without any is
// not touched.
func familiar(want, got string) (string, string) {
	wants, gots := strings.Split(want, "\n"), strings.Split(got, "\n") // a stream has an event in each line
	if want == got || len(wants) != len(gots) {
		return want, got
	}
	for i := range gots {
		var before, after any
		if json.Unmarshal([]byte(wants[i]), &before) != nil || json.Unmarshal([]byte(gots[i]), &after) != nil {
			continue
		}
		left, hasMore := known(before, after)
		if !hasMore {
			continue
		}
		was, errWas := json.Marshal(before, json.Deterministic(true))
		is, errIs := json.Marshal(left, json.Deterministic(true))
		if errWas == nil && errIs == nil {
			wants[i], gots[i] = string(was), string(is)
		}
	}

	return strings.Join(wants, "\n"), strings.Join(gots, "\n")
}

func known(before, after any) (left any, hasMore bool) {
	switch after := after.(type) {
	case map[string]any:
		before, ok := before.(map[string]any)
		if !ok {
			return after, false
		}
		kept := map[string]any{}
		for name, value := range after {
			was, ok := before[name]
			if !ok {
				hasMore = true

				continue
			}
			value, more := known(was, value)
			kept[name], hasMore = value, hasMore || more
		}

		return kept, hasMore
	case []any:
		before, ok := before.([]any)
		if !ok || len(before) != len(after) {
			return after, false
		}
		kept := make([]any, len(after))
		for i := range after {
			value, more := known(before[i], after[i])
			kept[i], hasMore = value, hasMore || more
		}

		return kept, hasMore
	}

	return after, false
}

var recording struct {
	once    sync.Once
	columns map[[2]string]bool
	err     error
}

// isMore tells whether no row of the recording has the column, by its name of today.
func isMore(t *testing.T, c column) bool {
	t.Helper()
	recording.once.Do(func() { recording.columns, recording.err = columnsOf(reference.Dir(t)) })
	if recording.err != nil {
		t.Fatal(recording.err)
	}

	return !recording.columns[[2]string{c.Table, c.Name}]
}

func columnsOf(dir string) (map[[2]string]bool, error) {
	found := map[[2]string]bool{}
	see := func(table string, rows any) {
		for _, row := range ordered.Entries(rows) {
			for name := range ordered.Entries(row) {
				found[[2]string{table, renamedTo(table, name)}] = true
			}
		}
	}
	err := filepath.WalkDir(filepath.Join(dir, "cases"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var c struct {
			Before  jsontext.Value `json:"before"`
			Changes jsontext.Value `json:"changes"`
		}
		if err := json.Unmarshal(data, &c, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)); err != nil {
			return err
		}
		tables, err := ordered.Decode(c.Before)
		if err != nil {
			return err
		}
		for table, rows := range ordered.Entries(tables) {
			see(table, rows)
		}
		if tables, err = ordered.Decode(c.Changes); err != nil {
			return err
		}
		for table, change := range ordered.Entries(tables) {
			for _, rows := range ordered.Entries(change) {
				see(table, rows)
			}
		}

		return nil
	})

	return found, err
}

func TestOnlyWhatIsNewIsLeftOut(t *testing.T) {
	for _, one := range []struct{ name, before, after, want, got string }{
		{"a field", `{"a":1}`, `{"a":1,"b":2}`, `{"a":1}`, `{"a":1}`},
		{"deep inside", `{"a":[{"b":{}}]}`, `{"a":[{"b":{"c":3},"d":4}]}`, `{"a":[{"b":{}}]}`, `{"a":[{"b":{}}]}`},
		{"in one event", "{\"a\":1}\n{\"b\":2}", "{\"a\":1}\n{\"b\":2,\"c\":3}", "{\"a\":1}\n{\"b\":2}", "{\"a\":1}\n{\"b\":2}"},
		{"another value", `{"a":1}`, `{"a":2,"b":2}`, `{"a":1}`, `{"a":2}`},
		{"a field less", `{"a":1,"b":2}`, `{"a":1,"c":3}`, `{"a":1,"b":2}`, `{"a":1}`},
		{"one more row", `{"a":[1]}`, `{"a":[1,2]}`, `{"a":[1]}`, `{"a":[1,2]}`},
		{"a list that has names now", `{"a":[]}`, `{"a":{"b":1}}`, `{"a":[]}`, `{"a":{"b":1}}`},
		{"not JSON", "a,b\n1,2", "a,b,c\n1,2,3", "a,b\n1,2", "a,b,c\n1,2,3"},
	} {
		t.Run(one.name, func(t *testing.T) {
			if want, got := familiar(one.before, one.after); want != one.want || got != one.got {
				t.Errorf("%s and %s", want, got)
			}
		})
	}
	for name, isNew := range map[string]bool{"spec_hash": false, "deleted_by": false, "owner_id": true} {
		if isMore(t, column{Table: "widgets", Name: name}) != isNew {
			t.Errorf("widgets.%s is new: %t", name, !isNew)
		}
	}
}
