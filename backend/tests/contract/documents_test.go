package contract

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"app/engine/ordered"
)

// The documents that PHP wrote have older forms: a layout was a bare list of items, "="
// was also called "eq", and an object with nothing in it was written as []. Go takes only
// the forms of today, so a case is told in those.

var documents = map[string][]string{
	"dashboards":         {"layout_json", "filters_json"},
	"dashboard_versions": {"snapshot"},
	"widgets":            {"spec"},

	"solution_installations": {"resources"},
	"onboarding_states":      {"steps"},
}

// What an installation remembers of a resource is a hash, of other things than in PHP.
var remembered = regexp.MustCompile(`(?:\\"inputHash\\":\\"[0-9a-f]{40}\\",)?\\"(?:stateHash|state)\\":\\"[0-9a-f]{40}\\"`)

// At any depth of JSON inside of JSON.
var equals = regexp.MustCompile(`("op\\*":\s*\\*")eq(\\*")`)

func modernOperators(text []byte) []byte { return equals.ReplaceAll(text, []byte("${1}=${2}")) }

// modern rewrites the documents of a row, with the encoder given.
func modern(t *testing.T, table string, row any, encode func(any) ([]byte, error)) {
	t.Helper()
	object, ok := row.(*ordered.Map)
	if !ok {
		return
	}
	for _, column := range documents[table] {
		stored, _ := object.Get(column)
		text, isText := stored.(string)
		if !isText {
			continue
		}
		document, err := ordered.Decode([]byte(text))
		if err != nil {
			t.Fatalf("%s.%s: %v", table, column, err)
		}
		if snapshot, ok := document.(*ordered.Map); ok && column == "snapshot" {
			arrange(snapshot, "layout")
			for _, part := range []string{"widgets", "datasets", "dataSources"} {
				if value, _ := snapshot.Get(part); !isObject(value) {
					snapshot.Set(part, &ordered.Map{})
				}
			}
		}
		if none, isList := document.([]any); isList && len(none) == 0 && column == "steps" {
			document = &ordered.Map{}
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

var escaped = regexp.MustCompile(`\\\\u00[0-9a-f]{2}`)

var authored = regexp.MustCompile(`"created_by":\s*(\d+)`)

// sampled says who made the example, which PHP forgot, and writes its accents as they are.
func (c *recorded) sampled(verb, table, row string) string {
	if verb != "added" || !strings.HasSuffix(c.Route, "/sample-data") && !strings.Contains(c.Route, "/demo/") {
		return row
	}
	author := "0" // the last one, because another example may go away at the same time
	for _, found := range authored.FindAllStringSubmatch(string(c.Changes), -1) {
		author = max(author, found[1])
	}
	switch table {
	case "data_sources":
		return strings.Replace(row, `"created_by":null`, `"created_by":`+author, 1)
	case "query_runs":
		row = strings.Replace(row, `"source":"business_sample"`, `"source":"introspect"`, 1)

		return strings.Replace(row, `"user_id":null`, `"user_id":`+author, 1)
	case "datasets":
		return escaped.ReplaceAllStringFunc(row, func(letter string) string {
			code, _ := strconv.ParseUint(letter[len(letter)-4:], 16, 16)

			return string(rune(code))
		})
	}

	return row
}

// inOrder puts what was published in the order of its names. It has the order of the ulids,
// and the ones made in the same millisecond are in any order.
func inOrder(row string) string {
	decoded, err := ordered.Decode([]byte(row))
	version, _ := decoded.(*ordered.Map)
	if err != nil || version == nil {
		return row
	}
	text, _ := version.Get("snapshot")
	written, _ := text.(string)
	document, err := ordered.Decode([]byte(written))
	snapshot, _ := document.(*ordered.Map)
	if err != nil || snapshot == nil {
		return row
	}
	for _, part := range []string{"widgets", "datasets"} {
		value, _ := snapshot.Get(part)
		found, ok := value.(*ordered.Map)
		if !ok {
			continue
		}
		name := func(ulid string) string {
			one, _ := found.Get(ulid)
			object, _ := one.(*ordered.Map)
			if object == nil {
				return ""
			}
			name, _ := object.Get("name")

			return fmt.Sprint(name)
		}
		var ulids []string
		for ulid := range found.All() {
			ulids = append(ulids, ulid)
		}
		slices.SortStableFunc(ulids, func(a, b string) int { return cmp.Compare(name(a), name(b)) })
		arranged := &ordered.Map{}
		for _, ulid := range ulids {
			one, _ := found.Get(ulid)
			arranged.Set(ulid, one)
		}
		snapshot.Set(part, arranged)
	}
	sorted, err := json.Marshal(snapshot)
	if err != nil {
		return row
	}
	version.Set("snapshot", string(sorted))
	if sorted, err = json.Marshal(version); err != nil {
		return row
	}

	return string(sorted)
}

// fullPivot writes the short forms of a pivot in full, in a row that PHP stored.
func fullPivot(t *testing.T, row any) {
	t.Helper()
	of, _ := row.(*ordered.Map)
	stored, _ := of.Get("spec")
	text, _ := stored.(string)
	spec, err := ordered.Decode([]byte(text))
	object, _ := spec.(*ordered.Map)
	if err != nil || object == nil {
		return
	}
	pivot, _ := object.Get("pivot")
	if !isObject(pivot) {
		return
	}
	for part, name := range map[string]string{"rows": "field", "cols": "field", "values": "metric"} {
		written, _ := pivot.(*ordered.Map).Get(part)
		items, _ := written.([]any)
		for i, item := range items {
			if _, short := item.(string); short {
				full := &ordered.Map{}
				full.Set(name, item)
				items[i] = full
			}
		}
	}
	sorted := &ordered.Map{}
	sorted.Set("display", &ordered.Map{})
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
func arrange(object *ordered.Map, field string) {
	if value, sent := object.Get(field); sent {
		object.Set(field, layout(value))
	}
}

func layout(value any) any {
	if _, isList := value.([]any); !isList {
		return value
	}
	object := &ordered.Map{}
	object.Set("tabs", []any{})
	object.Set("items", value)

	return object
}

func isObject(value any) bool {
	_, ok := value.(*ordered.Map)

	return ok
}

func plain(value any) ([]byte, error) { return json.Marshal(value) }
