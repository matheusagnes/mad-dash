# Lineage & impact analysis

Every object in mad-dash already knew its parents. This feature makes that
knowledge visible: **where data comes from**, **what depends on it**, and
**what breaks if you touch it** — stated before you press delete, not after.

There is **no lineage table**. The graph is derived from the definitions that
already exist (widget specs, dataset definitions, dashboard layouts, the
distribution rows), rebuilt on demand and cached per organization. Nothing to
migrate, nothing to keep in sync, nothing to drift.

---

## What you see

| Where | What |
|---|---|
| Model, connection and dashboard screens | An **Uso e dependências** panel: what is downstream ("Usado por") and upstream ("Depende de"), grouped by kind and collapsible. |
| Model and widget cards | A **quem usa isto** badge with the downstream count, linking into the map. |
| Every delete confirmation | An impact notice: *"4 objetos dependem disto — 2 widgets, 1 assinatura, 1 link público"*, with links. |
| The model editor's save | A warning when the edit removes or renames a field/metric a saved widget still reads, naming the widgets, with a way to cancel. |
| `/linhagem` | The whole workspace as one map: four layers, collapsible, searchable, zoomable. |

The map is a hand-rolled SVG. It adds **no dependency** and is code-split
twice (route + canvas), so nothing about it reaches the studio's main chunk.

---

## The graph

### Node types

| Layer | Types |
|---|---|
| `source` | `datasource`, `table` |
| `model` | `dataset`, `field`, `metric` |
| `visual` | `widget`, `dashboard` |
| `distribution` | `subscription`, `alert`, `publicLink`, `embedToken`, `share` |

A node id is `"{type}:{key}"` and is the only handle the API takes:

```
datasource:01J8…                     connection
table:01J8…:public.orders            table, scoped to its connection
dataset:01J9…                        model
field:01J9…:country                  field, scoped to its model
metric:01J9…:revenue                 metric, scoped to its model
widget:01JA…   dashboard:01JB…       saved visualization / dashboard
subscription:01JC…  alert:01JD…      distribution
publicLink:01JB…:0                   public link (no ulid of its own)
embedToken:01JE…                     embed token, by its jti
```

### Edges

Edges always run **upstream → downstream** ("`from` feeds `to`"):

| Kind | Meaning |
|---|---|
| `reads` | the target queries the source (`table → dataset`, `dataset → widget`, `datasource → widget`) |
| `defines` | the source declares the target (`dataset → field`, `datasource → table`) |
| `usesField` / `usesMetric` | a widget spec (or a metric) names that reference |
| `places` | a dashboard shows that widget |
| `distributes` | a subscription/alert/link/token/share hangs off that dashboard or widget |

Two qualifiers carry the honesty of the whole feature:

* **`confidence`** — `certain` when the relationship is stored explicitly (a
  foreign key, a `datasetUlid` in a spec, a widget ulid in a layout);
  `inferred` when it was read out of raw SQL. Inferred edges are drawn dashed
  and always footnoted. They are a hint, never a claim.
* **`origin`** — on `places` edges only: `draft` or `published`. A dashboard
  that has not been republished since its last edit legitimately depends on
  **two** widget sets at once, and the impact analysis shows both. Hiding the
  published one would tell an editor it is safe to delete a widget that
  viewers are still looking at.

### The conservative SQL reader

`sql`-kind widgets and SQL-based models carry a raw statement. Table names are
extracted by `App\Services\Lineage\SqlTableExtractor`, a tokenizer built to
**under-report rather than lie**:

* comments, string literals, quoted identifiers (`"x"`, `` `x` ``, `[x]` on
  SQL Server) and Postgres dollar quoting are tokenized, so nothing inside
  them can be mistaken for a name;
* an unterminated literal or comment aborts the whole extraction — a
  half-read statement produces **no** edges rather than half-invented ones;
* CTE names are not tables; derived tables (`FROM (SELECT …) x`) are not
  tables; table-valued functions are not tables;
* `FROM` inside a function call is ignored, which is what keeps
  `EXTRACT(YEAR FROM order_date)` from inventing an `order_date` table — while
  `IN (SELECT … FROM audit)` is still read;
* a keyword where a name belongs stops the clause instead of guessing.

Missing a table costs one dashed line. Inventing one sends an editor chasing a
dependency that does not exist, so the trade is deliberate and one-directional.

**What it does not do:** it never sends SQL to a client. Only the table names
travel, and only through the lineage payload.

---

## API

All read-only, all under `auth:sanctum` + `org`, available to every role
(viewers included — the answers are already filtered to what they can open).

| Endpoint | Answers |
|---|---|
| `GET /api/v1/lineage/graph?node=&direction=&depth=` | one object's neighbourhood (`upstream` / `downstream` / `both`) |
| `GET /api/v1/lineage/impact?node=` | everything downstream, grouped by kind |
| `GET /api/v1/lineage/counts?type=dataset\|widget\|dashboard\|datasource` | `{ulid: count}` for a whole list page, in one call |
| `GET /api/v1/lineage/overview` | the whole workspace |
| `GET /api/v1/lineage/datasets/{ulid}/usage` | which widgets read which field/metric |

