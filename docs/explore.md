# Ad-hoc exploration (`/explore`)

Asking a question should not cost a database row.

Everywhere else in mad-dash a question becomes an object: you open the widget
builder, configure it, name it, save it. That is right for the answers a team
keeps, and wrong for the ten throwaway questions it takes to find one. `/explore`
is the throwaway half — an **ephemeral question** you chain, refine and drill,
and only promote into a widget once it turns out to be worth keeping.

**Readers explore too**, over the models that they may see. They have no tables of a
connection, no SQL and nothing to save: what they keep is the link of the question, and
whoever opens it asks with their own access. The [data access rules](studio-row-security.md)
apply as everywhere.

For whoever edits, the question remains unsaved until **Salvar análise / Save analysis**. Choosing a
guide and confirming its fields requests a preview; it does not create an analysis.

## Guided questions

After selecting a source, choose an overall metric, change over time, or the top
ten groups. The guide requires an explicit metric selection. Trends also require
a field typed as date/datetime; text that happens to look like a date is not
silently converted. Ranking requires an explicit grouping field. The review shows
what will be calculated before **Generate analysis** applies the question.

- Overall metric: one declared metric, no grouping, KPI display.
- Trend: selected date and day/week/month/year grouping (month is shown as the
  initial bucket), selected metric, ascending chronological order and line display.
  The ordinary exploration cap remains 100 periods.
- Ranking: selected group and metric, descending metric order, ascending group as
  a tie-breaker, ten-result limit and bar display.

The guide uses the source's declared metric references, including the ordinary
generated table count/sum/average/minimum/maximum metrics. It does not infer that
a numeric field is revenue or that only paid records should count. Existing
question filters are preserved; source/metric rules and access restrictions still
apply. Applying a guide replaces projections, sorts, limits and visualization as
one undoable change. Cancel leaves the question untouched. **Guided questions**
remains available while refining an existing question, alongside the manual steps.

**Current question** describes the selected measures and grouping. The editable
steps retain the exact filters, ordering and limit. Generated table metric labels
in the selection controls and trail use Portuguese, English, Spanish or French; stored
model labels belong to their author and are preserved. This display translation
does not rename metric references, source columns or the server's result keys.

Saving continues through the existing model/analysis APIs and preserves the
reviewed query. A raw table is promoted to a reusable model as explained in the
save dialog. The guides are deterministic and do not require an external AI service.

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
| `column` | a field written as a formula, only for this question |
| `measure` | another calculation: a function over a column, the count of the rows, or a formula over summaries |
| `join` | another source, whose fields go next to the ones of the question |
| `next` | starts another question, about the answer so far |

The source is a saved **model** (dataset), the answer to a **saved question**, or a **table of a
connection**.

Aggregations are named metrics on purpose: the semantic layer only aggregates
what a model declares, which is exactly what keeps "revenue" meaning the same
thing in an explored question and in a published dashboard.

### Exploring a raw table

