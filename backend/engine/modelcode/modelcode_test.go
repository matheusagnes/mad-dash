package modelcode

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/reference"
	"app/engine/schedule"
	"app/engine/sqlgen"
)

//go:embed testdata
var testdata embed.FS

func example(t testing.TB, name string) string {
	t.Helper()
	text, err := testdata.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}

func read1(t testing.TB, text string) *File {
	t.Helper()
	file, err := Read("a.yaml", text)
	if err == nil {
		err = file.Check(sqlgen.SQLite)
	}
	if err != nil {
		t.Fatal(err)
	}

	return file
}

// The examples hold every key of the format.
func TestAFileIsWrittenAsItWasRead(t *testing.T) {
	for _, name := range []string{"sales.yaml", "paid-orders.yaml"} {
		text := example(t, name)
		file := read1(t, text)
		got, err := file.Write(topComments(text))
		if err != nil {
			t.Fatal(err)
		}
		if got != text {
			t.Errorf("%s changed:\n%s", name, got)
		}
	}
}

func TestNothingIsLost(t *testing.T) {
	for _, value := range []any{
		"", " ", " x ", "yes", "on", "null", "~", "true", "12", "1.5", "0x1F", "0o17", "017", "1_000", "1e3", ".inf", "2025-01-31", "12:30:00", "=", "<<",
		"- a", "a: b", "a #b", "# a", "'", `"`, `\n`, "&a", "*a", "!a", "%a", "@a", "`a", "[a]", "{a}", "|", ">", "?", ":", "---", "...",
		"a\nb", "a\n", "\na", "\n", "a\n\n", " a\n  b", "a \nb", "a\n# b", "a\r\nb", "\ta\nb", "a\tb", "\x00", "\x7f", "\u0085", "\u2028", "\ufeff", "ação ☕ 🍵",
		strings.Repeat("a b ", 60), int64(0), int64(-3), 1.0, 0.1, 1e25, -2.5e-9, false, true, []any{"a", int64(1), 2.0, "3", "x\ny"},
	} {
		file := read1(t, example(t, "sales.yaml"))
		file.Definition.Metrics[1].Filter = []model.Filter{{Field: "status", Op: "=", Value: value}}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			file.Name, file.Definition.Fields[0].Label = text, text
		}
		text, err := file.Write(fileHeader)
		if err != nil {
			t.Fatalf("%#v: %v", value, err)
		}
		again, err := Read("a.yaml", text)
		if err != nil {
			t.Fatalf("%#v: %v\n%s", value, err, text)
		}
		if !reflect.DeepEqual(file, again) {
			t.Errorf("%#v came back as %#v\n%s", value, again.Definition.Metrics[1].Filter[0].Value, text)
		}
	}
}

func TestTheParametersOfSQLAreWrittenAsTheyWereRead(t *testing.T) {
	const written = `version: 1
model: visits
name: Visits
source: site
status: active
base: sql
sql: SELECT * FROM visits WHERE :day [[AND state IN (:states)]]
params:
  - name: day
    type: date_range
    column: at
    time: true
  - name: states
    type: string
    default:
      - SP
      - "a, b"
    multiple: true
fields:
  - name: state
    label: State
    type: string
    column: state
`
	file := read1(t, written)
	day, states := file.Definition.Params[0], file.Definition.Params[1]
	if day.Column != "at" || !day.Time || !states.Multiple || !reflect.DeepEqual(states.Default, []any{"SP", "a, b"}) {
		t.Errorf("got %+v", file.Definition.Params)
	}
	text, err := file.Write(fileHeader)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Read("a.yaml", text); err != nil || !reflect.DeepEqual(file, again) {
		t.Errorf("%v\n%s", err, text)
	}
}

func TestSchedulesAreWrittenAsTheyWereRead(t *testing.T) {
	for _, when := range []schedule.Schedule{
		{Kind: "daily", Timezone: "UTC"},
		{Kind: "weekly", Hour: 23, Weekday: new(time.Sunday), Timezone: "Europe/Lisbon"},
		{Kind: "monthly", Hour: 5, Monthday: new(31), Timezone: "America/Sao_Paulo"},
	} {
		file := read1(t, example(t, "sales.yaml"))
		file.Materialization = &Materialization{Mode: "table", Schedule: when}
		text, err := file.Write("")
		if err != nil {
			t.Fatal(err)
		}
		if again := read1(t, text); !reflect.DeepEqual(again, file) {
			t.Errorf("%+v came back as %+v", when, again.Materialization)
		}
	}
}

