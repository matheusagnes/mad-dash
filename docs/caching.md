# Caching and materialization

Two independent levers make a dashboard over a big table open instantly. They compose:
a materialized dataset makes each query cheap, and a cache policy means most visitors
do not run one at all.

## Cache policies

A policy is `{mode, ttl_s?, times?, schedule?}` and lives at four levels. The **most specific
level that says anything wins**, and the first one found ends the search:

| # | Level | Where it is stored | Who may set it |
|---|---|---|---|
| 1 | widget | `spec.display.cacheTtl` (an integer; `0` = never cache this tile) | editor |
| 2 | dashboard | `dashboards.cache_policy` | editor |
| 3 | data source | `data_sources.cache_policy` | editor |
| 4 | organization | `organizations.cache_policy` | admin |
| 5 | instance default | `MD_CACHE_TTL` | operator |

`NULL` at a level means **inherit**, which is deliberately different from
`{"mode":"off"}` — "this level says: do not cache". Without the distinction there would
be no way to turn caching off for one dashboard without also detaching it from the
organization default. The studio shows both the level's own policy and the effective
one, labelled with the level it came from.

The four modes:

- **`off`** — every visit executes the query. Always current, always slower.
- **`ttl`** — the first visit executes and stores; the next ones read the stored answer
  until it expires, and whoever arrives after that pays for the refresh. Clamped to
  `MD_CACHE_MAX_TTL`.
- **`adaptive`** — an answer is kept for `times` (60) as long as the database took to give
  it, and at most for `MD_CACHE_MAX_TTL`. A question of ten seconds is kept for ten minutes,
  and one of ten milliseconds is asked every time: what is slow rests, what is quick is new.
- **`scheduled`** — the stored answer is served until `mad-dash:warm-cache` replaces it.
  This is the only mode where **no human ever waits for a cold query**. The entry is
  stored under `MD_CACHE_SCHEDULED_TTL` (long by design, and not clamped by
  `MD_CACHE_MAX_TTL`), and the cadence is expressed as `{kind, hour, weekday|monthday,
  timezone}` in an IANA zone, so "every day at 06:00 in São Paulo" stays on the same
  wall clock across DST.

`mad-dash:warm-cache` is a **dispatcher**: it finds the due dashboards and queues one
`dashboards.warm` job each, so a slow customer database never stalls the scheduler.
Each job renders every cell of the PUBLISHED version with its default parameters, using
the same pipeline a viewer would. Per-cell failures are isolated and logged — one broken
connection never costs the other nineteen cells their warm cache — and the watermark
(`dashboards.cache_warmed_at`) advances whether or not every cell succeeded, so a
dashboard with one permanently failing tile does not re-warm on every tick. Editors also
get an **Warm now** button, which runs the same thing inline and reports how many
cells were warmed and how many failed.

Scheduled mode therefore needs the scheduler and a worker, which `mad-dash:start` runs too.
Without them the entries simply expire on their long TTL and the next visitor pays for
the query — degraded, never wrong.

**Clear now** leaves aside everything that was kept until this moment, for the whole
organization (administrators), one connection or one dashboard (editors):
`POST /api/v1/cache/organization/clear`, `…/datasources/{ulid}/clear` and
`…/dashboards/{ulid}/clear`. Nothing is asked of a database then: the next person to open each
number waits for it. A dashboard that is cleared does not clear the same card in another one.

**Cache health** (hit rate and average render time per dashboard) is in
Settings › Usage. It is fed by counters written after the response, aggregated per
dashboard per day in `dashboard_cache_stats`, and swept by `mad-dash:prune-usage` on the
usage retention window. `MD_USAGE_ENABLED=false` turns the capture off with the rest of
the analytics.

## Dataset materialization

A dataset with `materialization.mode = table` is **run once on a schedule and written
into a real table**, and every query over it then compiles against that table instead of
the source database. The table lives in `copies/org_{ulid}.sqlite` under
`MD_SQLITE_ROOT`, apart from the uploads. **No data source may point at that directory**,
whatever way the path takes (links, `..`, another case): whoever could would read the rows
of every copied connection. Creating, editing, testing and opening one are all refused.

Routing is **all or nothing per dataset**: when the copy is usable, every widget over
that dataset reads it; otherwise every widget reads the source. Query-level routing —
answering one chart from a smaller stored aggregate — is a separate mechanism,
[pre-aggregations](semantic-layer.md#pre-aggregations), which is tried first and falls
through to this one.

The copy is used only when **all** of these hold — every check fails back to the source:

1. the last run succeeded (`status = ok`);
2. it is not older than `MD_MATERIALIZE_MAX_AGE_S`;
3. its table is still in the file;
4. the organization timezone still matches the one the table was built under (date
   columns are materialized already converted — SQLite has no tzdata);
5. the request resolves the dataset's base parameters to their defaults (a SQL-based
   dataset produces a different relation per value, and one table holds one of them);
6. nobody's rows are restricted: a connection with rules about rows is never copied, and
   when another connection of the organization has some, only administrators read copies.

Guard rails: a dataset with a **required** parameter is refused outright
(`materialization.params_required` — a required parameter is per-request by definition);
runs over `MD_MATERIALIZE_MAX_ROWS` or `MD_MATERIALIZE_MAX_KB` are refused
(`materialization.too_large`), and after a run that failed the source answers; the whole
write is one transaction, so there is no state in which a reader sees half a table. Each
run writes a table with a new name, so a query is always about the rows it was written for.

The table never outlives what it was a copy of. Editing the definition of a model,
deleting it, pointing its connection at another database or deleting that connection drops
the table and clears the run state; the mode and the schedule survive, so the next
scheduled run rebuilds it. When the file is lost, the source answers until then.

The name of the table is part of the result-cache key, so a refresh can never be answered
from an entry built over the previous contents.

Freshness is visible everywhere the data is: a badge on the model
(*Data from HH:MM*, or that it is out of date once the age limit passed), the same badge
on every widget built from it, the last failure, and an **Refresh now**
button. The sweep works **in process** rather than queueing, because a refresh is one
query plus one bulk write; its two bounds
(`MD_MATERIALIZE_MAX_DATASETS`, `MD_MATERIALIZE_BUDGET_S`) are what keep that safe, and a
failing dataset never stops the others or fails the tick.

## Pre-aggregations

`mad-dash:refresh-rollups` (hourly, one at a time) rebuilds every pre-aggregation
whose schedule is due, with the same in-process reasoning and the same kind of bounds
(`MD_ROLLUP_MAX`, `MD_ROLLUP_BUDGET_S`). Rollups live in the same file as the copies, and
the sweep also **prunes** the tables that nothing claims any more (a delete that ran while
the file was busy). Editing a model's definition, or
deleting the model, drops every rollup table it owned; the configuration survives so the
next run rebuilds it. What may and may not be answered from one — and why — is in
[semantic-layer.md](semantic-layer.md#pre-aggregations).

Questions [in steps](semantic-layer.md#questions-in-steps), with joins, or with columns or metrics of their
own, always go to the data source, and no pre-aggregation is suggested for them: what is stored has
the names of the model, and not the ones that somebody wrote for one question.
