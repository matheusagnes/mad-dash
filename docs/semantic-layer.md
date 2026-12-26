# Semantic layer (Models)

A **model** (dataset) is a JSON definition that describes tables, joins, fields and
metrics on top of a connected data source. A widget of kind `model` or `pivot` names the
model by its `datasetUlid` and then picks **dimensions and metrics by name**; mad-dash
compiles the SQL per engine — all seven of them, see
[connectors.md](connectors.md). The client never sees or sends SQL.

This document is the reference for the definition format and the calculated-field
expression language.

> **Models live in git too.** Everything described here can be exported as human-readable
> YAML, reviewed in a pull request, validated on a CI runner with no database, and applied
> to another environment in one transaction — see
> [models-as-code.md](models-as-code.md).

## Definition shape

```jsonc
{
  "primary": "o",                          // alias of the primary table
  "tables": [
    { "alias": "o", "name": "orders", "key": "id" },            // key optional (see fan-out)
    { "alias": "c", "name": "customers", "schema": "public",    // schema optional
      "key": ["tenant_id", "id"] },                             // composite keys allowed
    { "alias": "i", "name": "order_items", "key": "id" }
  ],
  "joins": [
    { "left": "o", "right": "c", "type": "left",                // left | inner (default left)
      "cardinality": "one",                                     // one | many (see fan-out)
      "on": [ { "left": "customer_id", "right": "id" } ] },     // ANDed column pairs
    { "left": "o", "right": "i", "cardinality": "many",
      "on": [ { "left": "id", "right": "order_id" } ] }
  ],
  "fields": [
    // column-backed field
    { "name": "order_date", "label": "Order date", "type": "date",
      "table": "o", "column": "created_at" },
    { "name": "country", "type": "string", "table": "c", "column": "country",
      "semanticType": "country",                                // presentation intent
      "description": "Where the order was delivered" },         // for people and the assistant
    { "name": "amount", "type": "number", "table": "o", "column": "amount",
      "semanticType": "currency", "formatOptions": { "currency": "BRL" } },
    // a day in a text as 31/12/2026, and a value inside of a JSON column
    { "name": "due_day", "type": "date", "table": "o", "column": "due", "read": "dmy" },
    { "name": "city", "type": "string", "table": "o", "column": "address", "path": "delivery.city" },
    // calculated field (expression references other FIELDS, never raw columns)
    { "name": "amount_net", "type": "number",
      "expression": "amount - coalesce(discount, 0)" }
  ],
  // conditions with a name, for metrics and questions to share (see Segments)
  "segments": [
    { "name": "active_customer", "label": "Active customer",
      "description": "Bought something and did not cancel",
      "filter": [ { "field": "status", "op": "=", "value": "active" } ] }
  ],
  "metrics": [
    { "name": "revenue", "label": "Revenue", "agg": "sum", "field": "amount_net" },
    { "name": "orders_count", "agg": "count", "field": "*" },       // "*" only with count
    // filtered metric → portable conditional aggregation AGG(CASE WHEN cond THEN expr END)
    { "name": "revenue_br", "agg": "sum", "field": "amount_net",
      "filter": { "field": "country", "op": "=", "value": "BR" } },
    // several conditions: `filters` is the list form, ANDed. Both spellings are
    // accepted on the wire and normalized to the list (YAML exports use `filters`).
    { "name": "revenue_br_paid", "agg": "sum", "field": "amount_net",
      "filters": [ { "field": "country", "op": "=", "value": "BR" },
                   { "field": "status",  "op": "=", "value": "paid" } ] },
    // a condition may be a segment
    { "name": "active_customers", "agg": "count", "field": "*",
      "filters": [ { "segment": "active_customer" } ] },
    // metric made of others → calculated again in every group, subtotal and total
    { "name": "ticket", "expression": "revenue / orders_count",
      "semanticType": "currency", "formatOptions": { "currency": "BRL" } }
  ]
}
```

### Rules

- **Identifiers** (aliases, table/schema/column names, field and metric names) must
  match `^[A-Za-z_][A-Za-z0-9_]{0,63}$`. A table `name` may be schema-qualified with
  exactly two segments (`schema.table`).
- **Join graph** must be connected and acyclic starting from `primary`; joins may only
  reference declared aliases. Join types: `left`, `inner`.
