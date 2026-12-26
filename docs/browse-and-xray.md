# Browse data & X-ray

Two features that answer the same question — *"I just connected a database; now
what?"* — without asking the user to build a model, then a widget, then a
dashboard before seeing a single number.

- **Browse data** (`/browse`) lists every table of every connection you may see,
  searches tables **and** columns, and previews any table with a per-column mini
  profile.
- **X-ray** turns one table (or one existing model) into a real dashboard in one
  click. It is **rules-based and deterministic** — no LLM, no API key, same input
  always gives the same output.

Both are ordinary read paths: every query against a customer database goes
through the package `sources`, which has the guard of SQL and the limits, and owns the read-only
session and writes the `query_runs` audit row.

> **Names on these screens come from [table metadata](table-metadata.md).**
> Display names, hidden columns, semantic types and foreign-key label remapping
> are applied to the catalog, the preview, the profile and the model X-ray seeds
> itself from. All of it is advisory presentation — it never changes what a
> saved widget queries or returns.

---

## 1. Browse data

### Where the table list comes from

Listing tables never touches a customer database. `data_source_schemas` already
holds the introspection that `mad-dash:sync-schemas` refreshes, every six hours or
when the connection says, but as one JSON blob per connection — fine to render a tree, useless to search:
answering *"which table or column mentions `pedido`?"* over it means decoding
every blob on every keystroke.

So the browser reads `browse_tables`, a flattened projection of the same data:
**one indexed row per table**, carrying the column list, the row estimate and a
lowercased `search_text` haystack (`"<table name> <col> <col> …"`). It is written
by a model hook on `data_source_schemas`, which means every path that refreshes a
schema — the scheduled sweep, the read-through cache miss, the refresh button —
keeps the browser current for free. There is no second scheduler entry and no
second introspection.

It is derived data: dropping the table costs nothing, the next sync rebuilds it.

### Cold cache

A connection with nothing indexed yet reports `cold: true`, and the UI shows
**"Sincronizando o catálogo…"** with a *Sincronizar agora* button instead of an
empty page. That button is `POST /browse/datasources/{ulid}/sync` — a live
introspection through the normal cache of schemas, throttled on the same
`md-introspect` bucket as the schema endpoint.

### Search

One `LIKE` over `search_text` finds a table hit and a column hit in the same
pass; the ordering promotes

1. a table-name **prefix** match (index-eligible on `(organization_id, table_name)`),
2. a table-name **substring** match,
3. a **column-only** match.

Typing `ped` therefore puts `pedidos` above `clientes (pedido_id)`. Which column
matched is computed from the row already fetched — never a second query
per hit. Results are paginated (`browse.page_size`, 30 by default).

Permissions are the ones of `permissions`: a restricted connection the member was not
granted contributes no connection entry and no table rows, and asking for one of
its tables directly is a 404 — existence must not leak.

### Preview

`GET /browse/tables/preview?datasource=…&table=…` runs

```sql
select * from "<table>"
```

limited at `browse.preview_rows` (50; never above the global
`limits.preview_rows`). The response carries the result columns with their
normalized types, the rows, and the **row estimate** from introspection — flagged
`estimated: true`, because it is whatever the engine reported (exact on SQLite,
an optimizer estimate on MySQL/PostgreSQL). X-ray and the browser never issue an
unbounded `COUNT(*)`.

The response never contains SQL (asserted by the same recursive check every
render path uses).

### Column profile

`GET /browse/tables/profile?…` runs **one** aggregate query over a **sample**:

```sql
select count(*) as md_rows,
       count("col") as md_nn_0, count(distinct "col") as md_dc_0,
       min("col") as md_mn_0, max("col") as md_mx_0,
       …
from (select * from "<table>" limit 5000) as "__md_sample"
```

(`select top (n) *` on SQL Server, which spells the same idea differently.)

Every identifier is checked against the semantic layer's identifier rule and then
quoted by the engine's own grammar, so nothing reaches the SQL as raw text.

