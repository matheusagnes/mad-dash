# Ad-hoc exploration (`/explore`)

Asking a question should not cost a database row.

Everywhere else in mad-dash a question becomes an object: you open the widget
builder, configure it, name it, save it. That is right for the answers a team
keeps, and wrong for the ten throwaway questions it takes to find one. `/explore`
is the throwaway half — an **ephemeral question** you chain, refine and drill,
and only promote into a widget once it turns out to be worth keeping.

Nothing on this screen writes to the database until you press **Salvar como
widget**.

---

## The shape of a question

A question is one **source** plus an ordered chain of **steps**, drawn as a viz.

| Step | What it does |
|---|---|
| `filter` | one clause (`=`, `≠`, `>`, `between`, `in`, `contains`, `is null`…) |
| `group` | a dimension, with a date bucket (day/week/month/quarter/year) when the field is temporal |
| `aggregate` | one **named metric** of the source |
| `sort` | a declared ref (a grouped field or an aggregated metric), asc/desc |
| `limit` | how many rows |

The source is either a saved **model** (dataset) or a **table of a connection**.

Aggregations are named metrics on purpose: the semantic layer only aggregates
what a model declares, which is exactly what keeps "revenue" meaning the same
thing in an explored question and in a published dashboard.

### Exploring a raw table

A table you have never modelled is still explorable. The server synthesizes a
**transient model** over it — one field per column, plus a row count and
`sum` / `avg` / `min` / `max` over every numeric column — runs the ordinary
kind=model pipeline against it, and throws it away
(`App\Services\Widgets\AdhocDatasetFactory`). Nothing is persisted, and the
table name is matched against the connection's cached introspection rather than
interpolated, so an unknown name is a 422 before any query is built.

The synthesized names are a documented contract, because the client derives the
identical catalog from the introspection it already holds:

| Kind | Name |
|---|---|
| field | the column name (columns whose name is not a plain identifier are skipped) |
| row count | `rows`, or `row_count` / `md_row_count` if a column already owns that name |
| numeric aggregation | `sum_<field>`, `avg_<field>`, `min_<field>`, `max_<field>` |

---

## How it runs

Every change recompiles the question into the **same widget spec the builder
writes** (kind `model`, or `pivot` when the pivot viz is picked) and posts it to
`POST /widgets/preview`. There is no explore-specific query path: the request
goes through compile → `SqlGuard` → transport → blocks like everything else, and
the response carries rendered blocks only — never SQL.

The runner in front of that endpoint is what makes the page feel like a
spreadsheet rather than a form:

- an **incomplete question never fires** (no source, or no grouping and no
  aggregation);
- edits are **debounced** (350 ms), so a burst of typing is one request;
- a new question **aborts the in-flight one** (`AbortController`), so a slow
  answer for a step you already changed cannot land on top of a fast one;
- an **already-answered question is served from memory**, which is what makes
  undo/redo instant;
- the previous result **stays on screen** while the next one loads;
- previews are **capped at 100 rows** (the server clamps to the same cap).

## Refining on the result

Clicking a chart element, a table row or a pivot cell offers two moves:

- **Filtrar por isto** — appends one `=` filter per emitted dimension value,
  as a single undo entry.
- **Ver detalhe** — keeps the filters, drops the aggregation and projects the
  source's own fields as a table: the closest a semantic query gets to "show me
  the rows behind this number".

The click plumbing is the shared drill contract (`shared/blocks/drill`) that the
dashboards, embed and public renderers already use; the preview spec simply
declares `display.drill`, which is display-only and therefore free (it does not
change the query hash, so it never causes a refetch).

## The step trail

The chain is drawn as a breadcrumb. Every chip can be **edited** in place,
**removed**, or **rewound to** ("manter só até aqui", which drops everything
after it). `⌘Z` / `⇧⌘Z` undo and redo, and a typing run inside one field
collapses into a single undo entry.

## Switching the visualization

`table`, `bar`, `line`, `kpis`, `pivot`. Switching never touches the question,
so nothing is lost. A viz the current question cannot wear is **disabled with
the reason** — the arity rules come from the widget builder's viz registry,
which mirrors the server's display matrix, so the picker never offers something
the server would refuse.

## Saving

**Salvar como widget** posts the ordinary `WidgetPayload`: same validator, same
kinds (`model` | `pivot`), same spec that was on screen. Optionally it also
appends the new widget to a dashboard's draft layout in the same step.

A **table** question has no model to attach to, so saving it first promotes the
ad-hoc model into a real one (the same definition the preview ran against) and
then saves the widget against it. The dialog says so before doing it.

**Abrir no editor completo** hands the current state to the widget builder. The
spec is too big for a bookmarkable URL, so it rides in `sessionStorage` and is
consumed once.

## State that survives

The whole question is serialized into `?q=`, a base64url-encoded UTF-8 JSON
array with positional members and one-letter step tags:

```
[1, [srcKind, datasetUlid, dataSourceUlid, table], viz, [step, …]]

step := ['f', field, fieldType, op, value, value2]   filter
      | ['g', field, bucket]                          group by
      | ['a', metric]                                 aggregate
      | ['s', ref, dir]                               sort
      | ['l', n]                                      limit
```

The leading `1` is the format version: a token from an unknown format is refused
whole rather than half-applied, while an individual step that no longer parses is
dropped so the rest of the link still opens. Step ids are not on the wire (they
are per-session row identity), so the encoding is canonical — the same question
always produces the same token.

The URL is rewritten with `replace`, so **Back** leaves `/explore` instead of
walking your own edits, and the same token is mirrored into `sessionStorage`
(`md.explore.question`) so a refresh restores the question even if the URL was
truncated somewhere.

Sharing the link shares the question, **not** the data: your colleague's browser
asks the API with their own session, so they see it only if they may see the
model or the connection behind it.

## Where to start from

- the **Explorar** entry in the sidebar, or the command palette;
- `/explore?model=<ulid>` — start on a saved model;
- `/explore?datasource=<ulid>&table=<name>` — start on a raw table;
- `/explore?widget=<ulid>` — start from a saved widget's spec (the **Explorar**
  action on a dashboard widget card). A SQL-kind widget has no semantic refs to
  chain steps over and says so instead of opening broken.

## API

Ad-hoc exploration adds no endpoint. It uses `POST /api/v1/widgets/preview`
with one additive optional input:

```jsonc
{
  "dataSourceUlid": "01J…",   // required for a table question
  "table": "orders",          // NEW: ad-hoc source; ignored when datasetUlid is given
  "kind": "model",
  "spec": { "query": { … }, "display": { … } }
}
```

`table` is only read when no `datasetUlid` is present — a saved dataset always
wins. Everything else about the endpoint (validation, row caps, audit rows with
`widget_id` null and source `preview`, and the no-SQL-to-clients guarantee) is
unchanged.
