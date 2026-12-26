package widget

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

const shop = `{"base":"sql","sql":"select * from sales where region = :region","params":[{"name":"region"}],
"fields":[{"name":"total","type":"number","column":"total"},{"name":"day","type":"date","column":"day"},{"name":"country","type":"string","column":"country"}],
"metrics":[{"name":"revenue","agg":"sum","field":"total"},{"name":"orders","agg":"count","field":"*"}]}`

func sales(t testing.TB) *sqlgen.Model {
	t.Helper()
	m, err := sqlgen.Parse(decode(t, []byte(shop)), sqlgen.SQLite)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func TestRules(t *testing.T) {
	m := sales(t)
	bar := func(style string) string {
		return `{"sql":"select 1","display":{"type":"bar","style":{` + style + `}}}`
	}
	mapped := func(columns string) string {
		return `{"sql":"select 1","display":{"type":"bar"},"map":{` + columns + `}}`
	}
	drill := func(drill string) string {
		return `{"sql":"select 1","display":{"type":"bar","drill":{` + drill + `}}}`
	}
	param := func(param string) string {
		return `{"sql":"select :p","display":{"type":"bar"},"params":[` + param + `]}`
	}
	asked := func(query, rest string) string {
		return `{"query":{` + query + `},"display":{"type":"bar"}` + rest + `}`
	}

	for _, test := range []struct {
		kind              Kind
		spec, field, want string
	}{
		{"text", `{}`, "", `Unknown widget kind "text".`},
		{SQL, `5`, "", "spec must be an object."},
		{SQL, `{"sql":" ","display":{"type":"bar"}}`, "sql", "spec.sql must be a non-empty string."},
		{SQL, `{"sql":"` + strings.Repeat("a", maxSQL+1) + `"}`, "sql", "spec.sql is too long (max 100000 bytes)."},
		{SQL, `{"sql":"select 1","limit":1.5,"display":{"type":"bar"}}`, "limit", "spec.limit must be a positive integer."},
		{SQL, `{"sql":"select 1","display":{"type":"cube"}}`, "display.type", "spec.display.type must be one of: kpis, bar, bars, line, area, donut, gauge, funnel, table, list, progress, scatter, combo, trend, stages, histogram, pie, waterfall, heatmap, calendar, map_br, map_points, radar, treemap, sunburst, sankey, boxplot, gantt."},
		{SQL, `{"sql":"select 1","display":{"type":"bar","cacheTtl":1.5}}`, "display.cacheTtl", "spec.display.cacheTtl must be a number of seconds."},
		{SQL, `{"sql":"delete from a","display":{"type":"bar"}}`, "", "Only SELECT (or WITH … SELECT) queries are allowed."},
		{Model, `{"query":{"dimensions":["total"],"metrics":["revenue"]},"display":{"type":"histogram"}}`, "display.type", "A histogram display needs one number field grouped by ranges and one metric."},
		{SQL, `{"sql":"select 1","display":{"type":"histogram"}}`, "display.type", "A histogram display needs one number field grouped by ranges and one metric."},
		{Model, `{"query":[1]}`, "query", "spec.query must be an object ({dimensions, metrics, …})."},
		{Pivot, `{}`, "pivot", "spec.pivot must be an object ({rows, cols, values, …})."},
		{Pivot, `{"pivot":{"rows":["country"],"values":["revenue"]},"display":5}`, "display", "spec.display must be an object."},

		// What is written in the page of whoever looks at the widget.
		{SQL, bar(`"accent":"url(//x)"`), "display.style.accent", "spec.display.style.accent must be a color, such as var(--c-1) or #0a0a0a."},
		{SQL, bar(`"colors":["#fff","red;x"]`), "display.style.colors.1", "spec.display.style.colors[1] must be a color, such as var(--c-1) or #0a0a0a."},
		{SQL, mapped(`"series":[{"col":"a","color":5}]`), "map.series.0.color", "spec.map.series[0].color must be a color, such as var(--c-1) or #0a0a0a."},
		{SQL, mapped(`"items":[{"col":"a","color":"/**/red"}]`), "map.items.0.color", "spec.map.items[0].color must be a color, such as var(--c-1) or #0a0a0a."},
		{SQL, drill(`"enabled":true,"mode":"url","emit":[{"from":"a"}],"target":{"urlTemplate":"javascript:alert(1)"}`), "display.drill.target.urlTemplate", `spec.display.drill.target.urlTemplate must be an http(s) URL for mode "url".`},
		{SQL, drill(`"enabled":false,"target":{"urlTemplate":"javascript:alert(1)"}`), "display.drill.target.urlTemplate", `spec.display.drill.target.urlTemplate must be an http(s) URL for mode "url".`},

		{SQL, bar(`"title":["a"]`), "display.style.title", "spec.display.style.title must be a text."},
		{SQL, bar(`"title":"` + strings.Repeat("á", 2001) + `"`), "display.style.title", "spec.display.style.title must have at most 2000 characters."},
		{SQL, bar(`"stacked":"yes"`), "display.style.stacked", "spec.display.style.stacked must be a boolean."},
		{SQL, bar(`"max":"10"`), "display.style.max", "spec.display.style.max must be a number."},
		{SQL, bar(`"columns":7`), "display.style.columns", "spec.display.style.columns must be a whole number between 1 and 6."},
		{SQL, bar(`"variant":"big"`), "display.style.variant", "spec.display.style.variant must be one of: plain, kpi, boxed."},
		{SQL, bar(`"widthMode":"x"`), "display.style.widthMode", "spec.display.style.widthMode must be ladder or value."},
		{SQL, bar(`"indentPct":21`), "display.style.indentPct", "spec.display.style.indentPct must be a number between 0 and 20."},
		{SQL, bar(`"html":"<b>"`), "display.style.html", "spec.display.style.html is only for a table."},
		{SQL, `{"sql":"select 1","display":{"type":"table","style":{"html":"` + strings.Repeat("x", 100_001) + `"}}}`, "display.style.html", "spec.display.style.html must have at most 100000 bytes."},
		{SQL, bar(`"annotate":["ratio","x"]`), "display.style.annotate", "spec.display.style.annotate must be one of: ratio, pct, delta, off."},
		{SQL, bar(`"annotate":[null]`), "display.style.annotate", "spec.display.style.annotate must be one of: ratio, pct, delta, off."},
		{SQL, bar(`"annotate":[` + strings.Repeat(`"off",`, 20) + `"off"]`), "display.style.annotate", "spec.display.style.annotate must have at most 20 entries."},
		{SQL, bar(`"stageNotes":["` + strings.Repeat("a", 81) + `"]`), "display.style.stageNotes", "spec.display.style.stageNotes must be a list of at most 20 captions."},
		{SQL, bar(`"stageNotes":[` + strings.Repeat(`"a",`, 20) + `"a"]`), "display.style.stageNotes", "spec.display.style.stageNotes must be a list of at most 20 captions."},
		{SQL, bar(`"totals":[1]`), "display.style.totals", "spec.display.style.totals must be a list of column names."},
		{SQL, bar(`"totals":[` + strings.Repeat(`"a",`, 200) + `"a"]`), "display.style.totals", "spec.display.style.totals has too many entries (max 200)."},
		{SQL, bar(`"align":{"a":"center"}`), "display.style.align", "spec.display.style.align must map column names to left or right."},
		{SQL, bar(`"labels":{"a":[1]}`), "display.style.labels.a", "spec.display.style.labels.a must be a text."},
		{SQL, bar(`"labels":{` + manyKeys(201) + `}`), "display.style.labels", "spec.display.style.labels has too many entries (max 200)."},
		{SQL, bar(`"comboRoles":[1]`), "display.style.comboRoles", "spec.display.style.comboRoles must be an object mapping column → role."},
		{SQL, bar(`"comboRoles":{"a":"area"}`), "display.style.comboRoles", "spec.display.style.comboRoles values must be one of: bar, line."},
		{SQL, bar(`"zones":[{"upTo":1}]`), "display.style.zones.0", "spec.display.style.zones[0] must have a tone and one of upTo, share, col and card."},
		{SQL, bar(`"zones":[{"upTo":1,"col":"a","tone":"pos"}]`), "display.style.zones.0", "spec.display.style.zones[0] must have a tone and one of upTo, share, col and card."},
		{SQL, bar(`"zones":[{"share":1.1,"tone":"pos"}]`), "display.style.zones.0.share", "spec.display.style.zones[0].share must be more than 0 and at most 1."},
		{SQL, bar(`"zones":[{"card":"x","tone":"pos"}]`), "display.style.zones.0.card", "spec.display.style.zones[0].card must be a widget."},
		{SQL, bar(`"conditions":[{"col":"a","kind":"rule","op":"<","card":"01mc79hv20dmwkwf8hnnq2v1eb","value":1,"tone":"neg"}]`), "display.style.conditions.0.card", "spec.display.style.conditions[0].card goes with =, !=, >, >=, < or <=, and with no value and no valueCol."},
		{SQL, bar(`"conditions":[{"col":"a","kind":"rule","op":"contains","card":"01mc79hv20dmwkwf8hnnq2v1eb","tone":"neg"}]`), "display.style.conditions.0.card", "spec.display.style.conditions[0].card goes with =, !=, >, >=, < or <=, and with no value and no valueCol."},
		{SQL, bar(`"format":{"currency":"BRL"}`), "display.style.format.kind", "spec.display.style.format.kind must be one of: number, currency, percent, duration, date, url, email, image."},
		{SQL, bar(`"format":{"kind":"currency","currency":"REAL"}`), "display.style.format.currency", "spec.display.style.format.currency must be a currency code, such as USD."},
		{SQL, bar(`"format":{"kind":"number","decimals":7}`), "display.style.format.decimals", "spec.display.style.format.decimals must be a whole number between 0 and 6."},

		{SQL, bar(`"format":{"kind":"number","suffix":"thirteen chars"}`), "display.style.format.suffix", "spec.display.style.format.suffix must have at most 12 characters."},
		{SQL, bar(`"format":{"kind":"number","scale":0}`), "display.style.format.scale", "spec.display.style.format.scale must be a number other than zero."},
		{SQL, bar(`"formats":{"a":{"kind":"money"}}`), "display.style.formats.a.kind", "spec.display.style.formats.a.kind must be one of: number, currency, percent, duration, date, url, email, image."},
		{SQL, bar(`"goals":[{"label":"a"}]`), "display.style.goals.0", "spec.display.style.goals[0] must have one of value, col, set and card."},
		{SQL, bar(`"goals":[{"card":"../1"}]`), "display.style.goals.0.card", "spec.display.style.goals[0].card must be a widget."},
		{SQL, bar(`"goals":[{"card":"01mc79hv20dmwkwf8hnnq2v1ea"},{"card":"01mc79hv20dmwkwf8hnnq2v1eb"},{"card":"01mc79hv20dmwkwf8hnnq2v1ec"}],` +
			`"zones":[{"card":"01mc79hv20dmwkwf8hnnq2v1ed","tone":"neg"},{"card":"01mc79hv20dmwkwf8hnnq2v1ee","tone":"pos"}],` +
			`"conditions":[{"col":"a","kind":"rule","op":"<","card":"01mc79hv20dmwkwf8hnnq2v1ef","tone":"neg"}]`), "display.style", "spec.display.style may take the numbers of at most 5 other cards."},
		{SQL, bar(`"goals":[{"value":1,"col":"a"}]`), "display.style.goals.0", "spec.display.style.goals[0] must have one of value, col, set and card."},
		{SQL, bar(`"goals":[{"set":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}]`), "display.style.goals", "A goal of the organization needs an analysis of a model."},
		{SQL, bar(`"axes":{"min":2,"max":2}`), "display.style.axes.max", "spec.display.style.axes.max must be more than min."},
		{SQL, bar(`"axes":{"scale":"log","min":0}`), "display.style.axes.min", "spec.display.style.axes.min must be more than zero on a logarithmic axis."},
		{SQL, bar(`"axes":{"scale":"power"},"stacked":true`), "display.style.axes.scale", "spec.display.style.axes.scale does not go with a stack: its heights would not add up."},
		{SQL, bar(`"axes":{"ticks":1}`), "display.style.axes.ticks", "spec.display.style.axes.ticks must be a whole number between 2 and 20."},
		{SQL, bar(`"conditions":[{"kind":"bar"}]`), "display.style.conditions.0.col", "spec.display.style.conditions[0].col must be a column name."},
		{SQL, bar(`"conditions":[{"col":"a"}]`), "display.style.conditions.0.kind", "spec.display.style.conditions[0].kind must be one of: rule, scale, bar."},
		{SQL, bar(`"conditions":[{"col":"a","kind":"rule","op":">","value":1}]`), "display.style.conditions.0.tone", "spec.display.style.conditions[0].tone must be one of: pos, warn, neg, neutral."},
		{SQL, bar(`"conditions":[{"col":"a","kind":"rule","op":">","value":"x","tone":"pos"}]`), "display.style.conditions.0.value", "spec.display.style.conditions[0].value must be a number."},
		{SQL, bar(`"conditions":[{"col":"a","kind":"rule","op":"between","value":5,"to":1,"tone":"pos"}]`), "display.style.conditions.0.value", "spec.display.style.conditions[0].value must be the first of two numbers, and to the last."},

		{SQL, mapped(`"labelCol":5`), "map.labelCol", "spec.map.labelCol must be a column name."},
		{SQL, mapped(`"series":[{"name":"a"}]`), "map.series.0.col", "spec.map.series[0].col must be a column name."},
		{SQL, mapped(`"items":[5]`), "map.items.0", "spec.map.items[0] must be an object."},
		{SQL, mapped(`"columns":[{"label":"a"}]`), "map.columns.0.key", "spec.map.columns[0].key must be a column name."},

		{SQL, drill(`"emit":[` + strings.Repeat(`{"from":"a"},`, 8) + `{"from":"a"}]`), "display.drill.emit", "Too many drill emit entries (max 8)."},
		{SQL, drill(`"enabled":true,"mode":"levels"`), "display.drill.levels", `spec.display.drill.levels is required for mode "levels".`},
		{SQL, drill(`"enabled":true,"mode":"levels","levels":["a"]`), "display.drill.levels", "spec.display.drill.levels needs a model."},
		{SQL, drill(`"enabled":true,"mode":"none","columns":{"a":{"mode":"filter","emit":[{"from":"a"}]}}`), "display.drill.columns", "spec.display.drill.columns is only for a table."},
		{SQL, `{"sql":"select 1","display":{"type":"table","drill":{"enabled":true,"mode":"none","columns":{"a":{"mode":"filter"}}}}}`,
			"display.drill.columns.a.emit", "spec.display.drill.columns.a.emit is required for the click on a column."},
		{SQL, `{"sql":"select 1","display":{"type":"table","drill":{"enabled":true,"emit":[{"from":"a","as":"x"}],"columns":{"b":{"emit":[{"from":"b","as":"x"}]}}}}}`,
			"display.drill.columns.b.emit", `spec.display.drill.columns.b.emit gives "x" a value that it does not have in another click.`},
		{SQL, `{"sql":"select 1","display":{"type":"bar","points":{}}}`, "display.points", "spec.display.points needs a model."},
		{Model, `{"query":{"dimensions":["country"],"metrics":["revenue"]},"display":{"type":"bar","points":{"outside":["by"]}}}`,
			"display.points.outside.0", "spec.display.points.outside[0] needs the fields to show, in spec.display.points.by."},
		{Model, `{"query":{"dimensions":["country"],"metrics":["revenue"],"steps":[{}]},"display":{"type":"bar","points":{"by":["country"]}}}`,
			"display", "A question in steps, or with columns of its own, has no levels and no points to open."},
		{Model, `{"query":{"dimensions":["country"],"metrics":["x"],"measures":[{"name":"x","agg":"max","field":"total"}]},"display":{"type":"bar","drill":{"enabled":true,"mode":"levels","levels":["country"]}}}`,
			"display", "A question in steps, or with columns of its own, has no levels and no points to open."},
		{SQL, drill(`"emit":[5]`), "display.drill.emit.0", "spec.display.drill.emit[0] must be an object."},
		{SQL, drill(`"emit":[{"from":" "}]`), "display.drill.emit.0.from", "spec.display.drill.emit[0].from must be a non-empty string."},
		{SQL, drill(`"enabled":true,"mode":"dashboard","emit":[{"from":"a"}]`), "display.drill.target.dashboard", `spec.display.drill.target.dashboard is required for mode "dashboard".`},
		{SQL, drill(`"target":{"params":{"a b":"x"}}`), "display.drill.target.params", "spec.display.drill.target.params must map filter keys to string templates."},
		{SQL, drill(`"target":{"params":{"a":1}}`), "display.drill.target.params", "spec.display.drill.target.params must map filter keys to string templates."},

		{SQL, param(`5`), "params.0", "spec.params[0] must be an object."},
		{SQL, param(`{"name":"1p"}`), "params.0.name", "spec.params[0].name must match /^[A-Za-z_][A-Za-z0-9_]*$/."},
		{SQL, param(`{"name":"p"},{"name":"p"}`), "", `Duplicate param "p".`},
		{SQL, param(`{"name":"p","type":"date_range"},{"name":"p_to"}`), "", `Duplicate param "p_to".`},
		{SQL, param(strings.Repeat(`{"name":"p"},`, 20) + `{"name":"p"}`), "params", "Too many params declared (max 20)."},
		{SQL, param(`{"name":"p","label":5}`), "", "spec.params[0].label must be a string."},
		{SQL, param(`{"name":"p","kind":"menu"}`), "", "spec.params[0].kind must be one of: search, select."},
		{SQL, param(`{"name":"p","type":"date_range","kind":"select"}`), "", "spec.params[0].kind must be search for a range of dates."},
		{SQL, param(`{"name":"p","type":"date_range","default":"2026-01-01"}`), "", "spec.params[0].default must be a period, or two dates as in 2026-01-01..2026-01-31."},
		{SQL, param(`{"name":"p","type":"date","default":"last-0-days"}`), "", "spec.params[0].default must be an ISO date (YYYY-MM-DD)."},
		{SQL, param(`{"name":"p","type":"datetime"}`), "", "spec.params[0].type must be one of: string, number, date, date_range, table."},
		{SQL, param(`{"name":"p","options":[[1]]}`), "", "spec.params[0].options must be a list of scalars."},
		{SQL, param(`{"name":"p","default":{"a":"b"}}`), "", "spec.params[0].default must be a scalar or null."},
		{SQL, param(`{"name":"p","required":1}`), "", "spec.params[0].required must be a boolean."},
		{SQL, param(``), "", "spec.params must declare exactly the :placeholders used in the SQL."},
		{Model, asked(`"metrics":["revenue"],"filters":[{"field":"total","op":"=","param":"a b"}]`, ``), "query.filters.0.param", "spec.query.filters[0].param must match /^[A-Za-z_][A-Za-z0-9_]*$/."},
		{Model, asked(`"metrics":["revenue"],"filters":[{"field":"total","op":"=","param":"p"}]`, ``), "", "spec.params must declare exactly the {param} references used in spec.query.filters."},

		{Model, asked(`"metrics":["revenue"],"filters":[{"field":"day","op":">=","param":"p"}]`, `,"params":[{"name":"p","type":"date_range"}]`), "", "spec.params must declare exactly the {param} references used in spec.query.filters."},

		// PHP stored these, and the widget failed whenever it was shown.
		{SQL, param(`{"name":"p","type":"number","default":"many"}`), "", "spec.params[0].default must be a number."},
		{SQL, param(`{"name":"p","type":"date","default":"2026-02-30"}`), "", "spec.params[0].default must be an ISO date (YYYY-MM-DD)."},
		{SQL, param(`{"name":"p","kind":"select","options":["a","b"],"default":"c"}`), "", "spec.params[0].default must be one of its options."},
		{Model, asked(`"metrics":["revenue"],"filters":[{"field":"total","op":"between","param":"p"}]`, `,"params":[{"name":"p"}]`), "total", "Op 'between' on 'total' requires a [min, max] pair."},
	} {
		_, err := ParseFor(test.kind, decode(t, []byte(test.spec)), m, sqlgen.SQLite)
		refused, ok := err.(*failure.Error)
		if !ok || refused.Message != test.want {
			t.Errorf("%.100s\ngot  %v\nwant %s", test.spec, err, test.want)

			continue
		}
		if field := detail(refused, "field"); field != nil && field != test.field || field == nil && test.field != "" {
			t.Errorf("%.100s: got field %v, want %s", test.spec, field, test.field)
		}
	}
}

func manyKeys(n int) string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf(`"k%d":"a"`, i)
	}

	return strings.Join(keys, ",")
}