A node id that does not exist — or that resolves to something the caller may
not see — answers `404 resource.not_found`, exactly like a cross-tenant ulid.
Existence must not leak.

### Payload

```jsonc
{
  "data": {
    "root": { "id": "dataset:01J9…", "type": "dataset", "ulid": "01J9…",
              "name": "Vendas", "href": "/models/01J9…", "meta": {} },
    "nodes": [
      { "id": "datasource:01J8…", "type": "datasource", "ulid": "01J8…",
        "name": "Warehouse", "layer": "source",
        "href": "/connections/01J8…", "meta": { "engine": "pgsql" } }
    ],
    "edges": [
      { "from": "table:01J8…:public.orders", "to": "dataset:01J9…",
        "kind": "reads", "confidence": "inferred", "origin": null }
    ],
    "truncated": false,
    "depth": 8,
    "counts": { "upstream": 3, "downstream": 4 }
  },
  "meta": { "nodes": 7, "edges": 8 }
}
```

The impact payload is the same vocabulary, grouped:

```jsonc
{
  "data": {
    "node": { "id": "dataset:01J9…", "…": "…" },
    "total": 4,
    "groups": [
      { "type": "widget", "count": 2, "truncated": false,
        "items": [ { "id": "widget:01JA…", "name": "Receita por país",
                     "href": "/widgets/01JA…/edit", "…": "…" } ] }
    ],
    "truncated": false
  }
}
```

`field`, `metric` and `table` are **traversed through** but never listed as
impact — they are structure, not something that "breaks".

---

## Cost

The whole feature is built on one bounded load per organization.

* `LineageIndexBuilder` issues a **fixed** number of queries (ten), whatever
  the size of the workspace. There is no per-node lookup anywhere: every
  relationship is resolved in memory against maps keyed by id/ulid.
* Each query selects only the columns lineage needs and is capped at
  `lineage.max_objects` rows. Hitting a cap sets `truncated` on every answer
  derived from that index.
* The built index is cached per organization (`LineageCache`). Invalidation is
  a **version counter**, not a delete sweep: a write anywhere bumps
  `md:lineage:v:{org}`, the next read misses and rebuilds, and the orphan
  expires on its own TTL. That keeps invalidation O(1) on the default
  `database` cache store, which has no tag support. The bumps are wired as
  model hooks in `LineageServiceProvider`, so no writer has to remember them.
* Every traversal is a breadth-first walk bounded twice — by `max_depth` and
  by `max_nodes`. A walk that stops at either cap reports `truncated: true`
  and the UI says **"grafo truncado"** rather than drawing a confident-looking
  half-answer.
* The badge counts for a whole list page arrive in **one** request; a
  per-card endpoint would be exactly the N+1 this design exists to avoid.

### Configuration (`config/mad-dash.php` → `lineage`)

| Key | Env | Default | Meaning |
|---|---|---|---|
| `max_depth` | `MD_LINEAGE_MAX_DEPTH` | `8` | longest chain one graph request follows |
| `max_nodes` | `MD_LINEAGE_MAX_NODES` | `400` | nodes one neighbourhood may contain |
| `max_overview_nodes` | `MD_LINEAGE_OVERVIEW_NODES` | `800` | nodes the whole-workspace map may draw |
| `max_objects` | `MD_LINEAGE_MAX_OBJECTS` | `2000` | rows loaded per table when the index is built |
| `cache_ttl` | `MD_LINEAGE_CACHE_TTL` | `300` | how long a built index is served (0 disables the cache) |

---

## Permissions

The index is shared by the whole organization; visibility is decided per
request by `LineageScope`, which reads the two hidden-id lists `AccessPolicy`
computes. A member who cannot see a restricted connection (or a restricted
folder) does not see anything downstream of it either — not in the graph, not
in the impact notice, not in the badge counts, and not in the map. Admins and
owners see everything, as everywhere else.

An edge is only drawn when **both** of its ends survived that filter: a line
pointing at a hidden node would leak its existence.

---

## What is deliberately out of scope

* **Column-level lineage inside raw SQL.** The reader stops at table names.
  Resolving `SELECT a.x AS y` through three CTEs is a parser project, and a
  wrong column edge is worse than none.
* **Calculated-field → field edges.** Expression ASTs belong to the semantic
  layer; lineage does not reach into them.
* **Cross-connection lineage.** A table name is only ever scoped to the
  connection that mentioned it — two databases with an `orders` table are two
  different nodes, because they are two different tables.
* **History.** The graph describes the workspace as it is now. Dashboard
  versions already carry the "as published" story, which is why `places` edges
  are labelled `draft`/`published` instead.
