# Widget spec

A widget is `{name, kind, spec}` plus where it reads from. `kind` is one of: {{.Kinds}}.

Check every spec with `preview_widget` before saving. The error says which field is
wrong; guessing twice costs more than asking once.

## kind = sql

```json
{
  "sql": "SELECT country, SUM(total) AS revenue FROM orders WHERE status = :status GROUP BY 1 ORDER BY 2 DESC",
  "params": [{ "name": "status", "type": "string", "default": "paid" }],
  "map": { "labelCol": "country", "valueCol": "revenue" },
  "display": { "type": "bar", "style": { "title": "Revenue by country" } },
  "limit": 1000
}
```

One read-only statement, in the dialect of the connection. Each `:name` has to be in
`params` as `{name, type, default?, required?, label?, kind?, options?, multiple?, column?, op?, time?}`,
with type string, number, date or date_range. One that is declared and not used, or used and
not declared, is refused. `kind` select offers its `options`. Needs `dataSourceUlid`.

- `column` makes of `:name` a whole condition, true without a value: `WHERE :when`, with
  `{"name":"when","type":"date_range","column":"o.sold_at"}`. Only the name of a column fits.
  `op` is `=` (the default) or `!=`; for a string also contains, starts_with, ends_with; for a
  number or a date also `>`, `>=`, `<`, `<=`. `time: true` says that the column has hours in
  UTC, and counts the days in the time zone of the organization.
- `multiple` takes a list. It goes between parentheses, `state IN (:states)`, or has a `column`.
- `[[AND total >= :least]]` is only there when all the `:names` in it have a value. Not one
  inside another.
- These two give every row without a value: a param that keeps customers apart needs
  `required`.

A date_range called `when` is two names in the SQL, the first and the last day:
`WHERE day >= :when_from AND day <= :when_to`. Its value is a period (see Periods below),
or two dates as in `2026-01-01..2026-01-31`.

## kind = model

```json
{
  "query": {
    "dimensions": [{ "field": "ordered_at", "bucket": "month" }],
    "metrics": ["revenue"],
    "filters": [{ "field": "ordered_at", "op": "=", "value": "last-3-months-with-current" }],
    "orderBy": [{ "ref": "ordered_at", "dir": "asc" }],
    "limit": 100
  },
  "display": { "type": "line", "style": {} }
}
```

`field` and the names of metrics are the ones of the DATASET (see `get_dataset`), never
columns of a table. Needs `datasetUlid`. `map` may be left out. A dimension takes `bucket`:

- a date: `day`, `week`, `month`, `quarter` or `year`, and `hour` when it has a time;
- a date too, for what comes around: `hour-of-day`, `day-of-week` (Monday is 1) or
  `month-of-year`;
- a number: `range`, with `step` for the width of each one, or without it for the server to
  choose one.

Filters are `{field, op, value}`, and all of them have to hold. `op` is one of:
{{.Ops}}. `in` and `not_in` take a list, `between` takes two values, `is_null` and
`is_not_null` take none. On a metric, only {{.MetricOps}}.

`{"segment": "active_customer"}` is a filter too, when the dataset has a segment with that name:
conditions that the organization keeps in one place. Prefer it to writing them again. It goes
in `pivot.filters` as well.

### Calculations

`query.calculations` is a list of columns made from the answer, after its metrics:

```json
"calculations": [
  { "name": "revenue_last_year", "label": "Last year", "metric": "revenue", "kind": "previous", "back": 1, "unit": "year" },
  { "name": "revenue_so_far", "label": "So far this year", "metric": "revenue", "kind": "running_total", "restart": "year" }
]
```

| kind | what it is | options |
|---|---|---|
| `previous` | the value of the period before | `back` and `unit` (day, week, month, quarter, year), or neither for the period just before |
| `change`, `change_percent` | how much it changed since then. 0.12 is 12% | the same |
| `running_total` | accumulated along the date | `restart`: week, month, quarter or year |
| `moving_average` | of this period and the ones before | `periods`, 2 or more |
| `share` | of the total. 0.12 is 12% | `within`: dimensions, to be a part of each of their groups |
| `rank` | the position, 1 for the highest | `within`, and `ascending: true` for the lowest |