// A person writes less, or in another order, and means the same.
func TestWhatAPersonWrites(t *testing.T) {
	file := read1(t, `
"model": sales
version: 1
name: Sales
source: Main database
description:
tables: [{table: public.orders, alias: o, key: id}]
primary: o
fields:
  - &total {name: total, type: number, table: o, column: total}
  - {name: day, type: date, table: o, column: day}
metrics:
  - name: big
    agg: sum
    field: total
    filters:
      - {field: day, op: '>=', value: 2025-01-31}
      - {field: total, op: in, value: [0x10, 1_000, .5]}
  - {name: share, expression: big / total(big), semantic_type: percent, format: {decimals: 1}}
  - {name: p90, agg: percentile, percentile: 90, field: total}
materialization: {mode: table, schedule: {kind: weekly, hour: 5, weekday: 0}}
`)
	got, err := json.Marshal(file, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"Model":"sales","Name":"Sales","Description":"","Source":"Main database","Collection":"","Status":"draft",` +
		`"Definition":{"primary":"o","tables":[{"alias":"o","name":"orders","schema":"public","key":["id"]}],"joins":[],` +
		`"fields":[{"name":"total","label":"total","type":"number","table":"o","column":"total"},{"name":"day","label":"day","type":"date","table":"o","column":"day"}],` +
		`"metrics":[{"name":"big","label":"big","agg":"sum","field":"total","filter":[{"field":"day","op":">=","value":"2025-01-31"},{"field":"total","op":"in","value":[16,1000,0.5]}]},` +
		`{"name":"share","label":"share","filter":[],"expression":"big / total(big)","semanticType":"percent","formatOptions":{"decimals":1}},` +
		`{"name":"p90","label":"p90","agg":"percentile","percentile":90,"field":"total","filter":[]}]},` +
		`"Materialization":{"mode":"table","schedule":{"kind":"weekly","hour":5,"weekday":0,"monthday":null,"timezone":"UTC"}}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	text, err := file.Write("")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(read1(t, text), json.Deterministic(true)); string(again) != want {
		t.Errorf("written and read again: %s", again)
	}
}

func TestRefusals(t *testing.T) {
	sales := example(t, "sales.yaml")
	change := func(old, new string) string {
		t.Helper()
		if !strings.Contains(sales, old) {
			t.Fatalf("the example has no %q", old)
		}

		return strings.Replace(sales, old, new, 1)
	}
	bomb := "a: &a [x, x, x, x, x, x, x, x, x, x]\n"
	for _, name := range "bcdefghi" {
		bomb += fmt.Sprintf("%c: &%[1]c [%s]\n", name, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*%c, ", name-1), 10), ", "))
	}
	schedule := func(text string) string {
		return sales[:strings.Index(sales, "materialization:")] + "materialization: " + text
	}

	for text, want := range map[string]string{
		"":                                   `a.yaml is empty. {"file":"a.yaml","reason":"empty_document"}`,
		"# only this":                        `a.yaml is empty. {"file":"a.yaml","reason":"empty_document"}`,
		"- a":                                `a.yaml is not valid YAML: it must contain a mapping at the top level.`,
		"a: [":                               `a.yaml is not valid YAML: `,
		"a: 1\na: 2":                         `a.yaml is not valid YAML: the key "a" is there twice (line 2). {"file":"a.yaml","reason":"malformed_yaml","line":2}`,
		"a: 1\n---\nb: 2":                    `a.yaml is not valid YAML: it must be one document`,
		"? [a]\n: b":                         `a.yaml is not valid YAML: a key must be a text (line 1).`,
		"a: .nan":                            `a.yaml is not valid YAML: a value cannot be !!float ".nan" (line 1).`,
		"a: !!binary aGk=":                   `a.yaml is not valid YAML: a value cannot be !!binary "aGk=" (line 1).`,
		"a: !php/object x":                   `a.yaml is not valid YAML: a value cannot be !php/object "x" (line 1).`,
		"a: !!int x":                         `a.yaml is not valid YAML: `,
		"a: *b":                              `a.yaml is not valid YAML: `,
		"a: &a [*a]":                         `a.yaml is not valid YAML: `,
		bomb:                                 `a.yaml is not valid YAML: it has too many values (line`,
		strings.Repeat("[", 50_000):          `a.yaml is not valid YAML: exceeded max depth of 20`,
		"a: " + strings.Repeat("- ", 200):    `a.yaml is not valid YAML: `,
		"a: " + strings.Repeat("b", maxFile): `'a.yaml' is larger than 512 KB. {"reason":"entry_too_large","file":"a.yaml"}`,

		"model: x":     `Missing "version". Every mad-dash model file must declare one (currently 1). {"field":"version","reason":"missing_version","supported":1}`,
		"version: 2":   `Unsupported model format version 2. This build reads version 1 only. {"field":"version","reason":"unsupported_version","version":2,"supported":1}`,
		"version: '1'": `Unsupported model format version 1.`,

		change("status: active", "stauts: active"):        `a.yaml has unknown keys: stauts. Did you mean "status"? {"field":"a.yaml","unknown":["stauts"],"suggestion":"status"}`,
		change("key:", "keys:"):                           `tables[0] has unknown keys: keys. Did you mean "key"? {"field":"tables[0]","unknown":["keys"],"suggestion":"key"}`,
		change("semantic_type", "semanticType"):           `fields[2] has unknown keys: semanticType. Did you mean "semantic_type"?`,
		change("- left: customer_id", "- letf: x"):        `joins[0].on[0] has unknown keys: letf. Did you mean "left"?`,
		change("        value: paid", "        vals: 1"):  `metrics[1].filters[0] has unknown keys: vals. Did you mean "value"?`,
		change("      decimals: 2", "      places: 2"):    `fields[2].formatOptions has unknown keys: places.`,
		change("primary: o", "primary: o\nsql: select 1"): `a.yaml has unknown keys: sql. {"field":"a.yaml","unknown":["sql"]}`,
		change("primary: o", "<<: {primary: o}"):          `a.yaml has unknown keys: <<.`,
		change("tables:", "tables: 1\nx:"):                `"tables" must be a list. {"field":"tables"}`,
		change("tables:\n", "tables:\n  - 1\n"):           `tables[0] must be a mapping. {"field":"tables[0]"}`,

		change("model: sales", "model: Sales"):                   `"model" must be a slug (lowercase letters, digits and single dashes). {"field":"model","value":"Sales"}`,
		change("model: sales", "model: ../x"):                    `"model" must be a slug`,
		change("name: Sales\n", ""):                              `"name" is required. {"field":"name"}`,
		change("name: Sales", "name: 5"):                         `"name" must be a text. {"field":"name"}`,
		change("name: Sales", "name: "+strings.Repeat("é", 256)): `"name" is too long (max 255 characters). {"field":"name"}`,
		change("status: active", "status: In use"):               `"status" must be a short lowercase word`,
		change("type: date", "type: moment"):                     `fields[0].type must be one of: string, number, date, datetime, boolean.`,
		change("field: total\n", "field: totl\n"):                `Metric 'revenue' references unknown field 'totl'. {"metric":"revenue","field":"totl","suggestion":"total"}`,
		change("total * 1.1", "total * "):                        `Field 'total_with_tax'`,

		schedule("{mode: table}"):                                                     `A schedule is required. {"field":"schedule"}`,
		schedule("{mode: live}"):                                                      `Materialization mode must be one of: off, table.`,
		schedule("x"):                                                                 `a.yaml.materialization must be a mapping.`,
		schedule("{mode: table, schedule: x}"):                                        `a.yaml.materialization.schedule must be a mapping.`,
		schedule("{mode: table, last_run_at: x}"):                                     `a.yaml.materialization has unknown keys: last_run_at.`,
		schedule("{mode: table, schedule: {kind: daily, hours: 5}}"):                  `a.yaml.materialization.schedule has unknown keys: hours. Did you mean "hour"?`,
		schedule("{mode: table, schedule: {kind: hourly, hour: 5}}"):                  `The schedule kind must be one of: daily, weekly, monthly. {"field":"schedule.kind"}`,
		schedule("{mode: table, schedule: {kind: daily, hour: 24}}"):                  `The schedule hour must be between 0 and 23. {"field":"schedule.hour"}`,
		schedule("{mode: table, schedule: {kind: weekly, hour: 1, weekday: 9}}"):      `A weekly schedule needs a weekday, from 0 for Sunday to 6 for Saturday.`,
		schedule("{mode: table, schedule: {kind: monthly, hour: 1, monthday: 32}}"):   `A monthly schedule needs a day of the month, from 1 to 31.`,
		schedule("{mode: table, schedule: {kind: daily, hour: 1, timezone: Mars/X}}"): `"Mars/X" is not a time zone.`,

		strings.Replace(example(t, "paid-orders.yaml"), "base: sql", "base: sql\nprimary: o", 1):             `a.yaml has unknown keys: primary.`,
		strings.Replace(example(t, "paid-orders.yaml"), "base: sql", "base: sql\ntables: []", 1):             `a.yaml has unknown keys: tables.`,
		strings.Replace(example(t, "paid-orders.yaml"), "    column: id", "    column: id\n    table: o", 1): `fields[0] has unknown keys: table.`,
	} {
		file, err := Read("a.yaml", text)
		if err == nil {
			err = file.Check(sqlgen.SQLite)
		}
		var refused *failure.Error
		if !errors.As(err, &refused) {
			t.Errorf("%.80q: got %v, want %s", text, err, want)

			continue
		}
		details, err := json.Marshal(refused.Details)
		if err != nil {
			t.Fatal(err)
		}
		if got := refused.Message + " " + string(details); !strings.HasPrefix(got, want) {
			t.Errorf("%.80q\ngot  %s\nwant %s", text, got, want)
		}
	}
}

func TestZip(t *testing.T) {
	models := []*File{read1(t, example(t, "sales.yaml")), read1(t, example(t, "paid-orders.yaml"))}
	files, err := Write(models, Files{"models/sales.yaml": "# ours\r\n  # too\nversion: 1\n# not this"})
	if err != nil {
		t.Fatal(err)
	}
	if got := files["models/sales.yaml"]; !strings.HasPrefix(got, "# ours\n  # too\nversion: 1\nmodel: sales\n") {
		t.Errorf("the comments of a team were lost: %.80s", got)
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, []string{"index.yaml", "models/paid-orders.yaml", "models/sales.yaml"}) {
		t.Errorf("got %v", got)
	}

	one, err := files.Pack()
	two, again := files.Pack()
	if err != nil || again != nil || !bytes.Equal(one, two) {
		t.Errorf("two zips of the same files differ (%v, %v)", err, again)
	}
	if back, err := Unpack(one); err != nil || !maps.Equal(back, files) {
		t.Errorf("got %v (%v)", back, err)
	}
	report, err := Lint(files, "")
	if err != nil || !report.OK || report.Models != 2 || report.Findings != nil {
		t.Errorf("got %+v (%v)", report, err)
	}
}

func TestWhatAZipMayHold(t *testing.T) {
	pack := func(names ...string) []byte {
		var out bytes.Buffer
		writer := zip.NewWriter(&out)
		for _, name := range names {
			entry, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(name, "/") {
				fmt.Fprint(entry, "x")
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}

		return out.Bytes()
	}
	for want, names := range map[string][]string{
		"[a.yaml models/b.yml]":  {"a.yaml", "models/", "models/b.yml", "README.md", "charts/values.yaml", "models/old/c.yaml", ".github/x.yaml", ".d.yaml", "models/.e.yaml"},
		"[a.yaml models/b.yaml]": {"semantic/a.yaml", "semantic/models/b.yaml", "semantic/ci/c.yaml", "__MACOSX/semantic/._a.yaml"},
		// Two folders, and neither holds everything.
		"[]":                 {"one/a.yaml", "two/a.yaml"},
		"[models/a.yaml]":    {"models/a.yaml"},
		"[c.yaml]":           {"../a.yaml", "/b.yaml", "c.yaml", "x/../d.yaml", `..\e.yaml`},
		"duplicate_file":     {"a.yaml", "a.yaml"},
		"too_many_files":     strings.Split(strings.Repeat("a", onlyModels.Most+1), ""),
		"entry_too_large":    nil,
		"archive_too_large":  nil,
		"unreadable_archive": nil,
	} {
		var archive []byte
		switch want {
		case "too_many_files":
			for i := range names {
				names[i] = fmt.Sprintf("models/%d.yaml", i)
			}
			archive = pack(names...)
		case "entry_too_large", "archive_too_large":
			files := Files{"a.yaml": strings.Repeat("x", maxFile+1)}
			if want == "archive_too_large" {
				files = Files{}
				for i := range onlyModels.Bytes/maxFile + 1 {
					files[fmt.Sprintf("%d.yaml", i)] = strings.Repeat("x", maxFile)
				}
			}
			var err error
			if archive, err = files.Pack(); err != nil {
				t.Fatal(err)
			}
		case "unreadable_archive":
			archive = pack("a.yaml")
			archive[bytes.IndexByte(archive, 'x')] = 'y' // its checksum is wrong now
		default:
			archive = pack(names...)
		}
		files, err := Unpack(archive)
		got := fmt.Sprint(slices.Sorted(maps.Keys(files)))
		var refused *failure.Error
		if errors.As(err, &refused) {
			reason, _ := refused.Details.Get("reason")
			got = fmt.Sprint(reason)
		} else if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%.60v: got %s, want %s", names, got, want)
		}
	}
}

func TestFolder(t *testing.T) {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	files, err := ReadFolder(fstest.MapFS{
		"a.yaml": file("a"), "models/b.yml": file("b"), "README.md": file("c"), "models/old/d.yaml": file("d"), "ci/e.yaml": file("e"),
		"models/f.yaml/x": file("f"),
	})
	if want := (Files{"a.yaml": "a", "models/b.yml": "b"}); err != nil || !maps.Equal(files, want) {
		t.Errorf("got %v (%v), want %v", files, err, want)
	}
	if _, err := ReadFolder(fstest.MapFS{"a.yaml": file(strings.Repeat("x", maxFile+1))}); err == nil {
		t.Error("a file of any size was read")
	}
}

func TestPlan(t *testing.T) {
	sales := example(t, "sales.yaml")
	organization := func() Organization {
		stored := read1(t, sales)
		old := read1(t, strings.Replace(sales, "model: sales", "model: old", 1))

		return Organization{
			Sources: []Source{
				{Slug: "demo-sales", Name: "Demo Sales", Engine: sqlgen.SQLite}, {Slug: "other", Name: "Other", Engine: sqlgen.MySQL},
				{Slug: "gone", Name: "Gone", Engine: sqlgen.MySQL, Trashed: true},
			},
			Models: map[string]*File{"sales": stored, "old": old}, Trashed: []string{"deleted"},
		}
	}
	replaced := func(pairs ...string) string {
		return strings.NewReplacer(pairs...).Replace(sales)
	}
	for _, test := range []struct{ name, text, want string }{
		{"the same", sales, `unchanged sales`},
		{"written in another way", replaced("source: demo-sales", "source: demo SALES", "status: active", "status: active\nbase: tables"), `unchanged sales`},
		{"new", replaced("model: sales", "model: new"), `created new`},
		{"in the trash", replaced("model: sales", "model: deleted"), `conflict deleted slug_in_trash`},
		{"another connection", replaced("source: demo-sales", "source: other"), `conflict sales source_change_unsupported`},
		{"no such connection", replaced("source: demo-sales", "source: nowhere"), `conflict sales unknown_source`},
		{"a connection in the trash", replaced("source: demo-sales", "source: gone"), `conflict sales source_in_trash`},
		{"broken", sales + "\n[", `conflict sales malformed_yaml`},
		{"every part", replaced("name: Sales\n", "name: Vendas\n", "collection: revenue", "collection: other", "label: Country\n", "label: País\n",
			"  - name: buyers", "  - name: people", "hour: 5", "hour: 6", "cardinality: many", "cardinality: one"),
			`updated sales [{"section":"name"},{"section":"collection"},{"section":"joins","changed":["o→i"]},{"section":"fields","changed":["country"]},` +
				`{"section":"metrics","added":["people"],"removed":["buyers"]},{"section":"materialization"}]`},
	} {
		plan, err := NewPlan(Files{"models/x.yaml": test.text}, organization(), false)
		if err != nil {
			t.Fatal(err)
		}
		entry := plan.Entries[0]
		got := string(entry.Status) + " " + entry.Model
		if entry.Error != nil {
			reason, _ := entry.Error.Details.Get("reason")
			got += fmt.Sprint(" ", reason)
		}
		if entry.Changes != nil {
			changes, err := json.Marshal(entry.Changes)
			if err != nil {
				t.Fatal(err)
			}
			got += " " + string(changes)
		}
		if got != test.want {
			t.Errorf("%s:\ngot  %s\nwant %s", test.name, got, test.want)
		}
		if saved := entry.File != nil; saved != (entry.Status == Created || entry.Status == Updated) {
			t.Errorf("%s: something to save is %v", test.name, saved)
		}
		if refused := plan.Refusal() != nil; refused != (entry.Status == Conflict) {
			t.Errorf("%s: refused is %v", test.name, refused)
		}
	}

	// A model whose file is broken is not one that no file has: pruning would delete it.
	plan, err := NewPlan(Files{"models/sales.yaml": "model: sales\nversion: 9", "models/copy.yaml": sales}, organization(), true)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range plan.Entries {
		got = append(got, string(entry.Status)+" "+entry.Model)
	}
	if want := []string{"unchanged sales", "conflict sales", "removed old"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	broken := organization()
	broken.Sources[0].Engine = "oracle"
	if _, err := NewPlan(Files{"a.yaml": sales}, broken, false); err == nil {
		t.Error("a fault of ours was blamed on the file")
	}
}

func TestOrderOfTheFields(t *testing.T) {
	stored, incoming := read1(t, example(t, "sales.yaml")), read1(t, example(t, "sales.yaml"))
	slices.Reverse(incoming.Definition.Fields)
	got, err := json.Marshal(Compare(stored, incoming))
	if want := `[{"section":"fields","changed":["(order)"]}]`; err != nil || string(got) != want {
		t.Errorf("got %s (%v), want %s", got, err, want)
	}
}

func TestLint(t *testing.T) {
	sql := example(t, "paid-orders.yaml")
	for _, test := range []struct {
		files  Files
		engine string
		want   string
	}{
		{Files{}, "", "error no_models"},
		{Files{"models/paid-orders.yaml": sql, "index.yaml": "version: 1\nmodels: [{model: x}, 1]"}, "", "warning index_drift"},
		{Files{"models/paid-orders.yaml": sql, "index.yaml": "- 1"}, "", "warning index_unreadable"},
		{Files{"other.yaml": sql}, "", "warning file_name_mismatch"},
		{Files{"models/paid-orders.yaml": sql, "paid-orders.yaml": sql}, "", "error validation.failed"},
		{Files{"paid-orders.yaml": strings.Replace(sql, "SELECT", "DELETE", 1)}, "", "error sql.forbidden"},
	} {
		report, err := Lint(test.files, test.engine)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, finding := range report.Findings {
			got = append(got, finding.Severity+" "+finding.Code)
		}
		if strings.Join(got, ", ") != test.want || report.OK == strings.Contains(test.want, "error") {
			t.Errorf("got %v (ok: %v), want %s", got, report.OK, test.want)
		}
	}
	if _, err := Lint(Files{"paid-orders.yaml": sql}, "oracle"); err == nil {
		t.Error("an unknown engine was accepted")
	}
}

// The uploads recorded from PHP, with what it answered. No recorded case shows what is
// done in another way here, on purpose:
//   - A date without quotes is that text. PHP made a number of seconds of it.
//   - A zip with more than 500 models is refused. PHP left out the others, and with prune
//     the import deleted them.
//   - A model whose file is refused is not also reported as one that no file has.
//   - Only a folder that holds the whole zip is taken off the names. PHP took off any, so
//     charts/values.yaml was read as a model.
//   - A weekday of 9 is refused, and the day 31 is the last one of each month. PHP changed
//     them to 6 and 28.
//   - "sql" and "params" in a model of tables are refused, as is "tables" in one of SQL.
//     PHP dropped them.
//   - A << key is not a way to merge mappings, but an unknown key.
//   - Texts are only in quotes when they need them.
func TestUploadsOfPHP(t *testing.T) {
	type rows struct {
		Sources []struct {
			ID      int     `json:"id"`
			Name    string  `json:"name"`
			Engine  string  `json:"engine"`
			Deleted *string `json:"deleted_at"`
		} `json:"data_sources"`
		Models []struct {
			Source          int     `json:"data_source_id"`
			Slug            string  `json:"slug"`
			Name            string  `json:"name"`
			Status          string  `json:"status"`
			Description     *string `json:"description"`
			Definition      string  `json:"definition"`
			Materialization *string `json:"materialization"`
			Deleted         *string `json:"deleted_at"`
		} `json:"datasets"`
	}
	paths, err := filepath.Glob(filepath.Join(reference.Dir(t), "cases/Feature/SemanticCode/SemanticCodeApiTest/*.json"))
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Before  rows `json:"before"`
			Request struct {
				Parameters struct {
					Prune string `json:"prune"`
				} `json:"parameters"`
				Files struct {
					File struct {
						Bytes []byte `json:"base64"`
					} `json:"file"`
				} `json:"files"`
			} `json:"request"`
			Response struct {
				Status int `json:"status"`
				Body   struct {
					Value string `json:"value"`
				} `json:"body"`
			} `json:"response"`
		}
		if err := json.Unmarshal(text, &c); err != nil {
			t.Fatal(err)
		}
		if c.Request.Files.File.Bytes == nil || c.Response.Status == 403 {
			continue
		}

		organization := Organization{Models: map[string]*File{}}
		slugs := map[int]string{}
		for _, source := range c.Before.Sources {
			slugs[source.ID] = strings.ReplaceAll(strings.ToLower(source.Name), " ", "-")
			organization.Sources = append(organization.Sources, Source{slugs[source.ID], source.Name, source.Engine, source.Deleted != nil})
		}
		for _, stored := range c.Before.Models {
			if stored.Description != nil || stored.Materialization != nil || stored.Deleted != nil {
				t.Fatalf("%s: this test does not read that", path)
			}
			value, err := ordered.Decode([]byte(stored.Definition))
			if err != nil {
				t.Fatal(err)
			}
			definition, err := model.Parse(value)
			if err != nil {
				t.Fatal(err)
			}
			organization.Models[stored.Slug] = &File{
				Model: stored.Slug, Name: stored.Name, Status: stored.Status, Source: slugs[stored.Source], Definition: definition,
			}
		}

		var answer any
		files, err := Unpack(c.Request.Files.File.Bytes)
		if err == nil {
			var plan *Plan
			if plan, err = NewPlan(files, organization, c.Request.Parameters.Prune == "1"); err == nil {
				answer, err = plan, plan.Refusal()
			}
		}
		wrapped := map[string]any{"data": answer}
		if refused, ok := errors.AsType[*failure.Error](err); ok {
			wrapped = map[string]any{"error": map[string]any{"code": refused.Code, "message": refused.Message, "details": refused.Details}}
		} else if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(wrapped)
		if err != nil {
			t.Fatal(err)
		}
		var a, b any
		if err := errors.Join(json.Unmarshal(got, &a), json.Unmarshal([]byte(c.Response.Body.Value), &b)); err != nil {
			t.Fatal(err)
		}
		if b, ok := b.(map[string]any)["data"].(map[string]any); ok {
			delete(b, "applied") // by whoever saves
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s\ngot  %s\nwant %s", filepath.Base(path), got, c.Response.Body.Value)
		}
		compared++
	}
	if compared < 7 {
		t.Errorf("only %d uploads were compared", compared)
	}
}

func FuzzRead(f *testing.F) {
	for _, name := range []string{"sales.yaml", "paid-orders.yaml"} {
		f.Add(example(f, name))
	}
	f.Add("a: &a [*a]")
	f.Add("version: 1\nmodel: a\nname: |\n  a\n   b\nsource: b\nfields: []\nmetrics: [{name: a, filters: [{value: [1.0, null, {a: b}]}]}]")
	f.Fuzz(func(t *testing.T, text string) {
		file, err := Read("a.yaml", text)
		if err != nil {
			return
		}
		written, err := file.Write("")
		if err != nil {
			t.Fatal(err)
		}
		again, err := Read("a.yaml", written)
		if err != nil {
			t.Fatalf("%v\n%s", err, written)
		}
		if Compare(file, again) != nil {
			t.Errorf("not the same after\n%s", written)
		}
	})
}
