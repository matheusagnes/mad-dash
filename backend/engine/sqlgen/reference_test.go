package sqlgen

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/reference"
)

func TestEveryRecordedQuery(t *testing.T) {
	differences := newDifferences()
	reference.Each(t, "SqlBuilder.engines", func(t *testing.T, c reference.Case) {
		for _, engine := range Engines() {
			if _, recorded := c.Engines[engine]; !recorded {
				continue // PHP did not have it
			}
			c.Out, c.Error = c.Engines[engine].Out, c.Engines[engine].Error
			query, err := buildRecorded(t, c, engine)
			compareQuery(t, engine, c, query, err, differences)
		}
	})
	reference.Each(t, "SqlBuilder.build", func(t *testing.T, c reference.Case) {
		engine := in[string](t, c, "engine")
		query, err := buildRecorded(t, c, engine)
		compareQuery(t, engine, c, query, err, differences)
	})
	for line, seen := range differences {
		if !seen {
			t.Errorf("no recorded case gives this difference any more: %s", line)
		}
	}
}

func TestEveryRecordedParameter(t *testing.T) {
	reference.Each(t, "SqlBuilder.resolveBaseParams", func(t *testing.T, c reference.Case) {
		values, err := ResolveParams(recordedModel(t, c), entries(decode(t, c.In["requestParams"])), period.Day{Time: time.Unix(0, 0).UTC()})
		if !refusedAsRecorded(t, c, err) {
			if want := entries(decode(t, c.Out)); !reflect.DeepEqual(values, want) {
				t.Errorf("got %v, want %v", values, want)
			}
		}
	})
}

func TestEveryRecordedTableQuery(t *testing.T) {
	compare := func(t *testing.T, c reference.Case, query *Query, err error) {
		compareQuery(t, c.Engine, c, query, err, nil)
	}
	reference.Each(t, "ScopedTableCompiler.preview", func(t *testing.T, c reference.Case) {
		query, err := Preview(recordedScope(t, c.In["scope"]), in[string](t, c, "table"), c.Engine, in[int](t, c, "limit"))
		compare(t, c, query, err)
	})
	reference.Each(t, "ScopedTableCompiler.profile", func(t *testing.T, c reference.Case) {
		query, err := Profile(recordedScope(t, c.In["scope"]), in[string](t, c, "table"), c.Engine,
			in[[]ProfileColumn](t, c, "targets"), in[int](t, c, "sampleRows"))
		compare(t, c, query, err)
	})
	reference.Each(t, "ScopedTableCompiler.labels", func(t *testing.T, c reference.Case) {
		values, _ := decode(t, c.In["values"]).([]any)
		query, err := Labels(recordedScope(t, c.In["scope"]), in[string](t, c, "table"), c.Engine,
			in[string](t, c, "keyColumn"), in[string](t, c, "labelColumn"), values)
		compare(t, c, query, err)
	})
}

func buildRecorded(t *testing.T, c reference.Case, engine string) (*Query, error) {
	t.Helper()
	question, err := ParseQuestion(decode(t, c.In["query"]))
	if err != nil {
		return nil, err
	}
	options := Options{
		MaxRows:  1000,
		Rows:     recordedScope(t, c.In["rowScope"]),
		Timezone: in[string](t, c, "timezone"),
		Params:   entries(decode(t, c.In["baseParams"])),
	}
	if limit, ok := c.Config["limits.render_rows"]; ok {
		options.MaxRows = unmarshal[int](t, limit)
	}
	if cap := in[*int](t, c, "rowCap"); cap != nil {
		options.MaxRows = *cap
	}
	if c.Now != "" {
		if options.Now, err = time.Parse(time.RFC3339, c.Now); err != nil {
			t.Fatal(err)
		}
	}

	return Build(recordedModel(t, c), question, engine, options)
}

func recordedModel(t *testing.T, c reference.Case) *Model {
	t.Helper()
	recorded := in[struct {
		Definition model.Definition        `json:"$dataset"`
		Derived    map[string]model.Metric `json:"derivedMetrics"`
	}](t, c, "dataset")
	m, err := Prepare(recorded.Definition)
	if err != nil {
		t.Fatal(err)
	}
	if m, err = m.With(slices.Collect(maps.Values(recorded.Derived))...); err != nil {
		t.Fatal(err)
	}

	return m
}

func recordedScope(t *testing.T, data []byte) *RowScope {
	t.Helper()
	if string(data) == "null" {
		return EveryRow
	}
	recorded := unmarshal[struct {
		Tables []struct {
			Name, Schema, Mode, Column string
			Values                     phpValues
		} `json:"$rowScope"`
	}](t, data)
	var tables []TableRows
	for _, table := range recorded.Tables {
		tables = append(tables, TableRows{
			Schema: table.Schema, Name: table.Name, All: table.Mode == "all", Column: table.Column, Values: table.Values,
		})
	}
	scope, err := NewRowScope(tables)
	if err != nil {
		t.Fatal(err)
	}

	return scope
}

type phpValues []any

func (v *phpValues) UnmarshalJSON(data []byte) error {
	value, err := ordered.Decode(data)
	*v, _ = value.([]any)

	return err
}

type recordedQuery struct {
	SQL                 string    `json:"sql"`
	Bindings            phpValues `json:"bindings"`
	Columns             []Column  `json:"columns"`
	Limit               int       `json:"limit"`
	Warnings            []string  `json:"warnings"`
	FanoutSafe          bool      `json:"fanoutSafe"`
	DeduplicatedAliases []string  `json:"deduplicatedAliases"`
}