A table you have never modelled is still explorable. The server synthesizes a
**transient model** over it — one field per column, plus a row count and
`sum` / `avg` / `min` / `max` over every numeric column — runs the ordinary
kind=model pipeline against it, and throws it away. Nothing is persisted, and the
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
goes through compile → guard → transport → blocks like everything else, and
the response carries rendered blocks only — never SQL. An editor asks for it apart, in
[View SQL](sql.md#the-sql-of-a-question).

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

## Formulas

A column of the question and a metric of the question are written in the same editor as the
calculated fields and the metrics of a model. It offers the fields and the functions as one types
(arrows, Enter or Tab; Ctrl+Space brings the list back), shows what the function around the cursor
takes, formats, and says where a mistake is, with a button that goes there. The server reads the
formula each time: the screen has no grammar of its own. The type of a column is the one that the
formula gives, until somebody chooses another.

In **Summarize**, typing `=` opens the formula of a metric, as in a spreadsheet:
`sum(total) / count_distinct(customer_id)`, `sum(total) - goal`. It adds up fields, names metrics
of the source, and can be edited in the trail. See
[summaries in a formula](semantic-layer.md#summaries-in-a-formula).

An editor whose organization uses the assistant can also **say what the formula should do**. What
comes back passes the same check as what a person types, is shown under the editor, and only gets
into the formula with **Use this formula**. The assistant receives the names of the fields and
metrics, their types and the text of the formula; never a value of the data.

## From the header of a column

The menu in the header of a column of the result adds a column: the year, quarter, month, weekday,
day or hour of a date; the domain of an e-mail, the site of an address or the first word of a text,
when the values on the screen look like one; or the column joined to another. Each one is an
ordinary `column` step, whose formula can be edited after.

When the question groups by the field as it is, the new column is one more group, and the numbers
stay the same. When it groups by a period of the date, or stops at a limit, the column goes in
[another step](#another-step), about the answer. After a calculation over the answer the menu is
not there: a calculation is always the last thing.

## Another step

**New step** goes on from the result: filter the summary, add a column to it, or summarize it again
(the average of each month's sales, how many customers bought more than 1,000). Up to five after
the first one, each drawn in a line of its own. The buttons add to the step that is chosen, which
is the last one until somebody clicks another; the eye shows up to 10 rows of what a step gives;
and removing a step removes the ones after it. When a step has a limit, **Current question** says
that what follows only counts those rows. **See detail** is not offered: the numbers are of other
answers, and not of rows of the source.

The rules are the ones of [questions in steps](semantic-layer.md#questions-in-steps). An average is
not offered as something to add up.

## Join another source

**Join** puts another model, a saved question or, for an editor, a table of the same connection next
to the question. The list begins with the sources that somebody already said that go together: the
foreign keys of the database, and the joins of the models. One of them comes with its conditions
filled in. For any other, say which fields have to match. Each side of a condition is a field or a
formula, compared with `=`, `≠`, `<`, `≤`, `>` or `≥`, and up to five conditions have to hold.

**Which rows stay** has the four kinds of join, in words: all of the question, only the ones that
match, all of the other source, or all of both. A step has up to five joins, and they come before
everything else in it. A later step can join too, for example the target of each month to the total
that the step before made.

A join can repeat rows, as when an order has many payments. Nothing is counted twice because of
it: the numbers of each source count each of its rows once, and the page says when rows were
repeated. The rules are the ones of [joins in a question](semantic-layer.md#joins-in-a-question).

## Ask about a saved question

An analysis over a model is a saved question. It has a page of its own (`/widgets/<ulid>`), and its
answer can be the source of another one: choose it under **Saved questions**, use **Ask about this
result** on its page, or join it. There is no second kind of object for that: what a dashboard shows
and what another question reads are the same thing, so there is one name, one owner and one history.

- The question is read as it is now. Who changes it changes the ones that read it, and the
  [map](lineage.md) and the warning before a change list them. A published dashboard keeps the one
  that it was published with.
- Whoever opens the new question needs access to everything that it reads. Losing the access to one
  source closes the question, and does not show it with a part missing.
- A question cannot read its own answer, not even through others. The refusal has the path, by name.
- The parameters of the saved question have their defaults there.
- SQL, pivot tables, analyses with calculations over time or with a goal, and cards that are only for
  a dashboard cannot be read by another question.

## Filtering before and after summarizing

A filter on a field chooses rows before anything is added up. Under **After summarizing**,
the same button has the metrics that the question already shows: *revenue greater than
10,000* keeps the groups whose total is above it. It takes number comparisons, a list or a
range, and goes in the link of the question and in what is saved, like any other step.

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

With a dashboard chosen, **Only on this dashboard** keeps the card out of the list of analyses and of
the search. It goes where its dashboard goes: to its collection, to the trash and back. **Put in the
library**, in the editor of the card, makes it like any other, and there is no way back.

A question that came from a saved widget (`?widget=`) can be **saved over it**. It changes the
question and keeps the look, the parameters of the filters and every row: the 100 of the preview
are not a choice. The full editor changes the look of a question with steps or its own columns, and
sends whoever wants to change the question back here.

**Abrir no editor completo** hands the current state to the widget builder. The
spec is too big for a bookmarkable URL, so it rides in `sessionStorage` and is
consumed once.

## State that survives

The whole question is serialized into `?q=`, a base64url-encoded UTF-8 JSON
array with positional members and one-letter step tags:

```
[1, [srcKind, datasetUlid, dataSourceUlid, table, questionUlid?], viz, [step, …]]

step := ['f', field, fieldType, op, value, value2]   filter
      | ['g', field, bucket]                          group by
      | ['a', metric]                                 aggregate
      | ['s', ref, dir]                               sort
      | ['l', n]                                      limit
      | ['x', column]                                 a column of the question
      | ['m', measure]                                a metric of the question
      | ['j', join]                                   another source
      | ['n']                                         another step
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
- `/explore?question=<ulid>` — ask about the answer to a saved question;
- `/explore?widget=<ulid>` — start from a saved widget's spec (the **Explorar**
  action on a dashboard widget card). A SQL-kind widget has no semantic refs to
  chain steps over and says so instead of opening broken.

## API

Ad-hoc exploration uses `POST /api/v1/widgets/preview`, with one more optional input:

```jsonc
{
  "dataSourceUlid": "01J…",   // required for a table question
  "table": "orders",          // ad-hoc source; ignored when datasetUlid is given
  "kind": "model",
  "spec": { "query": { … }, "display": { … } }
}
```

`table` is only read when no `datasetUlid` is present — a saved dataset always
wins. Everything else about the endpoint (validation, row caps, audit rows with
`widget_id` null and source `preview`, and the no-SQL-to-clients guarantee) is
unchanged. A question about a saved one names it in `spec.query.source`, with the
`dataSourceUlid` and no `datasetUlid`.

Two reads tell what can be joined. Both take one of `model`, `widget` or `table`, and a table goes
with its `dataSource`:

| Route | Answer |
|---|---|
| `GET /api/v1/questions/source` | `name`, `dataSource` and the `fields` that a question can use, without the ones that are hidden from the person. `loose` is for a number that does not add up |
| `GET /api/v1/questions/joins` | the sources that go with it: `source`, `name`, `on`, and `repeats` when one row can match more than one |