- **Fan-out metadata** (both optional, both additive): `joins[].cardinality` is `one`
  or `many`, `tables[].key` is a column name or a list of up to 8 distinct columns.
  See [Joins and fan-out](#joins-and-fan-out).
- **Field types**: `string`, `number`, `date`, `datetime`, `boolean`.
- A field is either column-backed (`table` + `column`) or calculated (`expression`) —
  never both.
- A column may hold something else than its type says: see [Reading a column](#reading-a-column).
- **Semantic types** (optional, presentation only — they never change the SQL):
  `currency`, `percent`, `quantity`, `duration` over a `number` field; `country`, `url`, `email`,
  `identifier` over a `string` field. The pairing is enforced: `currency` on a string
  column is a 422, not a silent no-op. `formatOptions` (`currency` ∈ BRL/USD/EUR,
  `decimals` 0–6, `compact`, `prefix`, `suffix`, `scale`, `unit`) requires a numeric semantic type, and `currency` requires
  `semanticType: "currency"`. See [Semantic types](#semantic-types).
- **Metric aggregations**: `sum`, `avg`, `count`, `min`, `max`, `countDistinct`.
  `field: "*"` is reserved for `count`. Aggregation lives *only* in metrics — using an
  aggregate function inside a field expression is rejected with a pointer to metrics.
- Unknown references fail with `dataset.unknown_field` and a "did you mean" suggestion
  (Levenshtein distance ≤ 3).

### Reading a column

`read` is how the values of the column are written, for a field of another type than the column:

| `read` | For | Written as |
|---|---|---|
| `epoch`, `epoch_ms` | `date`, `datetime` | seconds or milliseconds since 1970, in UTC |
| `iso` | `date`, `datetime` | `2026-12-31`, or `2026-12-31 23:59:59`, with a `T` or a `Z` too |
| `dmy` | `date`, `datetime` | `31/12/2026`, with any separator, and `31/12/2026 23:59:59` |
| `mdy` | `date`, `datetime` | `12/31/2026` |
| `ymd` | `date`, `datetime` | `20261231` |
| `decimal_point` | `number` | `1234.56` |
| `decimal_comma` | `number` | `1.234,56` |

- What is not written like that is null in every database, and never the end of the question: an empty
  text, `00/00/0000`, a day that does not exist as `31/02/2026`, an hour as `25:61:00`, `N/D` or
  `1.2.3` in a number, and a document that is not JSON. The editor tells how many of the first
  values it could not read, which is how to notice that days and months were changed for each other.
- A date may have no time, or hours and minutes without the seconds. ClickHouse has no days before
  1900 nor after 2299, and gives null for them.
- PostgreSQL checks a document in a column of text at every reading, up to 8 levels inside of each
  other. Keep large ones in a `jsonb`.
- An `iso` moment with the difference of another zone (`+03:00`) is null, and not another moment.
- A filter on such a field reads every row, because the indexes of the database are on the text.

`path` leads to a value inside of a JSON document, with a dot between the keys and at most 6 of them.
The type of the field says what is there: a text, a number, a boolean, or a date as `iso` unless `read`
says another. The column may be of a JSON type or a text. A list has no path inside of it. Firebird
has no functions for JSON, and says so.

In the studio both are in the list of fields of a model: the type of a column of text or numbers is a
menu, and its last choice opens the document and shows what is inside of the first values.

### Query-time behavior

Only the tables actually needed by the requested dimensions/metrics/filters are joined
(the join planner prunes unused branches, then compiles a fan-out-safe aggregation for
the metrics a to-many join would otherwise double count — see
[Joins and fan-out](#joins-and-fan-out)). Every generated query gets a forced `LIMIT`. Compilation happens on a *headless*
connection per dialect — the compiler physically cannot execute anything against your
database while building SQL.

## Joins and fan-out

### The problem

Joining `orders` to `order_items` repeats every order **once per item**. An order worth
120.50 with two items contributes 241.00 to a plain `sum(orders.total)` over the joined
row set. The query succeeds, the chart renders, and the number is simply wrong — this is
the classic *fan-out* (or "join duplication") error, and it always inflates.

### The declaration

Two optional keys describe the shape of the data well enough for the compiler to fix it:

| key | meaning | default when absent |
| --- | --- | --- |
| `joins[].cardinality` | how many rows of the join's **right** alias exist per row of its **left** alias — `one` or `many` | `many` (the safe assumption), but treated leniently: see *Backwards compatibility* |
| `tables[].key` | the column (or columns) that uniquely identify one row of that alias | none — the alias cannot be deduplicated |

A cardinality is only trusted in the direction it was declared. If the join graph is
rooted so that an edge is walked backwards (`primary` sits on its right side), the
compiler conservatively assumes `many`: a 1:N relationship says nothing about how many
rows the reverse direction yields. Over-declaring is never wrong, only slower.

A genuine many-to-many relationship is not expressible as a single join — model its
bridge table explicitly, which is how it is stored anyway.

### What the compiler does

For one query, an alias is **multiplied** when the pruned join plan contains a to-many
edge whose child is not on that alias's own path from `primary`. A metric is at risk
when it reads a multiplied alias *and* its aggregate inflates under duplication —
`sum`, `avg`, `count` (including any calculated field or filtered metric over those
columns, and `count(*)`, which counts rows of the primary table). `count(distinct …)`,
`min` and `max` are duplication-immune and are never touched.

When at least one metric is at risk, the joined row set moves into a derived table that
numbers the rows of each dedup partition, and the outer aggregation counts only the
first of each:

```sql
select "__md_fan"."d0" as "d0",
       sum(case when "__md_fan"."__md_rn_0" = 1 then "__md_fan"."e0" end) as "m0",
       max("__md_fan"."e1") as "m1"                      -- immune, left unguarded
from (select "i"."product" as "d0",
             "o"."total"   as "e0",
             "o"."total"   as "e1",
             row_number() over (partition by "i"."product", "o"."id") as "__md_rn_0"
      from orders as "o"
      left join order_items as "i" on "o"."id" = "i"."order_id") as "__md_fan"
group by "__md_fan"."d0"
limit 1001
```

The partition is the query's group-by dimensions plus the key columns of the fanned
alias, so each source row is counted **once per group** — the symmetric-aggregate
semantics every BI tool converges on: revenue by product attributes the whole order to
each of its products, while the grand total counts it once.

Notes:

- Deduplication is idempotent. On a row set that was never duplicated every partition
  holds a single row, so the guard cannot change a correct number — only cost a
  subquery. That is why the compiler is free to be conservative.
- Metrics **at the query grain** (typically the to-many side itself: `sum(items.qty)`)
  are not multiplied and pay nothing.
- A metric reading several multiplied aliases is deduplicated by all their keys at
  once. A metric that *mixes grains* in one expression (`sum(orders.total - items.qty)`)
  is ill-defined whatever a compiler does with it — it deduplicates at the multiplied
  alias. Express it as two metrics instead.
- A query where nothing is at risk compiles to exactly the SQL it did before this
  existed — same text, same bindings. The extra subquery is never paid speculatively.
- Window functions carry the shape on every supported engine (PostgreSQL 8.4+,
  MySQL 8.0+, SQLite 3.25+, SQL Server 2005+, ClickHouse 21.x+). SQL Server is the one
  that refuses a bare `OVER (PARTITION BY …)` for `ROW_NUMBER`, so its dialect appends
  `ORDER BY (SELECT NULL)`.

### Missing key

If an at-risk alias declares no `key`, the compiler cannot deduplicate it:

- when the to-many join was **explicitly declared**, the query fails with
  `semantic.fanout_key_missing` (422). `details.alias` names the alias that needs a key,
  `details.fannedBy` the joins repeating it. Returning an inflated number instead would
  be a lie about data whose shape the model already described.
- when **nothing was declared** (a model written before this metadata existed), the
  query keeps its historical shape and reports the `fanout` advisory.

### Trust signal

Dataset previews and model/pivot widget renders report it in `meta`:

```jsonc
{ "fanoutSafe": true, "dedupedAliases": ["o"] }
```

`fanoutSafe` is `false` only when a to-many join can still inflate the numbers. The
model builder renders it as a badge next to the preview, and warns inline on the Joins
tab while a repeated table has no key.

### Backwards compatibility

Both keys are additive: a definition that omits them normalizes, hashes and compiles
byte-identically to before they existed, and keeps the `fanout` advisory it always had.
Only a query over an **explicitly declared** to-many join can newly fail. The model
builder fills both in from introspection — the right-side match covering a primary key
or a unique index suggests `one`, the table's primary key prefills `key` — and stores
only what the user confirms.

## Calculated-field expressions

Expressions are written against **model field names** (never raw columns) and compiled
per engine. The grammar is deliberately small: there is no `SELECT`, no semicolon, no
comment syntax — subqueries and multi-statement payloads are unrepresentable.

### Grammar

| Category | Syntax |
|---|---|
| Literals | numbers (`42`, `3.14`), strings (`'BR'`), `true`, `false`, `null` |
| Arithmetic | `+  -  *  /  %` (unary `-` too). `/` compiles with a divide-by-zero guard: `x / 0` yields `NULL`, never an error |
| Comparison | `=  !=  <>  <  <=  >  >=` — non-chaining (`a = b = c` requires parentheses) |
| Logic | `and`, `or`, `not` |
| Null tests | `expr is null`, `expr is not null` |
| Membership | `expr in (a, b, …)`, `expr not in (…)` |
| Pattern | `expr like 'B%'`, `expr not like …` |
| Conditional | `case when cond then expr [when …] [else expr] end` (searched case only) |
| Grouping | `( expr )` |

### Function allowlist

| Function | Arity | Notes |
|---|---|---|
| `coalesce(a, b, …)` | 2–32 | first non-null |
| `nullif(a, b)` | 2 | |
| `abs(x)` | 1 | |
| `round(x [, digits])` | 1–2 | |
| `floor(x)` / `ceil(x)` | 1 | |
| `lower(s)` / `upper(s)` / `trim(s)` | 1 | |
| `length(s)` | 1 | |
| `concat(a, b, …)` | 2–32 | `NULL` in → `NULL` out on every engine |
| `substr(s, start [, len])` | 2–3 | |
| `cast(expr as type)` | — | `type` ∈ `number`, `text`, `date` |
| `replace(s, from, to)` | 3 | |
| `text_before(s, part)` / `text_after(s, part)` | 2 | around the first place of `part`: `text_after(email, '@')` is the domain. Without it, all of the text is before, and `NULL` after |
| `left(s, n)` / `right(s, n)` | 2 | |
| `contains(s, part)` / `starts_with(s, part)` / `ends_with(s, part)` | 2 | `true` or `false`; upper and lower case are the same |
| `sign(x)` / `sqrt(x)` / `exp(x)` / `ln(x)` / `log10(x)` | 1 | `NULL` where there is no answer, as in `sqrt(-1)` and `ln(0)` |
| `power(x, y)` | 2 | |
| `greatest(a, b, …)` / `least(a, b, …)` | 2–32 | `NULL` in → `NULL` out on every engine |
| `extract(unit, expr)` | — | `unit` ∈ `year`, `quarter`, `month`, `week` (ISO), `day`, `weekday` (1 is Monday), `hour`, `minute`, `second` (integer result) |
| `date_diff(unit, a, b)` | — | `unit` ∈ `day`, `month`, `year`; calendar boundaries crossed — identical semantics across engines |
| `date_trunc(unit, d)` | — | the first day of the `week`, `month`, `quarter` or `year`; weeks begin on Monday |
| `date_add(unit, n, d)` | — | a date; a month after January 31 is the last day of February |
| `today()` | 0 | the day it is in the time zone of the organization |

A field with date and time that is written directly inside one of the functions of dates is
read in the time zone of the organization, as in [Date bucketing](#date-bucketing). SQLite
has no time zones, so there it is read in UTC. A copy or rollup of a model that uses
`today()` answers only on the day it was made.

Anything else is rejected at the exact position (`line`/`col`). Aggregates
(`sum`, `avg`, `count`, `median`, `string_agg`, …) are rejected with a message telling
you to define a metric instead.

Calculated fields may reference other calculated fields (chains up to **5 levels**
deep, cycles rejected). Expressions are validated both on save *and* on render.

### Expression limits

| Limit | Value |
|---|---|
| Expression length | 2000 chars |
| AST nodes | 200 |
| Nesting depth | 12 |

All literals travel as PDO bindings — nothing you type is ever spliced into SQL text.

## Metrics and filtered metrics

A metric is `agg(field)`. With a `filter`, it compiles to the portable conditional
aggregation `AGG(CASE WHEN cond THEN expr END)` (not `FILTER (WHERE …)`, which SQLite
and MySQL lack) — so "revenue in Brazil" and "revenue total" can live side by side in
one query.

| `agg` | What it is |
|---|---|
| `sum`, `avg`, `min`, `max` | |
| `count`, `countDistinct` | `count` also takes `*`, for the rows |
| `median` | the value in the middle, or halfway between the two in the middle |
| `percentile` | with `percentile`, a number between 0 and 100: `90` is the value that 90% of the others do not pass, in proportion between the two nearest |
| `stddev`, `variance` | of a sample (divided by n − 1); empty with one value only |

All of them are exact on the seven engines. Where an engine has no function for one, or
only an approximate one, the query puts the values in order and calculates it.

Each metric has [a page](metrics.md) with its owner, its badge and its chart.

In the studio this is the section "Only the rows where…" of the metric editor: *sum if*
and *count if* are a sum or a count with a condition.

### Segments

A segment is a condition with a name: "active customer", "large order". It is written once,
in the **Segments** tab of the model, and used by name:

- **in a metric**, as one of its conditions;
- **in the filter of a question or a widget**, where it is one choice, without operator or
  value: `{ "segment": "active_customer" }` in the `filters` of the query or of the pivot;
- **by agents and the assistant**, who receive the segments of a model with their
  descriptions, and use them in the same way.

The conditions of a segment are the ones of the [filters](#filter-operators), and all of
them have to be true. They are about fields, not about metrics nor other segments. A model
has up to 50.

Changing the conditions of a segment changes every metric and widget that uses it. Before
saving, the editor [lists them and asks](history-and-glossary.md#what-asks-first). Another label or description changes no number, so
it does not ask. In the API, `GET /api/v1/lineage/datasets/{ulid}/usage` answers who uses
each one. Removing a segment removes the metrics made with it too, with the same warning.

A dashboard filter does not take a segment, and there is no "not in the segment": write the
opposite condition as another one.

### Metrics made of others

A metric with an `expression` instead of `agg` and `field` is calculated with other
metrics, by name, after each of them was put together:

| Metric | Expression |
|---|---|
| Average ticket | `revenue / orders` |
| Margin | `(revenue - cost) / revenue` |
| Share of the total | `revenue / total(revenue)` |
| Only with enough data | `case when orders >= 10 then ticket end` |

- It is **calculated again** for each group, subtotal and total. Nothing adds up or
  averages its values.
- A division by zero is empty, never an error, and a division of two counts has decimals on
  every engine.
- `total(x)` is what `x` is worth over all the rows of the question, with its filters and
  its joins and without its groups. A limit and a condition on a metric do not change it.
- The syntax is the one of [expressions](#grammar) with numbers and conditions only:
  `+ - * / %`, comparisons, `and`, `or`, `not`, `is null`, `in`, `case`, `abs`, `ceil`,
  `coalesce`, `floor`, `nullif` and `round`. An aggregate function is refused: make a
  metric with it, and use that one.
- It may read others that are made of others, up to 5 levels. One that leads back to itself
  is refused, and the message has the whole way: `a → b → a`.
- With a relation that repeats rows, each metric it reads counts each of its rows once (see
  [Fan-out](#joins-and-fan-out)).
- A condition on it goes to `HAVING`, like one on any other metric.

`POST /api/v1/datasets/{ulid}/preview` takes a `definition` with the `query`, and answers as
the model will be once it is saved. The metric editor uses it to show the value while
somebody writes. It needs the right to edit the model.

### Calculations over the answer

`calculations`, inside `query` or `pivot`, adds columns that are made from the answer:

```json
{
  "dimensions": [{ "field": "ordered_at", "bucket": "month" }],
  "metrics": ["revenue"],
  "calculations": [
    { "name": "last_year", "label": "Last year", "metric": "revenue", "kind": "previous", "back": 1, "unit": "year" },
    { "name": "so_far", "label": "So far this year", "metric": "revenue", "kind": "running_total", "restart": "year" }
  ]
}
```

| `kind` | What it is | Options |
|---|---|---|
| `previous` | The value of a period before | `back` (1 to 1000) with `unit` (`day` to `year`); neither is the period just before |
| `change`, `change_percent` | How much it changed since then. The percentage is a fraction: `0.12` is 12% | the same |
| `running_total` | Accumulated along the date | `restart`: back to zero in each `week`, `month`, `quarter` or `year` |
| `moving_average` | Of the period and the ones before it | `periods`, 2 or more |
| `share` | A part of the total | `within`: some of the dimensions, to be a part of each of their groups |
| `rank` | The position. Equal values have the same one, and the next is skipped | `within`; `ascending: true` puts the lowest first |

- They are the same on every engine: the database answers one or more questions with groups,
  and the server puts them together by date.
- **The dates are the ones of the calendar.** A month without data is compared as empty, and
  never with the one next to it. In an average it is a zero for a metric that adds up, and
  left out for any other.
- **What the filters leave out still counts** where it has to: the first month of a chart is
  compared with the one before it, and what is accumulated in the year begins in January.
- The last days of a longer month are compared with the last one of a shorter month. Weeks
  are compared with 4, 13 or 52 weeks before, so that they begin on the same day.
- **Without a dimension with a date** the comparison is of the whole number, and the filter
  on a date moves: `month-to-date` against the same days of the month before, `last-7-days`
  against the 7 before them, whole months against as many. `date` says which one, when there
  are filters on more than one date. Without any, the comparison is empty and the answer has
  the warning `comparison_without_period`. A period inside the SQL of a model does not move.
- Conditions on a metric and the limit leave rows out of the answer, and not out of the
  total of a share nor out of the ranking.
- `orderBy` takes the name of a calculation. Totals and subtotals are calculated again, and
  are empty where there is nothing to say, as the total of the positions.
- **In a table that is read by pages**, every group is calculated before the reader's order
  and conditions apply, so the numbers of a row are the same on any page and in a file. A
  condition of the reader hides rows, and the shares and positions are still of all of them.
  Then the total row leaves out what does not add up.
- At most 20 in a question, over at most `MD_PIVOT_CELLS` groups.

A refusal is `semantic.invalid_calculation`, with `details.reason`:

| `reason` | Why |
|---|---|
| `shape` | Something is missing, unknown or does not go with the kind |
| `name` | Not a name, or already taken by a field or metric |
| `needs_date` | It goes along time, and no dimension has a date |
| `not_additive` | An average or a distinct count cannot be accumulated nor shared out |
| `unit` | Months cannot be compared with some days before |
| `within` | It is not a dimension of the question |
| `date` | There are filters on several dates, and `date` does not say which one |

**Numbers.** In `kpis` and `trend` each calculation goes under its number, in
`comparisons: [{label, value, format, dir?, tone?}]`. `dir` and `tone` come with the changes;
`style.invert` is for numbers where going up is bad. An alert may be on one of them, by the
name `<number>: <comparison>`.

### Questions in steps

`steps` of the `query` is a list of up to five more questions, each about the answer to the one before
it: filter the summary, summarize it again, or keep only the ten largest and add those up.

```jsonc
"query": {
  "dimensions": ["customer", {"field": "day", "bucket": "month"}],
  "metrics": ["revenue"],
  "steps": [
    {"dimensions": ["customer"], "metrics": ["mean"],
     "measures": [{"name": "mean", "agg": "avg", "field": "revenue"}]},
    {"filters": [{"field": "mean", "op": ">", "value": 1000}]}
  ]
}
```

- A step only knows the columns that the one before answers with, by the same names. The same
  field grouped twice gets `day_2` for the second. The metrics of the model are only in the first.
- A step with neither dimensions nor metrics keeps every column of the one before.
- `columns` are calculated fields and `measures` are metrics that only this question has, in any
  step, the first one too. They have the shape of the ones of a model, but a column always has an
  `expression`. A name that is taken is refused.
- All of it is **one query** in the database, in the seven engines. The rows and the columns that a
  person may read are decided where the first step reads its tables. For them a hidden column is a
  name that does not exist, in every step.
- A limit of a step leaves groups out of the ones after it: the sum of the ten largest is of ten.
- `calculations` are only in the last step (`not_last`), and it has to have metrics
  (`nothing_together`). They only move the filters of their own step to an earlier period. When
  the steps before leave periods out, a comparison without the one before is empty, never zero, and
  the block has the notice `cut_before`.
- An average, a distinct count, a percentile or a ratio of several groups does not add up to the
  one of all. Its sum and its average are refused (`summarized_twice`); its lowest, highest and
  median are fine. A sum, a count, and a difference of them can be summarized again, unless a join
  has the same row in two groups.
- The filters and the period of a dashboard are for the first step, which is where the rows are.
- An error has `details.step`, from 1 for the first one in `steps`.

A pivot has the same: `from` in the `pivot` is the question whose answer the table is made from, and
`columns` and `measures` there are its own. A copy of the model and its
[pre-aggregations](caching.md#pre-aggregations) do not answer these questions: they go to the
source.

### Summaries in a formula

A metric of a question can be a formula over summaries, besides the metrics of the model, without making a
metric for each of them first:

```json
{"measures": [{"name": "ticket", "label": "Average order", "expression": "sum(total) / count(*)"}]}
```

`sum`, `avg`, `count`, `count_distinct`, `min`, `max`, `median`, `stddev` and `variance` take a field or an
[expression](#calculated-field-expressions) over the fields, as in
`sum(case when status = 'paid' then total end) / revenue`. `count(*)` is of the rows. Each one follows
the rules of any metric: it does not add up an average, nor count twice what a join repeats. The
metrics of a model do not take them, so that each summary that others use has a name. `min` and `max` also take a date, as in the day of the last
purchase, `max(created_at)`, when they are the whole formula.

### Writing a formula

| Route | What it does |
|---|---|
| `GET /api/v1/formulas/functions` | the functions of the language: `name`, `group`, `arguments`, `units`, what it `gives`, and the kinds of formula it is `in` |
| `POST /api/v1/formulas/check` | takes `kind` (`field`, `metric` or `summary`), `text` and `names`, as `{name, type, metric}`. Answers with the `text` with its spaces and lines in place, the `type` of what it gives, and `problem`, with the `reason`, the `line` and the `col` |
| `POST /api/v1/formulas/draft` | for editors, with the assistant: takes `ask`, in words, and gives a `text` that passed by the same parser. It uses the key of the person or the one that the organization shares, counts as a question of the month, and sends the names, the labels and the types of the fields, and no data |

### Joins in a question

`joins` of the `query`, of any of its steps or of the `pivot` puts other sources next to it, without
changing the model:

```json
{"query": {
  "joins": [{
    "name": "customers", "label": "Customers", "type": "left",
    "source": {"model": "01JA…"},
    "on": [{"left": "customer_id", "op": "=", "right": "id"}]
  }],
  "dimensions": ["customers__city"], "metrics": ["revenue"]
}}
```

- `source` is one of `model`, `widget` (a saved question) or `table`, all of the same connection. Only
  an editor names a table. Its fields get the name of the join before theirs, as in
  `customers__city`, and its metrics are not there: write the ones that the question needs in
  `measures`.
- `type` is `left`, `inner`, `right` or `full`. The rows of the model, of the filters that it always
  has and of the row rules are chosen in each source before they are joined.
- Each side of `on` is an [expression](#calculated-field-expressions) over the fields of its side. `op` is `=`,
  `!=`, `<`, `<=`, `>` or `>=`, and all the conditions have to hold.
- `source` of the `query` itself, as `{"widget": "01JB…"}`, asks a saved question in place of a model. The widget then
  has a `dataSourceUlid` and no `datasetUlid`.

**A join never makes a number larger.** A row that matches many others is one row to the metrics of
its own source: the total of an order with three payments counts once, and so does each payment.
Where a table has no `key`, its rows are numbered before they are joined. A field that comes repeated,
as the total of the country next to each order, is counted once for each row that it is of. The
answer has the tables that were repeated in `meta.dedupedAliases`.

The refusals have the reason in `details.reason`:

| Reason | What to do |
|---|---|
| `source_missing` | the model, the question or the table is not there, or is of another connection |
| `source_broken` | a saved question that it reads cannot be answered any more, as its model changed. The answer does not say which names are missing |
| `source_hidden` | the person may not see something that the question reads |
| `source_cycle` | the question would read its own answer. `details.path` has the names |
| `source_depth` | it reads more than 20 others, or more than 5 inside one another |
| `source_kind` | the answer of that widget is not rows: a pivot table, or calculations over time |
| `source_columns` | that widget is a SELECT that nobody ran before saving it, or whose columns have no name |
| `source_private` | that card is only for one dashboard |
| `join_name`, `join_types` | another join has the name, or the two sides are never equal |
| `join_equality` | one of the conditions has to be `=`: in a `right` or `full` join, and in every join of ClickHouse and BigQuery |
| `join_twice` | one step has only one `right` or `full` join |

The limits of time and of rows are the ones of any question: however many sources it reads, the
database gets one statement.

### Totals of what does not add up

The sum of two averages is not an average. The format of a column has `noSum: true` when its
numbers cannot be added up: averages, minimums, maximums, distinct counts, metrics made of
others, and sums whose rows are in more than one group.

- **Tables** (`display.style.totals`): the browser adds up the other columns, and the server
  sends the totals of these in `totalRow` and `subtotalRows`. They are over the rows behind
  the ones on the screen, so they are left empty when some rows are not shown, or when the
  question has a condition on a metric.
- **Pivots**: the server adds up what adds up. When some measure does not, it asks the
  database for each kind of total that is shown. With a condition on a metric these totals
  are left empty, with the warning `totals_unavailable`.
- Reports and the assistant do not give the sum of such a column.

### Filter operators

Usable in metric filters, widget query filters and dashboard filter bindings:

`=`, `!=`, `>`, `>=`, `<`, `<=`, `in`, `not_in`, `between`, `is_null`, `is_not_null`,
`contains`, `starts_with`, `ends_with`

Values are coerced to the field's declared type; pattern operators escape `%`, `_`
and `\` in the bound value. Conditions on **metric** refs are routed to `HAVING` and
allow the numeric subset only (`=`, `!=`, `>`, `>=`, `<`, `<=`, `in`, `not_in`,
`between`). List operators cap at 200 values; string values at 512 bytes.

## Date bucketing

Dimensions on `date`/`datetime` fields accept a bucket: `day`, `week`, `month`,
`quarter`, `year`.

The contract, identical on every engine: the bucket value is a **real DATE
normalized to the bucket start** — never a pre-formatted string. Weeks start on
**Monday** (ISO) everywhere. Sorting is therefore always chronological, and locale
formatting ("mar/2026" vs "Mar 2026") is the client's job.

| Engine | Implementation sketch |
|---|---|
| PostgreSQL, MotherDuck | `cast(date_trunc('<unit>', expr) as date)` |
| MySQL/MariaDB | `DATE()` / `DATE_SUB(…, INTERVAL WEEKDAY(expr) DAY)` / `MAKEDATE()` + `QUARTER()` |
| SQL Server | `DATEFROMPARTS()`; the week shift avoids `@@DATEFIRST` by counting days from 1900-01-01 (a Monday) |
| SQLite, MongoDB | `date(expr, 'start of month')`, `strftime('%w')`-based Monday shift, etc. |
| ClickHouse | `toDate()` / `toStartOfWeek(expr, 1)` / `toStartOfMonth|Quarter|Year()`. Mode `1` is the Monday-start week (the default mode starts on Sunday); `toDate()` rather than `toStartOfDay()`, which would return a DateTime at midnight instead of a Date. |
| BigQuery | `date_trunc(date(expr), <unit>)`, with `week(monday)` for the week |
| Snowflake | `to_date(date_trunc('<unit>', expr))` — except the week, computed with `DAYOFWEEKISO` arithmetic rather than `date_trunc('week', …)`, because that one obeys the account-level `WEEK_START` parameter and a bucket must not move because a DBA changed a setting |
| Oracle | `trunc(expr, 'IW')`, `'MM'`, `'Q'` and `'YYYY'` |
| Redshift, Trino, Athena, Databricks, Spark, Druid, Vertica | `cast(date_trunc('<unit>', expr) as date)` |
| SAP ASE | `dateadd(month, datediff(month, '19000101', expr), '19000101')`, and days from 1900-01-01 for the week |
| Firebird | `dateadd()` back to the first day, with `extract(weekday from expr)` for the week |

### Organization timezone

An organization may set a **timezone** (an IANA identifier such as
`America/Sao_Paulo`) in Settings. When set, a date bucket converts the column from
**UTC to that zone before truncating**, so "yesterday" means the organization's own
local day rather than the UTC one.

> **Encoded assumption: stored datetimes are UTC.** If a data source already stores
> local time, leave the timezone **unset** — buckets are then computed on the values
> as stored, which is the pre-existing behaviour and remains the default.

### First day of the week and formats

**Settings → Organization** also chooses the day that weeks begin on, how dates are written
(`31/12/2026`, `12/31/2026`, `2026-12-31` or `31.12.2026`) and how numbers are (`1,234.5`, `1.234,5`
or `1 234,5`). What nobody chooses follows the language of who reads, and weeks begin on Monday.

The day of the week changes the numbers: a group by week, the periods such as "this week", the
comparisons, the goals and the copies all follow it. The formats only change how the same number is
written, in the studio, in embeds and public links, in emails, images and PDF files. The rows of a
CSV or a spreadsheet have the plain value, for another program to read.

`PATCH /api/v1/organizations/current` has them in `formats`: `firstWeekday` (0 for Sunday to 6 for
Saturday), `dates` (`dmy`, `mdy`, `ymd`, `dmy-dots`) and `numbers` (`point`, `comma`, `space`: what
is before the decimals). Send them together: one left out follows the language.

### Conversion in each database

| Engine | Conversion | Notes |
|---|---|---|
| PostgreSQL | `(expr at time zone 'UTC') at time zone '<IANA>'` | DST-correct, no server setup. |
| MySQL/MariaDB | `coalesce(convert_tz(expr,'UTC','<IANA>'), convert_tz(expr,'+00:00','<offset>'))` | The named zone is DST-correct but returns **NULL** unless the server loaded its timezone tables (`mysql_tzinfo_to_sql`). The `COALESCE` falls back to the zone's *current* fixed offset so an unloaded server still buckets near-correctly instead of NULLing the column — the fallback does not follow DST transitions. |
| SQL Server | `cast(expr as datetime2) at time zone 'UTC' at time zone '<Windows name>'` | `AT TIME ZONE` only accepts `sys.time_zone_info` (Windows-style) names, so the IANA id is mapped first (`engine/timezone/windows.txt`). An **unmapped** zone falls back to UTC bucketing with a logged notice — an invalid name would make SQL Server raise and take down every dated widget at once. |
| ClickHouse | `toTimeZone(toDateTime(expr,'UTC'), '<IANA>')` | DST-correct with **no server setup**: ClickHouse embeds its own tzdata and a `DateTime` stores an absolute instant (its declared zone is presentation only). The inner `toDateTime(…, 'UTC')` makes the fragment work for `Date` columns too and pins the UTC-storage assumption. |
| BigQuery | `datetime(timestamp(expr), '<IANA>')` | DST-correct with no setup — BigQuery carries its own tzdata and accepts IANA ids directly. `timestamp()` pins the UTC-storage assumption for `DATETIME` columns. |
| Snowflake | `convert_timezone('UTC', '<IANA>', to_timestamp_ntz(expr))` | DST-correct, IANA ids accepted natively. The `to_timestamp_ntz()` wrapper keeps the source and target zones explicit rather than depending on the session's `TIMEZONE` parameter. |
| Oracle | `cast(sys_extract_utc(expr) as date) + case when expr < <change of clocks> then … end / 1440` | The zones of a server are the ones of when it was installed: an Oracle 11 still gives Brazil a summer time. So the changes of the clocks are written in the query, from ten years ago until ten from now. |
| Redshift | `convert_timezone('UTC', '<IANA>', cast(expr as timestamp))` | DST-correct, no server setup. |
| Trino, Athena | `cast(cast(expr as timestamp with time zone) at time zone '<IANA>' as timestamp)` | As right as the zones of the server, in sessions that are always in UTC. |
| Databricks, Spark | `from_utc_timestamp(expr, '<IANA>')` | As right as the zones of the server, in sessions that are always in UTC. |
| Firebird | `dateadd(minute, case when expr < <change of clocks> then … end, expr)` | It has no zones before version 4, so the changes of the clocks are written in the query, from ten years ago until ten from now. |
| Vertica | `cast(expr as timestamptz) at time zone '<IANA>'` | DST-correct, in sessions that are always in UTC. |
| Druid | `time_parse(time_format(expr, '…', '<IANA>'), '…')` | DST-correct, no setup. |
| SAP ASE | `dateadd(minute, case when expr < <change of clocks> then … end, expr)` | It has no zones, so the changes of the clocks are written in the query, as for Firebird. |
| MotherDuck | `timezone('<IANA>', to_timestamp(epoch(expr)))` | DST-correct, no setup. |
| MongoDB | `datetime(expr, (case when expr < <change of clocks> then … end) \|\| ' minutes')` | Its dates are moments in UTC. The questions are answered by SQLite, so the changes of the clocks are written in the query, as for Firebird. |
| SQLite | **not supported — documented no-op** | SQLite ships no timezone database; `datetime(x,'localtime')` would silently use the *server's* zone, not the organization's, and is wrong for historical dates. Buckets on a SQLite source always use the values as stored, whatever the organization's timezone is. |

Changing the timezone re-keys the query cache (the effective zone is part of every
render's cache key), so buckets never come back from the previous zone.


### What comes around, and ranges of numbers

Other buckets group by something that is not a period of the calendar. Their values are
numbers, so they sort as people expect in every language, and the format of the column
says how to write them:

| `bucket` | Of | Value |
|---|---|---|
| `hour` | a `datetime` | the hour of each day, a moment |
| `hour-of-day` | a `datetime` | 0 to 23 |
| `day-of-week` | a date | 1 for Monday to 7 for Sunday |
| `month-of-year` | a date | 1 to 12 |
| `range` | a number | where the range begins: with `step: 10`, 20 is from 20 until before 30 |

Without a `step`, the server reads the lowest and the highest number of the card, with its
filters and the rules for rows, and chooses a round one for about ten ranges: 1, 2, 2.5 or 5
times a power of ten. A **histogram** is a chart of one number in ranges and one metric, and
follows the same rule. It draws the ranges without rows as empty.

A calculation that goes along time needs a period of the calendar. Grouped by the day of the
week, or by the month of the year, a comparison is about the filter on the date, as in a
question without dates.

## Semantic types

A field's `type` says how the value is **stored**; `semanticType` says what it
**means**, and drives formatting only — the compiled SQL is byte-identical with or
without it.

| Intent | Requires `type` | Rendering |
|---|---|---|
| `currency` | `number` | Locale currency (`formatOptions.currency` ∈ `BRL`, `USD`, `EUR`) |
| `percent` | `number` | Value read as a **ratio**: `0.42` → `42%` |
| `quantity` | `number` | Plain formatted number |
| `duration` | `number` | A time: `5400` → `1 h 30 min` (`formatOptions.unit` ∈ `milliseconds`, `seconds`, `minutes`, `hours`, `days`; seconds without one) |
| `url` | `string` | Table cells become links — `http(s)` only, `rel="noreferrer noopener"` |
| `email` | `string` | Table cells become `mailto:` links (single, well-formed address only) |
| `country` | `string` | No visual change in v1 (reserved for maps) |
| `identifier` | `string` | No visual change in v1 |

`formatOptions` (numeric intents only): `currency` (requires `semanticType: "currency"`),
`decimals` (0–6), `compact` (`3142` → `3,1 mil`), `prefix` and `suffix` (up to 12 characters), `scale`
(a multiplier: `0.01` for cents) and `unit` (requires `semanticType: "duration"`).

### Flow to the rendered block

The intent travels to the client as a **format descriptor**
`{kind, currency?, decimals?, compact?, prefix?, suffix?, scale?, unit?, date?}` attached at the level where a value is
actually drawn — the same channel `unit` uses:

| Block | Where the descriptor sits |
|---|---|
| `bar`, `donut`, `funnel`, `gauge`, `progress`, `trend`, `stages` | block-level, next to `unit` (a `stages` step may override it) |
| `bars`, `line`, `area`, `combo` | **per series** (a combo of BRL against % has two intents) |
| `table` | **per column** |
| `kpis` | **per item** |
| `pivot` | **per measure** |

A widget's own `display.style.formats`, by column, and then its `display.style.format` always **win**
over the inherited intent — they are explicit choices made in the preferences panel. See
[charts](charts.md#formats).

### Numbers one under the other

A format without `decimals` says nothing about cents, and then a column decides for all of its
numbers: none of them has decimals when all are whole, and all have two when one is not (one for
percentages). So `4,414.98` stands over `3,583.00`, and a column of counts has no `.00`. The totals
are part of the column. The rule is `columnFormat` in `shared/blocks/format.ts` for the screen, and
`sheet.Decimals` for the files, the pages and the messages, with the same cases in the tests of
both. A long export is written while it is read: its first 1,000 rows decide.

The texts of a query that are all dates (`2026-12-27`) or all months (`2026-11`) are shown as the
reader writes them. CSV, spreadsheets and what is copied keep the date of the query.

### Metric inheritance

A metric can have a `semanticType` and `formatOptions` of its own, like a number field.
Without them it inherits from the field it aggregates:

- `sum`, `avg`, `min`, `max` keep the base field's intent — the average of a BRL column
  is still BRL.
- `count` and `countDistinct` become a plain **quantity** regardless of the base field,
  and drop the inherited options. A count of money columns is a number of *rows*:
  inheriting BRL would render `R$ 42` for "42 orders".

## Materialization

A model can be **persisted**: run once on a schedule and written into a real table, so
every query over it reads a local copy instead of the source database. It is the largest
single performance lever in the product — a dashboard over a hundred-million-row fact
table stops touching that table entirely.

```jsonc
// datasets.materialization
{
  "mode": "table",                    // "off" (default) | "table"
  "schedule": { "kind": "daily", "hour": 5, "timezone": "America/Sao_Paulo" },
  "last_run_at": "2026-08-18T08:00:11+00:00",
  "last_row_count": 184203,
  "status": "ok",                     // "idle" | "ok" | "error"
  "error": null
}
```

**What is written.** The model's PROJECTION at row grain: one column per declared field,
named after the field, with calculated fields already evaluated. Not a `GROUP BY` —
deduplicating the source rows would make every `sum` and `count` computed over the copy
quietly wrong.

**How queries resolve.** The compiler is handed a derived definition: the same fields
and the same metrics, re-pointed at the materialized table (each field becomes a plain
column of it). Metrics are copied verbatim and address fields by name, so
`revenue = sum(total) where status = 'paid'` compiles to the same aggregate over the
copy. There is exactly one mapping, so nothing can drift.

**Routing is all or nothing, per dataset.** When the copy is usable every widget over
the model reads it; otherwise every widget reads the source. Matching an individual
query against a smaller stored aggregate is a separate mechanism — see
[Pre-aggregations](#pre-aggregations) below, which is tried first and falls through to
this one.

The copy is used only when the last run succeeded, it is younger than
`MD_MATERIALIZE_MAX_AGE_S`, its table still exists, the organization timezone
still matches the one it was built under, and the request resolves the model's base
parameters to their defaults. Every one of those checks fails back to the source, so the
worst this can do is make a query slow.

**Date columns are stored converted** to the organization's timezone. The managed store
is SQLite, which has no timezone database (see [Organization timezone](#organization-timezone)),
so the conversion the source engine does inside `date_trunc` cannot happen at query
time — doing it at write time keeps the buckets identical to the source's. The zone is
recorded with the run; re-timezoning the organization sends queries back to the source
until the next refresh.

**Refused outright:** a model with a **required** parameter. Each value describes a
different relation and one stored table could only ever hold one of them
(`materialization.params_required`). Optional parameters are fine — the table is built
with their defaults, and a request that overrides one goes to the source.

Freshness is never implied: the model shows `Dados de HH:MM` (or
`Desatualizado desde …` past the age limit), every widget built from it carries the same
badge, and a failed refresh is shown next to the data it did not replace. Operational
detail — schedules, guard rails, env knobs — is in
[caching.md](caching.md#dataset-materialization).

## Pre-aggregations

A materialization copies the model at **row grain**. A **pre-aggregation** (a "rollup")
stores one *aggregate* of it — "receita e pedidos, por país e por mês" — and the query
router answers from it whenever it can **prove** the answer is the same. That is the
difference between copying a hundred-million-row fact table and storing the few thousand
numbers a dashboard actually reads.

A model may carry up to **10** rollups, each with its own schedule and run state.

```jsonc
// POST /api/v1/datasets/{ulid}/rollups
{
  "name": "Receita mensal por país",
  "definition": {
    "dimensions": ["country", "status"],           // stored verbatim
    "timeDimension": { "field": "order_date", "grain": "day" },
    "metrics": ["revenue", "orders", "ticket"],
    "filters": [{ "field": "deleted", "op": "=", "value": false }]   // baked in
  },
  "schedule": { "kind": "daily", "hour": 4, "timezone": "America/Sao_Paulo" }
}
```

**What is stored.** One row per group, in the SQLite file with the copies of the models of
the organization, which no data source may reach. One
column per dimension (named after the field), the time dimension already truncated to
its grain, and one column per metric. An `avg` metric stores the **sum and the count**
it is recoverable from, never the average itself. A metric made of others stores the ones it
is made of.

**How it is built.** Through the same machinery as everything else: the model's own
definition, compiled by the same compiler into a `GROUP BY` query, executed through the
audited read-only runner, written into the file inside one transaction. There
is no second query engine.

### How matching decides

A query is answered from a rollup only when **every** rule below holds. The logic is one
pure function (`engine/rollup`) with an exhaustive test table, deliberately separate from
the SQL builder, and every judgement call is biased toward refusing: a refusal costs a
slower query, a wrong match costs a number that is wrong but plausible.

| Rule | Answered | Refused |
|---|---|---|
| **Freshness** | younger than `MD_MATERIALIZE_MAX_AGE_S` (the same policy materialization uses) | stale, never built, or last run failed |
| **Model version** | built under the model definition the query compiles against | the model changed since (a metric can keep its name and change what it aggregates) |
| **Dimensions** | every requested dimension is stored | anything else, including a bucket on a *plain* stored dimension (re-truncating happens in SQLite, which has no timezone database) |
| **Grain** | a **coarser** bucket of the stored time dimension: `day → week, month, quarter, year`; `month → quarter, year`; `quarter → year` | anything finer, and **`week → month`** — an ISO week straddles the month boundary |
| **Raw date** | the time dimension unbucketed, only when truncation was a no-op (a `date` column at `day` grain) | a `datetime` at `day` grain (its time-of-day is gone) |
| **Metrics** | `sum`, `count`, `min`, `max` — re-aggregated as sum / **sum** / min / max | any metric the rollup does not store |
| **Average** | `avg`, re-derived as `Σsum / Σcount` from the stored pair | — |
| **Metrics made of others** | when all the ones it is made of are | when one is not, or when the metric compares, rounds or divides by an amount (`metric_rounded`): the copy keeps numbers with 15 digits, and there the last one decides |
| **Filters** | on a stored dimension; or exactly one of the rollup's own baked-in filters (dropped from the rewritten query, since it was applied at build time) | on any other field, and any condition on a **metric** |
| **Time filters** | `>=` / `<` on a grain boundary; `<=` / `between` on a `date` column whose upper bound is the last day of its bucket; `is_null` / `is_not_null` always | everything else — `<= 2026-03-15` on a monthly rollup would keep the whole of March |
| **Parameters** | a model whose base parameters resolve to their defaults | any request that overrides one |

Never answerable from a pre-aggregation, at any grain: **`countDistinct`** (two stored
groups may share the same customer, and no amount of stored aggregate can tell), and by
extension medians and percentiles if they are ever added.

**Texts.** SQLite orders and compares texts byte by byte. A query that depends on how the
source does it — sorting by a text, or filtering by one in a database that takes `A` and
`a` for the same — goes to the source (`text_comparison`).

**Joins.** A rollup made with a join that leaves rows out or repeats them does not answer a
query that would not make that join (`rows_differ`). In ClickHouse the total of no rows is
zero and not null, so totals without a dimension go to the source (`empty_total`).

**Fan-out.** A rollup is *refused at creation* when a dimension comes from the to-many
side of a join whose other side an aggregate has to be deduplicated against: one order
spanning two product categories would be stored under both, and summing them back would
double count it (`rollup.invalid`, `details.reason: fanout_dimension`). A model the
compiler cannot deduplicate at all (a to-many join with no `tables[].key`) is refused
outright.

**Routing order.** The rollup with fewest rows → materialized table → source. Every step down is silent and
correct; the worst any of them can do is make a query slower.

### Honesty

A rollup-served render carries `meta.dataSource: "rollup"`, `meta.materializedAt` and, in
the studio, `meta.rollup.name`, and the studio draws
`respondido por pré-agregação (dados de HH:MM)` on the builder preview and on the
dashboard cell. The panel on the model screen shows each rollup's status, row count, last
run and a "atualizar agora" button — plus a **suggestion** derived from real usage
(`usage_events` + `query_runs` + the widgets themselves): *"3 widgets consultam Receita
por mês e País; criar esta pré-agregação"*. Accepting a suggestion opens the form
pre-filled; nothing is ever created automatically.

### Measured

1.2M fact rows, SQLite on the same host with a warm page cache — the friendliest possible
opponent:

| | |
|---|---|
| rollup rows | 8,760 (0.73% of the facts) |
| query against the source | 977 ms |
| query against the rollup | 11 ms (**90x** faster) |
| rollup build, per refresh | 1,146 ms (pays for itself after ~1.2 queries) |
| materializing the same model | **refused** — 1.2M rows exceeds `MD_MATERIALIZE_MAX_ROWS` |

Materialization roughly ties with a same-host SQLite source because it only changes
*where* the rows are. A pre-aggregation wins anyway because it changes *how much work
there is*: thousands of pre-grouped rows instead of millions of facts to aggregate.
Against a networked warehouse the same ratio applies to a per-query cost that also
carries latency and (on BigQuery or Snowflake) money per byte scanned — so the absolute
win there is strictly larger.

Operational detail — schedules, caps, env knobs, the `mad-dash:refresh-rollups`
command — is in [caching.md](caching.md#pre-aggregations).

## Limits & caps

Model definition caps (validated on save):

| Cap | Value |
|---|---|
| Tables per model | 32 |
| Fields per model | 200 |
| Metrics per model | 100 |
| Calculated-field reference depth | 5 |
| Columns in a table `key` | 8 |

A **SQL-mode** model (`base: "sql"` — the definition is one `SELECT` whose result
columns become the fields; see [models-as-code.md](models-as-code.md) for the full key
reference) adds three of its own:

| Cap | Value |
|---|---|
| SQL length | 20 000 chars |
| Declared params | 50 |
| Param types | `string`, `number`, `date`, `date_range` (fills `:name_from` and `:name_to`) |

Result caps ([settings](configuration.md#limits)):

| Cap | Default | Env |
|---|---|---|
| Preview rows | 100 | `MD_PREVIEW_ROWS` |
| Render rows | 1000 | `MD_RENDER_ROWS` |
| Pivot cells / columns / rows | 20 000 / 200 / 500 | `MD_PIVOT_CELLS` / `MD_PIVOT_COLS` / `MD_PIVOT_ROWS` |
| Single cell | 4 KB | `MD_CELL_BYTES` |
| Whole answer in memory | 64 MiB | — (over it the query fails, never a part of the rows) |
| Distinct field values (filter options) | 200 | `MD_FIELD_VALUES_ROWS` |

Truncated results are flagged in `meta.truncated`, never silently cut.

## Tests of a model

A test says what is expected of one number of a model: a metric, or how many rows there are, in all of it or only in
a [segment](#segments), with the least and the most that it may be. For "no order is without a customer", make a
segment with those orders and expect 0 rows at most.

**Tests**, in the page of the model, has them all, with the number that was found and when. Each one runs at its own
hours or only when somebody asks, with the same limits as any other question to the database, and reads the database
instead of an answer that was kept.

- **As expected**, **not as expected**, or **no answer** when the number could not be read: the metric is gone, the
  connection does not answer.
- When tests of a model begin to fail, the administrators and who made them get one email with their names, and no
  number. Another one is sent only when a test that passed again fails again. [Operations](operational-monitoring.md)
  shows them too.
- A test tells a number of every row, so it is only for who may edit the model and has nothing of it hidden from them.
  A connection with rules for its rows has no tests, and neither has one where each customer has a database of their
  own: in both there is not one number. When the rules are made later, the tests stop with no answer.
- A model has up to 50 tests. Changing what a test expects forgets what was found. Tests do not go with the model to
  another installation, and only the last answer is kept.

To keep wrong rows out of a table instead of hearing about them, see the checks of the
[generated tables](lake.md#tables-made-of-others).

## Reading and editing models in Studio

The Models library is available to members who can read its underlying connection.
A viewer opening `/models/{ulid}` gets a searchable dictionary of field labels,
types and named metrics. Each metric shows its aggregation, target field (or its
calculation with other metrics) and all
of its filter conditions, followed by the model's usage and dependencies. These
are definitions, not current metric results; the page says so explicitly.
Favorites and verification history remain available. The source connection opens
its reading view, and dependent analyses open their saved results.

Editors and administrators use the same model URL to open the existing builder.
Only administrators and owners can delete models. Creation bookmarks redirect
viewers to the library before the builder mounts. This is UI guidance based on
the existing roles; the API's organization and resource scopes enforce access.
The page has only the parts that the [data access rules](studio-row-security.md) let the
person read, and **Explore this model** asks it a question without saving anything.

The named-metric editor uses the wire operators of filters, including `=`,
`in`, `not_in`, `between`, `is_null`, `contains`, `starts_with` and `ends_with`.
Lists have individual value inputs, so a value containing a comma stays one value.
Ranges retain exactly two bounds. Null checks require no value. Empty lists are
rejected, and changing operator updates the value shape before saving. A server
response with a null table schema denotes the default schema and remains editable.

The browser regression copies a real model, changes `status = 'paid'` to
`status in ['paid']` through the form, saves and reloads it, and confirms that its
rendered preview result is unchanged. This exercises the live validation and
compiler contract, not only a mocked request.