**Which columns get profiled**, best first: dates (they decide the time-series
grain), then numbers (KPI candidates), then short text (breakdown candidates).
Free-form text — `description`, `comment`, `url`, `json`, blobs — is excluded by
name and by type: it cannot become a dimension and counting its distinct values
is pure cost.

**The cost caps** (each one is a setting, `MD_BROWSE_PROFILE_*`):

| Knob | Default | What it bounds |
|---|---|---|
| `MD_BROWSE_PROFILE_SAMPLE` | 5000 | Rows the probe ever reads from a customer table |
| `MD_BROWSE_PROFILE_MAX_COLUMNS` | 16 | Columns profiled in one probe (≤4 aggregates each) |
| `MD_BROWSE_PROFILE_SKIP_OVER_COLUMNS` | 60 | Wider tables are never profiled at all |
| `MD_BROWSE_PROFILE_BUDGET_MS` | 4000 | A probe that takes longer is marked as slow in the UI |
| `MD_BROWSE_PROFILE_TTL` | 900 s | How long a successful profile is served from cache |
| `MD_BROWSE_PROFILE_FAILURE_TTL` | 600 s | How long a failed probe is remembered, unless somebody asks for it again |

A profile is remembered with the query that made it. The rows a member may read are part
of that query, so nobody gets the numbers of somebody who reads other rows.

The profile is fetched by the client **after** the preview, on its own endpoint,
so a slow profile never delays the rows the user came to see. Three outcomes are
first-class in the UI, and none of them is an error page:

- `ok` — the table above, with *"números aproximados, calculados sobre uma
  amostra…"* stated once;
- `unavailable` — the probe failed or the table is unreadable → **"perfil
  indisponível"**, beside a perfectly usable preview;
- `skipped_wide` — the table is wider than `skip_over_columns`, and the message
  says by how much.

The hard stop on a runaway statement stays where it always was:
`timeouts.statement_ms`, applied by the transport.

### Create model from a table

`POST /browse/models` builds an ordinary table-mode model definition:

- one table, alias `t`, no joins;
- **every addressable, non-hidden column** becomes a field, typed from the native type
  (`INT*`/`DEC*`/`FLOAT`… → number, `DATE` → date, `DATETIME`/`TIMESTAMP` →
  datetime, `BOOL*` → boolean, everything else → string);
- a `total_rows` count metric, plus one aggregate per numeric **measure**.

A column whose name is not identifier-shaped (spaces, accents, a leading digit)
is **skipped**, because the whole semantic layer addresses fields by name.
A column an admin marked hidden in [table metadata](table-metadata.md) is skipped
too — with one deliberate escape: if *every* column of the table is hidden the flags
are ignored rather than producing a model with no fields. A
table whose own name is not identifier-shaped is refused with
`validation.failed` + `details.reason = table_not_supported`. Anything this
builder emits passes the same checks as one that a person wrote.