`running_total` and `moving_average` need a dimension with a date. `running_total` and
`share` only take metrics that add up. A period without data is compared as it is, never
with the one next to it. Never write these with SQL when a model can answer.

Without dimensions, `previous` and the changes move the filter on the date, so there has to
be one: with `"value": "month-to-date"` and `back: 1, unit: "year"`, the same days of last
year. In `kpis` and `trend` each one goes under its number, and several may be there at
once. `orderBy` takes the name of a calculation too.

### Steps

`query.steps` is a list of up to 5 more questions, each about the answer to the one before:

```json
{"query": {"dimensions": ["customer"], "metrics": ["revenue"], "steps": [
  {"metrics": ["mean", "many"], "measures": [
    {"name": "mean", "agg": "avg", "field": "revenue"}, {"name": "many", "agg": "count", "field": "*"}]}]},
 "display": {"type": "kpis"}}
```

A step takes the same keys as `query`, but `steps`. It only knows the columns of the step before, by
the same names, so its metrics are its own `measures`. Without dimensions and metrics it keeps every
column, to filter, sort or add to them. `columns`: `{name, label?, type, expression}`, also in the
first question. A measure is also `{name, label?, expression}`, a formula over summaries and metrics:
`sum(total) / count_distinct(customer_id)`, with `sum`, `avg`, `count`, `count_distinct`, `min`, `max`,
`median`, `stddev` and `variance`. `count(*)` is of the rows. `calculations` go in the last step. The sum and the average of an average, of a
distinct count or of a ratio are refused. In a pivot, `pivot.from` is the question before the table.

### Joins and saved questions

`query.joins`, also of a step or of a pivot, puts another source of the same connection next to the
question:

```json
{"query": {"joins": [{"name": "customers", "type": "left", "source": {"model": "01JA…"},
   "on": [{"left": "customer_id", "op": "=", "right": "id"}]}],
  "dimensions": ["customers__city"], "metrics": ["revenue"]},
 "display": {"type": "bar"}}
```

`source` has one of `model`, `widget` (a saved question) or `table`. `type`: `left`, `inner`,
`right`, `full`. Each side of `on` is an expression, `op` one of `=`, `!=`, `<`, `<=`, `>`, `>=`.
The fields are `<name>__<field>`, and the metrics of the source are not there: write them in
`measures`. A row that is repeated by the join still counts once. `query.source`, as
`{"widget": "01JB…"}`, asks a saved question in place of the model: send the `dataSourceUlid`, and no
model.

## Periods

Wherever a date goes, a period goes too. It is stored as it is written, and becomes dates
each time somebody looks, in the time zone of the organization. Prefer one to fixed dates.

| period | days |
|---|---|
| `today`, `yesterday`, `tomorrow` | that day |
| `this-week`, `this-month`, `this-quarter`, `this-year` | all of it |
| `month-to-date`, and with week, quarter or year | from its first day until today |
| `last-30-days`, and with weeks, months, quarters or years | the 30 before today |
| `last-3-months-with-current` | this month and the two before, until today |
| `next-2-weeks`, `next-2-weeks-with-current` | the same, forward |
| any of them with `-from-7-days-ago` | counted from a week ago instead of today |

Last month is `last-1-month`. Weeks begin on Monday. `=` takes all of the period, `>=` begins
on its first day and `<=` ends on its last. Where only one day fits, it is the first one.

## kind = pivot

```json
{
  "pivot": {
    "rows": [{ "field": "country" }],
    "cols": [{ "field": "ordered_at", "bucket": "quarter" }],
    "values": [{ "metric": "revenue" }],
    "filters": []
  },
  "display": { "style": {} }
}
```

Needs `datasetUlid`. 1 to 3 rows, up to 2 columns, 1 to 5 values. `calculations` goes inside
`pivot`, and comes after the values: `within` the row fields is the share of the row, and
`within` the column fields the one of the column.

## display.type

{{.Types}}. There are no others.

## map, for each type

Leave `map` out to let the server choose from the columns of the result. A model gives a chart
its groups in the order of `dimensions`: a heatmap and a sankey need two, a gantt a name and
two dates. In bars, line, area and radar a second dimension makes the series: a line for each
country. With SQL that is `splitCol`, the column whose values are the series.