// compareQuery leaves out only the fingerprints: the SQL and its values identify a query.
func compareQuery(t *testing.T, engine string, c reference.Case, query *Query, err error, differences differences) {
	t.Helper()
	if refusedAsRecorded(t, c, err) {
		return
	}
	want := unmarshal[recordedQuery](t, c.Out)
	want.SQL = withNullsPlaced(engine, want.SQL)
	if (asRecorded(engine, query.SQL) != want.SQL || !slices.Equal(query.Args, []any(want.Bindings))) && !differences.accept(t, engine, query) {
		t.Errorf("%s\ngot  %s %#v\nwant %s %#v", engine, query.SQL, query.Args, want.SQL, want.Bindings)
	}
	if marks := strings.Count(query.SQL, "?"); marks != len(query.Args) {
		t.Errorf("%s: %d marks for %d values", query.SQL, marks, len(query.Args))
	}
	summed(query.Columns, want.Columns)
	if !reflect.DeepEqual(query.Columns, want.Columns) && len(query.Columns)+len(want.Columns) > 0 {
		t.Errorf("%s: got columns %+v, want %+v", engine, query.Columns, want.Columns)
	}
	if query.Limit != want.Limit || query.Inflated == want.FanoutSafe || query.Inflated != (len(want.Warnings) > 0) ||
		!slices.Equal(query.Deduplicated, want.DeduplicatedAliases) {
		t.Errorf("%s: got %+v, want %+v", engine, query, want)
	}
}

// withNullsPlaced is a recorded query with the one difference that is in all of them. PHP
// left null where each database puts it, so the same "top 10" had other rows in
// PostgreSQL, Snowflake and ClickHouse.
func withNullsPlaced(engine, sql string) string {
	at := strings.LastIndex(sql, " order by ")
	if at < 0 || !dialects[engine].placeNulls {
		return sql
	}

	return sql[:at] + strings.NewReplacer(" asc", " asc nulls first", " desc", " desc nulls last").Replace(sql[at:])
}

// summed takes away what PHP did not say: which numbers cannot be added up.
func summed(columns, recorded []Column) {
	for i := range columns {
		format := columns[i].Format
		if format == nil || !format.NoSum || i >= len(recorded) {
			continue
		}
		if format.NoSum = false; recorded[i].Format == nil && *format == (model.Format{Kind: "number"}) {
			columns[i].Format = nil
		}
	}
}

// asRecorded takes away the other difference that is in all of them: PHP added and counted
// in SQL Server with an int, which has room for two billion, and gave averages without decimals.
func asRecorded(engine, sql string) string {
	if engine != SQLServer {
		return sql
	}

	return strings.NewReplacer(" + cast(0 as bigint))", ")", " + 0.0)", ")", "count_big(", "count(").Replace(sql)
}

var why = regexp.MustCompile(`("token":(?:null|"[^"]*")),"reason":"\w+"`)

func refusedAsRecorded(t *testing.T, c reference.Case, err error) bool {
	t.Helper()
	if c.Error == nil {
		if err != nil {
			t.Fatalf("got %v, want %s", err, c.Out)
		}

		return false
	}
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Fatalf("got %v, want %s", err, c.Error.Message)
	}
	// PHP had fewer buckets.
	refused.Message = strings.Replace(refused.Message, strings.Join(buckets, ", "), strings.Join(Calendar, ", "), 1)
	details := ""
	if refused.Details != nil {
		text, err := json.Marshal(refused.Details)
		if err != nil {
			t.Fatal(err)
		}
		// The page writes what is wrong with a formula in the language of the person.
		details = why.ReplaceAllString(string(text), "$1")
	}
	if refused.Code != c.Error.Code || refused.Status != c.Error.Status || refused.Message != c.Error.Message ||
		details != string(c.Error.Details) {
		t.Errorf("got %d %v %s, want %+v %s", refused.Status, refused, details, c.Error, c.Error.Details)
	}

	return true
}

func in[T any](t *testing.T, c reference.Case, name string) T {
	t.Helper()

	return unmarshal[T](t, c.In[name])
}

func unmarshal[T any](t *testing.T, data []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(data, &out, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", data, err)
	}

	return out
}

func decode(t *testing.T, data []byte) any {
	t.Helper()
	value, err := ordered.Decode(data)
	if err != nil {
		t.Fatalf("%s: %v", data, err)
	}

	return value
}

func entries(value any) map[string]any { return maps.Collect(ordered.Entries(value)) }

//go:embed testdata/differences.txt
var differencesText string

// differences are the queries that are better than the recorded ones, to the letter. True
// marks the ones that were seen.
type differences map[string]bool

// newDifferences reads lines of "engine | values | SQL" below the reason for them.
func newDifferences() differences {
	d := differences{}
	for line := range strings.Lines(differencesText) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			d[line] = false
		}
	}

	return d
}

func (d differences) accept(t *testing.T, engine string, query *Query) bool {
	t.Helper()
	args, err := json.Marshal(query.Args)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Join([]string{engine, string(args), strings.Join(strings.Fields(asRecorded(engine, query.SQL)), " ")}, " | ")
	if _, ok := d[key]; !ok {
		return false
	}
	d[key] = true

	return true
}
