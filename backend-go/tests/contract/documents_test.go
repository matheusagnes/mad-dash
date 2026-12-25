package contract

import (
	"encoding/json/v2"
	"regexp"
	"testing"

	"app/engine/phpjson"
)

// The documents that PHP wrote have older forms: a layout was a bare list of items, "="
// was also called "eq", and an object with nothing in it was written as []. Go takes only
// the forms of today, so a case is told in those.

var documents = map[string][]string{
	"dashboards":         {"layout_json", "filters_json"},
	"dashboard_versions": {"snapshot"},
	"widgets":            {"spec"},

	"solution_installations": {"resources"},
}

// What an installation remembers of a resource is a hash, of other things than in PHP.
var remembered = regexp.MustCompile(`(?:\\"inputHash\\":\\"[0-9a-f]{40}\\",)?\\"(?:stateHash|state)\\":\\"[0-9a-f]{40}\\"`)

// At any depth of JSON inside of JSON.
var equals = regexp.MustCompile(`("op\\*":\s*\\*")eq(\\*")`)

func modernOperators(text []byte) []byte { return equals.ReplaceAll(text, []byte("${1}=${2}")) }

// modern rewrites the documents of a row, with the encoder given.
func modern(t *testing.T, table string, row any, encode func(any) ([]byte, error)) {
	t.Helper()
	object, ok := row.(*phpjson.Map)
	if !ok {
		return
	}
	for _, column := range documents[table] {
		stored, _ := object.Get(column)
		text, isText := stored.(string)
		if !isText {
			continue
		}
		document, err := phpjson.Decode([]byte(text))
		if err != nil {
			t.Fatalf("%s.%s: %v", table, column, err)
		}
		if snapshot, ok := document.(*phpjson.Map); ok && column == "snapshot" {
			arrange(snapshot, "layout")
			for _, part := range []string{"widgets", "datasets", "dataSources"} {
				if value, _ := snapshot.Get(part); !isObject(value) {
					snapshot.Set(part, &phpjson.Map{})
				}
			}
		}
		if column == "layout_json" {
			document = layout(document)
		}
		written, err := encode(document)
		if err != nil {
			t.Fatal(err)
		}
		object.Set(column, string(written))
	}
}

// fullPivot writes the short forms of a pivot in full, in a row that PHP stored.
func fullPivot(t *testing.T, row any) {
	t.Helper()
	of, _ := row.(*phpjson.Map)
	stored, _ := of.Get("spec")
	text, _ := stored.(string)
	spec, err := phpjson.Decode([]byte(text))
	object, _ := spec.(*phpjson.Map)
	if err != nil || object == nil {
		return
	}
	pivot, _ := object.Get("pivot")
	if !isObject(pivot) {
		return
	}
	for part, name := range map[string]string{"rows": "field", "cols": "field", "values": "metric"} {
		written, _ := pivot.(*phpjson.Map).Get(part)
		items, _ := written.([]any)
		for i, item := range items {
			if _, short := item.(string); short {
				full := &phpjson.Map{}
				full.Set(name, item)
				items[i] = full
			}
		}
	}
	sorted := &phpjson.Map{}
	sorted.Set("display", &phpjson.Map{})
	for name, value := range object.All() {
		sorted.Set(name, value)
	}
	written, err := json.Marshal(sorted)
	if err != nil {
		t.Fatal(err)
	}
	of.Set("spec", string(written))
}

// arrange gives the layout in a field of an object the form of today.
func arrange(object *phpjson.Map, field string) {
	if value, sent := object.Get(field); sent {
		object.Set(field, layout(value))
	}
}

func layout(value any) any {
	if _, isList := value.([]any); !isList {
		return value
	}
	object := &phpjson.Map{}
	object.Set("tabs", []any{})
	object.Set("items", value)

	return object
}

func isObject(value any) bool {
	_, ok := value.(*phpjson.Map)

	return ok
}

func plain(value any) ([]byte, error) { return json.Marshal(value) }