func detail(refused *failure.Error, key string) any {
	if refused.Details == nil {
		return nil
	}
	value, _ := refused.Details.Get(key)

	return value
}

// What is stored is the normal form.
func TestStored(t *testing.T) {
	m := sales(t)
	for _, test := range []struct {
		kind       Kind
		spec, want string
	}{
		{SQL, `{"sql":"select 1","display":{"type":"kpis","style":[]},"map":[],"unknown":1}`,
			`{"sql":"select 1","params":[],"display":{"type":"kpis","style":{}}}`},
		{SQL, `{"sql":"select 1","display":{"type":"kpis","cacheTtl":0,"style":{"title":2026,"accent":" var(--c-1) ","colors":[],"max":10.5,
			"readerNotes":{"definition":" a ","internal":"b"},"format":{"kind":"currency","currency":"brl","decimals":0,"compact":false},
			"annotate":["ratio","off"],"grandTotal":false,"indentPct":7.9,"columns":3,"labels":{"a":"b"},"align":{"a":"left"},"zones":[{"upTo":5,"tone":"pos"}]}},
			"map":{"labelCol":" a ","items":[{"col":"b","value":1.50,"tone":"neg"}],"columns":[{"key":"c","type":"badge"}]}}`,
			`{"sql":"select 1","params":[],"map":{"labelCol":"a","items":[{"col":"b","value":"1.5","tone":"neg"}],"columns":[{"key":"c","label":"c","type":"badge"}]},` +
				`"display":{"type":"kpis","style":{"title":"2026","readerNotes":{"definition":"a"},"format":{"kind":"currency","currency":"BRL","decimals":0,"compact":false},` +
				`"labels":{"a":"b"},"max":10.5,"zones":[{"upTo":5,"tone":"pos"}],"accent":"var(--c-1)","columns":3,"annotate":["ratio","off"],"indentPct":7,` +
				`"grandTotal":false,"align":{"a":"left"}},"cacheTtl":0}}`},
		{SQL, `{"sql":"select 1","display":{"type":"bars","style":{"conditions":[{"col":"n","kind":"rule","op":"=","value":0,"tone":"neg","color":"red"}],
			"goals":[{"value":0}],"axes":{"zero":false},"percent":true,"order":[2026,"b"],"format":{"kind":"duration","unit":"hours","prefix":" ~"}}},"map":{"levels":["a","b"]}}`,
			`{"sql":"select 1","params":[],"map":{"levels":["a","b"]},"display":{"type":"bars","style":{"format":{"kind":"duration","prefix":" ~","unit":"hours"},` +
				`"conditions":[{"col":"n","kind":"rule","op":"=","value":0,"tone":"neg"}],"goals":[{"value":0}],"axes":{"zero":false},"percent":true,"order":["2026","b"]}}}`},
		{SQL, `{"sql":"select :a, :b, :c","params":[{"name":"a","default":false},{"name":"b","type":"number","default":0},{"name":"c","kind":"select","options":[1,2],"default":"2"}],"display":{"type":"bar"}}`,
			`{"sql":"select :a, :b, :c","params":[{"name":"a","type":"string","default":false},{"name":"b","type":"number","default":0},` +
				`{"name":"c","kind":"select","type":"string","options":[1,2],"default":"2"}],"display":{"type":"bar","style":{}}}`},
		{SQL, `{"sql":"select :p_from, :p_to","params":[{"name":"p","type":"date_range","default":"last-30-days"}],"display":{"type":"bar"}}`,
			`{"sql":"select :p_from, :p_to","params":[{"name":"p","type":"date_range","default":"last-30-days"}],"display":{"type":"bar","style":{}}}`},
		{Model, `{"query":{"dimensions":["day"],"metrics":["revenue"],"orderBy":[{"ref":"day","dir":"DESC"}],"filters":[{"field":"country","op":"in","param":"region","value":5},{"field":"country","op":"is_null","param":"p"}]},
			"params":[{"name":"p"}],"display":{"type":"trend"}}`,
			`{"query":{"dimensions":[{"field":"day"}],"metrics":["revenue"],"filters":[{"field":"country","op":"in","param":"region"},{"field":"country","op":"is_null","param":"p"}],` +
				`"orderBy":[{"ref":"day","dir":"desc"}]},"params":[{"name":"p","type":"string"}],"display":{"type":"trend","style":{}}}`},
		{Model, `{"query":{"metrics":["revenue"]},"goal":{"field":"day","from":"2026-01-01","to":"2026-01-31","target":10},"display":{"type":"gauge","style":{"min":5,"max":1}}}`,
			`{"query":{"dimensions":[],"metrics":["revenue"],"filters":[],"orderBy":[]},"goal":{"field":"day","from":"2026-01-01","to":"2026-01-31","target":10},` +
				`"params":[],"display":{"type":"gauge","style":{"min":5,"max":1}}}`},
		{Model, `{"query":{"metrics":["revenue"],"filters":[{"field":"day","op":">=","param":"since"}]},"params":[{"name":"since","type":"date","default":"last-7-days"}],"display":{"type":"kpis"}}`,
			`{"query":{"dimensions":[],"metrics":["revenue"],"filters":[{"field":"day","op":">=","param":"since"}],"orderBy":[]},` +
				`"params":[{"name":"since","type":"date","default":"last-7-days"}],"display":{"type":"kpis","style":{}}}`},
		{Pivot, `{"pivot":{"rows":["country"],"cols":[{"field":"day","bucket":"month"}],"values":["revenue",{"metric":"orders","label":"N"}],"options":{"rowTotals":false}},
			"display":{"type":"pivot","drill":{"enabled":true}}}`,
			`{"pivot":{"rows":[{"field":"country"}],"cols":[{"field":"day","bucket":"month"}],"values":[{"metric":"revenue"},{"metric":"orders","label":"N"}],"filters":[],` +
				`"options":{"rowTotals":false}},"params":[],"display":{"style":{},"drill":{"enabled":true,"mode":"filter"}}}`},
		{Model, `{"query":{"dimensions":["country"],"metrics":["revenue"]},"display":{"type":"table",
			"drill":{"enabled":true,"mode":"levels","levels":[{"field":"day","bucket":"month"}],"columns":{"revenue":{"mode":"url","emit":[{"from":"country"}],"target":{"urlTemplate":"https://a.b/{{country}}"}}}},
			"points":{"records":["total"],"by":["day"],"outside":["by","zoom","by"]}}}`,
			`{"query":{"dimensions":[{"field":"country"}],"metrics":["revenue"],"filters":[],"orderBy":[]},"params":[],"display":{"type":"table","style":{},` +
				`"drill":{"enabled":true,"mode":"levels","levels":[{"field":"day","bucket":"month"}],"columns":{"revenue":{"enabled":true,"mode":"url","emit":[{"from":"country","as":"country"}],"target":{"urlTemplate":"https://a.b/{{country}}"}}}},` +
				`"points":{"records":["total"],"by":[{"field":"day"}],"outside":["by","zoom"]}}}`},
	} {
		spec, err := ParseFor(test.kind, decode(t, []byte(test.spec)), m, sqlgen.SQLite)
		if err != nil {
			t.Errorf("%s: %v", test.spec, err)

			continue
		}
		if got := stored(t, spec); got != test.want {
			t.Errorf("got  %s\nwant %s", got, test.want)
		}
		roundTrip(t, spec, m, sqlgen.SQLite)
	}
}