| type | map |
|---|---|
| bar, donut, pie, funnel, progress, stages, waterfall | `{labelCol, valueCol, colorCol?}` |
| histogram | none: only a dataset with ONE number field in `range` and one metric |
| bars, radar | `{labelCol, splitCol?, series: [{name, col}]}` |
| combo | `{labelCol, series: [{name, col}]}` |
| line, area | `{xCol, splitCol?, series: [{name, col}]}` |
| trend | `{xCol, valueCol, comparisons?: [{col, label?}]}`, where xCol is a date |
| kpis | `{items: [{label, col, subCol?, deltaCol?, invert?, comparisons?: [{col, label?}]}]}` |
| gauge | `{valueCol, maxCol?}` |
| scatter | `{xCol, yCol, sizeCol?, labelCol?, colorCol?}` |
| heatmap | `{xCol, yCol, valueCol}` |
| calendar | `{xCol, valueCol}`, where xCol is a day |
| map_br | `{labelCol, valueCol}`, where labelCol is a state of Brazil: SP, São Paulo or 35. With `style.region: "SP"` it is a municipality of that state: Campinas, Campinas - SP or 3509502 |
| map_points | `{latCol, lngCol, labelCol?, valueCol?}`, in degrees, or `{postalCol, labelCol?, valueCol?}` with a CEP, when the installation has a table of them |
| treemap, sunburst | `{levels: [col, …], valueCol}`, from the largest group to the smallest |
| sankey | `{labelCol, toCol, valueCol}`: from, to and how much |
| boxplot | `{labelCol, valueCol}`. Each row is one number: group by something else too, such as the order |
| gantt | `{labelCol, startCol, endCol, colorCol?}` |
| table | `{columns: [{key, label}]}`, or nothing for every column of the result |
| list | `{titleCol, subCol?, rightCol?}` |

## display.style

How it looks, never which data. For all: `title`, `unit`, and
`format` `{kind, currency?, decimals?, compact?, prefix?, suffix?, scale?, unit?, date?}`. `kind` is
number, currency, percent, duration (with `unit`: milliseconds, seconds, minutes, hours or
days) or date (with `date`: short, medium, long, weekday, day_month, month, month_long,
quarter or year). `scale` multiplies: 0.01 shows cents as an amount. `formats: {col: format}`
is for one column each.

- **table, pivot, kpis, trend**: `conditions`, a list. In a pivot and in a model `col` is the
  name of the metric.
  - `{col, kind: "rule", op, value, tone: pos|warn|neg|neutral, label?}` colors what follows
    the rule. `op` is =, !=, >, >=, <, <=, between (with `to`), contains, is_null or
    is_not_null. `valueCol` compares with another column instead of `value`, and `card: ulid` with the
    number of another widget (not with between nor contains). The first rule that fits wins. `label` says what the color means, such as "Below target".
  - `{col, kind: "scale", scale: intensity|good_bad, min?, max?, middle?, invert?}` (table,
    pivot) colors all of them by their size.
  - `{col, kind: "bar", min?, max?}` (table, pivot) draws a bar in the cell.
- **bar, bars, line, area, combo, scatter**: `goals: [{value, label}]`, or `{col, label}` for a
  metric of the query, which is then a line and not one more series. `trendLine: true`.
  `axes: {x, y, min, max, zero, scale, ticks}`: the titles, the range, `zero: false` to begin near
  the least number, `scale: "log"` for numbers above zero, or `scale: "power"` (the square root) for any, when they
  are not in a stack.
- **kpis, trend, gauge, progress, table**: `goals` too. `of` says which number of kpis or which
  column of a table it is for, and a table gets a column with how much of the goal each row is.
  A goal without a `label` is called "Goal": readers never see the name of its column.
- **kpis**: `mix: {formula: "revenue / spend", cards: {spend: ulid}, label, format}` in `style` makes
  one number with the ones of up to 10 other widgets, by the names given in `cards` and the metrics
  of this one. It has no `goals`.
- In a widget of a model without `steps`, `{set: ulid, label}` is a goal of the organization, from `list_goals`:
  each year, month or day of the query gets its own number. It is for the metric that the goal is
  of, and is left out when the query is not by one of those periods.
