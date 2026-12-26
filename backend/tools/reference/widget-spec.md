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
`params` as `{name, type, default?, required?}`, with type string, number, date or
date_range. One that is declared and not used, or used and not declared, is refused. Needs
`dataSourceUlid`.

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

Leave `map` out to let the server choose from the columns of the result.

| type | map |
|---|---|
| bar, donut, funnel, progress, stages | `{labelCol, valueCol, colorCol?}` |
| histogram | none: only a dataset with ONE number field in `range` and one metric |
| bars, combo | `{labelCol, series: [{name, col}]}` |
| line, area | `{xCol, series: [{name, col}]}` |
| trend | `{xCol, valueCol, comparisons?: [{col, label?}]}`, where xCol is a date |
| kpis | `{items: [{label, col, subCol?, deltaCol?, invert?, comparisons?: [{col, label?}]}]}` |
| gauge | `{valueCol, maxCol?}` |
| scatter | `{xCol, yCol, sizeCol?, labelCol?, colorCol?}` |
| table | `{columns: [{key, label}]}`, or nothing for every column of the result |
| list | `{titleCol, subCol?, rightCol?}` |

## display.style

How it looks, never which data. For all: `title`, `unit`, and
`format` `{kind: number|currency|percent, currency?, decimals?, compact?}`.

- **trend**: `variant: "kpi"` (a card with the last value, how much it moved and a small
  chart), `spark: line|area|none`, `accent` (a color of CSS; `var(--c-1)` to `var(--c-6)`
  follow the dark mode), `caption`, `info`, `invert` (going up is bad).
- **kpis**: `variant: "boxed"`, `columns` 1 to 6, `emptyText`, `invert` (going up is bad).
- **stages**: steps in order, with what changes between them. `annotate` is
  `ratio|pct|delta|off`, one for all or a list with one for each gap; `stageNotes` has a
  text for each gap; `widthMode: ladder|value`; `indentPct` 0 to 20.
- **table**: `groupBy`, `totals: [col]`, `grandTotal`, `align: {col: left|right}`.
- **bars**: `stacked`, `horizontal`. **gauge**: `min`, `max`, `zones`.
- **combo**: `comboRoles: {col: bar|line}`, `dualAxis`.
- Where there are several items or series: `colors: ["var(--c-1)", …]`.

## display.drill

What a click does: `{enabled, mode: filter|dashboard|url, emit: [{from, as}], target}`.
With kind=sql, `emit` is required: nobody knows the columns before the query runs.