func TestWhatAClickSends(t *testing.T) {
	pivot := `{"pivot":{"rows":["country"],"cols":["day"],"values":["revenue"]},"display":{"drill":{%s}}}`
	query := `{"query":{"dimensions":["country","day"],"metrics":["revenue"]},"display":{"type":"bar","drill":{%s}}}`
	for _, test := range []struct {
		kind        Kind
		spec, drill string
		want        []Emit
	}{
		{Model, query, `"enabled":false`, nil},
		{Model, query, `"enabled":true`, []Emit{{"country", "country"}, {"day", "day"}}},
		{Pivot, pivot, `"enabled":true`, []Emit{{"country", "country"}, {"day", "day"}}},
		{Model, query, `"enabled":true,"emit":[{"from":" day ","as":"d"}]`, []Emit{{"day", "d"}}},
		{Model, query, `"enabled":true,"emit":[{"from":"day","as":"x"},{"from":"country","as":"x"}]`, []Emit{{"day", "x"}}},
	} {
		spec, err := Parse(test.kind, decode(t, []byte(fmt.Sprintf(test.spec, test.drill))))
		if err != nil {
			t.Fatal(err)
		}
		if got := spec.Emit(); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.drill, got, test.want)
		}
	}
	if got := (&Spec{}).Emit(); got != nil {
		t.Errorf("without a drill: got %v", got)
	}
}