- `{card: ulid, label}` is the number of another widget, a kpis or a gauge, as each reader sees it there.
  Visitors only get it when that widget is on the same published dashboard. At most 5 other widgets for each
  one, with the ones of `zones` and `conditions`.
- A **gauge** of one metric and no dimensions takes `goal` beside `query`: `{set, unit: year|month|day}`
  for the period of today, or `{field, from, to, target, kind?: reach|limit|minimum}` for fixed
  dates. It says how much was expected by now, and where the pace leads.
- **line, bars**: `byYear: true` draws each year as a series, with the same months together. The
  query needs a date by day, week, month or quarter, and rows of more than one year.
- **bar, bars, line, area, combo, donut, pie, funnel**: `tooltip: [col, …]`, at most 8, are numbers
  that appear only when somebody points at the chart.
- **bars, line, area, combo**: `panels: true` draws each series in its own chart, on its own scale.
- **list**: `template`, at most 2,000 characters of Markdown, writes each item with the columns of the
  result, as in `**{{"{{"}}#{{"}}"}}.** {{"{{"}}customer{{"}}"}}: {{"{{"}}revenue{{"}}"}}`. `#` is the place in the list.
- **bars, area**: `percent: true` makes 100% of each category.
- **waterfall**: `order: [label, …]`, `totalLabel`, `invert` (going up is bad). `order` works in every
  chart with labels.
- **map_br, map_points**: `region` is the abbreviation of a state for its municipalities, `SP-micro` for
  its microregions, `BR-micro` for the ones of the country, `world` for the countries, or the ULID of a map of the organization. Without it the map has the states of
  Brazil, and one of points shows the world when some point is out of Brazil.
- **map_points**: `cells`, from 10 to 100, puts the points together in that many squares across the
  map, with the sum of their numbers or how many they are.
- **heatmap, calendar, map_br, map_points**: `scale: intensity|good_bad`, `middle`, `min`, `max`, `invert`.
- `legend: auto|bottom|right|off` and `showValues`.

- **trend**: `variant: "kpi"` (a card with the last value, how much it moved and a small
  chart), `spark: line|area|none`, `accent` (the color of the small chart, of CSS; `var(--c-1)` to `var(--c-6)`
  follow the dark mode), `caption`, `info`, `invert` (going up is bad).
- **kpis**: `variant: "boxed"`, `columns` 1 to 6, `emptyText`, `invert` (going up is bad).
- **stages**: steps in order, with what changes between them. `annotate` is
  `ratio|pct|delta|off`, one for all or a list with one for each gap; `stageNotes` has a
  text for each gap; `widthMode: ladder|value`; `indentPct` 0 to 20.
- **table**: `groupBy`, `totals: [col]`, `grandTotal`, `align: {col: left|right}`, `grid: {freeze: 0 to 5
  columns, stripes, numbers, wrap, list (each row as a card), widths: {col: 48 to 800 pixels}}`. A column whose format has
  `kind: image` holds the https address of a picture.
- **bars**: `stacked`, `horizontal`. **gauge**: `min`, `max`, `zones: [{upTo, tone}]` in ascending order.
  Instead of `upTo`, `share` is a part of the end of the gauge (0.7 is 70% of the goal), `col` a column of the
  answer and `card` another widget.
- **combo**: `comboRoles: {col: bar|line}`, `dualAxis`.
- Where there are several items or series: `colors: ["var(--c-1)", …]`.

## display.drill

What a click does: `{enabled, mode: filter|dashboard|url|levels|none, emit: [{from, as}], target}`.
`levels: ["state", "city"]` goes with `mode: "levels"`: each click opens the next one.
`columns: {col: {mode: filter|dashboard|url, emit, target}}` is for the click on one column of
a table, with `mode: "none"` when the rest of it does nothing.
With kind=sql, `emit` is required: nobody knows the columns before the query runs.

## display.points

The menu of a number, for kind=model and kind=pivot: `{by: ["product", {field, bucket}],
records: ["day", "customer"], outside: [filter|records|by|zoom]}`. `by` is what it can be broken
down by, `records` the fields of the rows behind it. Without them members get the fields of the
model. `outside` is what visitors of public links and embeds may do, and nothing when absent.
A question with `steps`, `columns` or `measures` has neither this nor `drill.levels`.