> **SQLite note.** SQLite has no date type and keeps dates as text, and every upload
> lands there. The values say what such a column is, and never its name: when the schema
> is read, the first 1,000 rows of each table are looked at, and a column of text is a date
> (or a date and time) only when all of its values that are not null are written as
> ISO 8601. One value of another form, and it is text. Whoever keeps the
> [table metadata](table-metadata.md#reading-a-column-as-another-type) can say otherwise.

The endpoint answers with the saved model, and the studio opens the model builder
on it. (Pre-filling the builder from the URL was the alternative; a saved model
is strictly better — the user lands on something that already works, and can edit
or delete it like anything else.)

---

## 2. X-ray — the heuristics

`POST /browse/xray` takes `{datasource, table}` or `{dataset}`. From a table it
first creates the model above, then profiles it (cached, sampled — and happily
proceeds without a profile), then plans.

The planner (`engine/kit/xray.go`) is a **pure function** from
(fields, metrics, profile) to a list of widget drafts. It is unit-tested without
a database, which is also where these rules are pinned.

### Rule 1 — KPI row (always, one widget)

The **row count** first — the one number every table has — then up to
`xray.max_measures` (3) numeric **measures**.

A numeric column is a measure *unless* it is a key. Keys are:

- primary or foreign keys (from introspection), and
- identifier-shaped names: `id`, `*_id`, `uuid`, `ulid`, `guid`, `code`, `cpf`,
  `cnpj`, `zip`/`cep`, `postal*`, `phone*`.

Summing `customer_id` into a KPI tile is the single most embarrassing thing an
auto-dashboard can do, so those are demoted everywhere.

Among the survivors, **money and volume names outrank everything**: `total`,
`amount`, `valor`, `value`, `revenue`, `receita`, `price`, `preço`, `cost`,
`custo`, `sales`, `venda`, `qty`, `quantidade`, `balance`, `saldo`, `fee`, `tax`,
`discount`, `profit`, `spend`, `budget`. Ties break on declaration order, so the
ordering is total and the same table always yields the same KPI row.

**Rate-shaped** names are AVERAGED instead of summed: `rate`, `ratio`, `percent`,
`pct`, `score`, `average`, `média`, `weight`, `height`, `temperature`,
`latitude`/`longitude`.

### Rule 2 — Time series (up to `xray.max_time_series`, 2)

One per date/datetime field, ranked by

1. how populated it is (a column the profile found 100 % null is ranked last, not
   dropped — the profile is a sample, not proof), then
2. whether the name reads like *the* event date (`created`, `criado`,
   `inserted`, `occurred`, `emit`, `issue`, `order`, `pedido`, `paid`, `start`,
   `event`, `data`, `date`, `*_at`, `dt_*`, `timestamp`), then
3. declaration order.

The **grain** comes from the observed span (profile `min`/`max`):

| Span | Bucket |
|---|---|
| ≤ 45 days | `day` |
| ≤ 200 days | `week` |
| ≤ 1100 days (~3 years) | `month` |
| ≤ 4000 days (~11 years) | `quarter` |
| beyond | `year` |

With no profile at all the grain is `month`, which is readable at every scale a
first look cares about. The chart plots the primary measure (or the row count
when the table has none) as an area, ordered by the date ascending.

### Rule 3 — Top-N breakdowns (up to `xray.max_breakdowns`, 3)

Only **low-cardinality** text or boolean columns: between 2 and
`xray.max_dimension_cardinality` (50) distinct values in the profile. One value is
a constant column and charts nothing; anything past the ceiling is an identifier
in disguise. Free-form text is excluded by name and type, exactly as in
profiling; keys are excluded as in rule 1.

A column the profile did not reach is still eligible but **ranked last** — the
query is capped at `xray.breakdown_rows` (10) either way, so a wrong guess costs
a bounded query, not a scan.

Each breakdown charts the primary measure (or the row count), ordered
descending, limited to 10 rows. **≤ 6 distinct values → donut; wider → bar.**

### Rule 4 — Sample table (always, last)

Raw rows (`select * from "<table>"`, a plain SQL widget capped at
`xray.sample_rows` = 50) when X-ray owns the base table. For an existing model it
falls back to a grouped model table over the model's first few fields — a model
may sit on joins or a base `SELECT` this service does not own and must not
reinvent. The same goes for a table with hidden columns, which the raw rows would
show, and for a connection with row rules, where people who may read only some
rows cannot open plain SQL.

### Degenerate shapes

- **numeric only, no date, no dimension** → KPI row + sample table;
- **no date, some dimensions** → KPI row + breakdowns + sample;
- **all text** → KPI row (row count alone) + breakdowns + sample;
- **no count and no measure at all** → sample table only;
- **nothing addressable** → `validation.failed` +
  `details.reason = xray_not_applicable`, which the UI renders as a sentence.

A first dashboard with five of six cards beats an error page, so a card whose
spec somehow fails validation is dropped and logged; a run where nothing survives
is a 422, never an empty dashboard.

### What it actually creates

Ordinary objects, through the ordinary writers:

- widgets, whose specs are checked exactly as the ones of a hand-built widget;
- a dashboard draft, whose layout is checked like any other, and can never have too
  many items (the planner caps at
  `xray.max_widgets` = 8 long before that);
- cards flow across the 12-column grid: the KPI row full width, the time series
  full width, breakdowns three-up, the sample full width.

There is **no "x-ray widget" type and no flag on the dashboard**. The only trace
is an `xray_runs` provenance row, which exists for two user-visible behaviours:
the editor banner *"Gerado automaticamente — edite à vontade"* survives a reload,
and **descartar** trashes exactly what X-ray created — the widgets, the
dashboard, and the model *only when X-ray minted it too and no other widget reads
it by now* — in one action. Everything lands in the Lixeira, so a mistaken discard
is still recoverable. Deleting a dashboard is for administrators, so only they and
the person who made the X-ray may discard it.
Deleting the provenance row alone would leave a perfectly normal dashboard
behind; that is the point.

### Naming

The API has no translation catalog, and a generated widget name is **content the
user will rename**, not a UI string. So the studio sends a small naming
vocabulary in the reader's language — `kpis`, `rowCount`, `overTime`, `by`,
`sample` — and the server composes titles from it ("Receita ao longo do tempo",
"Receita por país"). Absent that vocabulary it falls back to neutral English.

### Cost

Building a dashboard runs **no widget queries**: widgets are definitions, and the
dashboard renders them when the user lands on it, through the existing limiter
and result cache. The only client-database read in the whole flow is the sampled,
cached profile.

---

## Configuration

| Env | Default | Meaning |
|---|---|---|
| `MD_BROWSE_PAGE_SIZE` | `30` | tables in a page of the list and of the search |
| `MD_BROWSE_PREVIEW_ROWS` | `50` | rows of the preview of a table |
| `MD_XRAY_MAX_WIDGETS` | `8` | widgets of an X-ray |
| `MD_XRAY_MAX_MEASURES` | `3` | numbers that it looks at |
| `MD_XRAY_MAX_TIME_SERIES` | `2` | of the widgets, how many go along time |
| `MD_XRAY_MAX_BREAKDOWNS` | `3` | of the widgets, how many split a number |
| `MD_XRAY_BREAKDOWN_ROWS` | `10` | groups in each of those |
| `MD_XRAY_MAX_DIMENSION_CARDINALITY` | `50` | different values that a column may have to split a number |
| `MD_XRAY_SAMPLE_ROWS` | `50` | rows that are read to know what a column has |

The ones of the profile are in [its table](#column-profile).

`MD_DEFAULT_CURRENCY` is the odd one out: it is not a limit but a **guess of last
resort**. When a generated model meets a money-shaped column and nothing on the
connection has been curated with a currency yet, this is the one it assumes — one of
the ones that a model may have. It is unset by default, and unset means *do not guess a
symbol*: the amount is still summed and grouped, it just carries no `R$`/`$`/`€`. Set it
per install when every connection you have speaks the same money.

## Endpoints

| Method | Path | Role |
|---|---|---|
| `GET` | `/api/v1/browse/datasources` | member |
| `POST` | `/api/v1/browse/datasources/{ulid}/sync` | member (throttled `md-introspect`) |
| `GET` | `/api/v1/browse/tables` | member (throttled `md-search`) |
| `GET` | `/api/v1/browse/tables/dictionary` | member ([what it is](metrics.md#the-dictionary-of-a-table)) |
| `GET` | `/api/v1/browse/tables/preview` | member (throttled `md-query`) |
| `GET` | `/api/v1/browse/tables/profile` | member (throttled `md-query`) |
| `POST` | `/api/v1/browse/models` | editor |
| `POST` | `/api/v1/browse/xray` | editor (throttled `md-query`) |
| `GET` | `/api/v1/browse/xray/{dashboard}` | member |
| `DELETE` | `/api/v1/browse/xray/{dashboard}` | editor |
