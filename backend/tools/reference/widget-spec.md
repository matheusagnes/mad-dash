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
`params` as `{name, type, default?, required?}`, with type string, number or date. One that
is declared and not used, or used and not declared, is refused. Needs `dataSourceUlid`.

## kind = model

```json
{
  "query": {
    "dimensions": [{ "field": "ordered_at", "bucket": "month" }],
    "metrics": ["revenue"],
    "filters": [{ "field": "ordered_at", "op": "last_days", "value": 90 }],
    "orderBy": [{ "ref": "ordered_at", "dir": "asc" }],
    "limit": 100
  },
  "display": { "type": "line", "style": {} }
}
```

`field` and the names of metrics are the ones of the DATASET (see `get_dataset`), never
columns of a table. A date takes `bucket`: day, week, month, quarter or year. Needs
`datasetUlid`. `map` may be left out.

Filters are `{field, op, value}`, and all of them have to hold. `op` is one of:
{{.Ops}}. `in` and `not_in` take a list, `between` takes two values, `is_null` and
`is_not_null` take none. On a metric, only {{.MetricOps}}.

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

Needs `datasetUlid`. 1 to 3 rows, up to 2 columns, 1 to 5 values.

## display.type

{{.Types}}. There are no others.

## map, for each type

Leave `map` out to let the server choose from the columns of the result.

| type | map |
|---|---|
| bar, donut, funnel, progress, stages | `{labelCol, valueCol, colorCol?}` |
| bars, combo | `{labelCol, series: [{name, col}]}` |
| line, area | `{xCol, series: [{name, col}]}` |
| trend | `{xCol, valueCol}`, where xCol is a date |
| kpis | `{items: [{label, col, subCol?, deltaCol?}]}` |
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
- **kpis**: `variant: "boxed"`, `columns` 1 to 6, `emptyText`.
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