func TestSafeColor(t *testing.T) {
	for text, want := range map[string]string{
		"#FFF": "#FFF", " var(--c-1) ": "var(--c-1)", "rgb(1, 2, 3)": "rgb(1, 2, 3)", "hsla(120deg 50% 50% / .5)": "hsla(120deg 50% 50% / .5)", "Red": "Red",
		"": "", "url(//x)": "", "red;": "", "var(--c-1);x": "", "expression(1)": "", "#fff\n;": "", "rgb(1,2,3)/**/": "", "var(--a, url(x))": "",
	} {
		if got := SafeColor(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func FuzzSpec(f *testing.F) {
	f.Add("sql", []byte(`{"sql":"select :p","limit":5,"params":[{"name":"p","type":"date","default":"2026-01-01"}],"display":{"type":"combo","style":{"comboRoles":{"a":"bar","b":"line"},"annotate":"pct"}},"map":{"series":[{"col":"a","role":"bar"},{"col":"b"}]}}`))
	f.Add("model", []byte(`{"query":{"dimensions":[{"field":"day","bucket":"month"}],"metrics":["revenue"],"filters":[{"field":"country","op":"in","param":"p"}]},"params":[{"name":"p","kind":"select","options":["a",1,2.5]}],"display":{"type":"line","drill":{"enabled":true,"mode":"url","target":{"urlTemplate":"https://a.b/{{day}}"}}}}`))
	f.Add("model", []byte(`{"query":{"metrics":["revenue"]},"goal":{"field":"day","from":"2026-01-01","to":"2026-01-31","target":1e3},"display":{"type":"gauge"}}`))
	f.Add("pivot", []byte(`{"pivot":{"rows":["country"],"values":["revenue"]},"display":{"style":{"format":{"kind":"percent"}}}}`))
	f.Add("sql", []byte(`{"sql":"select 1","map":{"labelCol":null},"display":{"type":"combo"}}`)) // a map that says nothing
	m := sales(f)
	f.Fuzz(func(t *testing.T, kind string, data []byte) {
		value, err := ordered.Decode(data)
		if err != nil {
			return
		}
		spec, err := ParseFor(Kind(kind), value, m, sqlgen.SQLite)
		if err != nil {
			if _, ok := err.(*failure.Error); !ok {
				t.Fatalf("a fault of ours: %v", err)
			}

			return
		}
		roundTrip(t, spec, m, sqlgen.SQLite)
	})
}
