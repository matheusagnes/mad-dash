# Models as code

The semantic layer ([Models](semantic-layer.md)) is a set of definitions: tables, joins
with their cardinality and keys, fields, calculated expressions, metrics, semantic types
and materialization settings. Everything a number on a dashboard depends on lives there.

This page is about keeping that in **git** — as YAML files you edit, review in a pull
request, validate in CI, and apply to another environment. The model builder in the
studio stays the fast way to author one; the files are how a team reviews, promotes and
audits what was authored.

```
laravel mad-dash:export   --org=acme --out=semantic/    # database → files
laravel mad-dash:validate semantic/                     # files alone (CI)
laravel mad-dash:import   semantic/ --org=acme --dry-run
laravel mad-dash:import   semantic/ --org=acme
```

`laravel` runs a command from the `backend/` folder. With a compiled server it is
`./mad-dash mad-dash:export …`, and `go run . mad-dash:export …` needs nothing but Go.
`--org` may be left out while there is only one organization.

Everything below is implemented. There is deliberately **no git client inside mad-dash**
— see [What is deliberately not here](#what-is-deliberately-not-here).

---

## Layout

`mad-dash:export` writes:

```
semantic/
├── index.yaml            every model at a glance (generated, advisory)
└── models/
    ├── paid-orders.yaml  one file per model, named after its slug
    └── sales.yaml
```

One file per model is not cosmetic. It is what makes `git log -- models/sales.yaml`
answer "who changed the revenue metric", what makes two people editing two models a
clean merge, and what lets a `CODEOWNERS` rule put the finance models behind the finance
team.

`index.yaml` is generated for humans and review bots. The import **ignores it** and reads
the model files themselves, so a hand-written directory never has to maintain it; a stale
index is reported as a warning, never as a failure.

Files may also live at the root (`semantic/sales.yaml`) — a repository that prefers that
layout works unchanged. Anything else in the directory (a README, a workflow file, a
`CODEOWNERS`) is ignored.

## The format

### A full example

Every feature of the semantic layer in one file:

```yaml
# mad-dash semantic model — models as code (format version 1).
#
# Edit this file, review it in a pull request and import it.
#
# Reference: docs/models-as-code.md
version: 1
model: sales
name: Sales
description: |-
  Orders joined to customers and to their items.
  Owned by the revenue team.
source: demo-sales-sqlite
collection: vendas
status: active
primary: o
tables:
  - alias: o
    table: orders
    key:
      - id
  - alias: c
    table: customers
    schema: public
    key:
      - id
  - alias: i
    table: order_items
    key:
      - id
joins:
  - left: o
    right: c
    type: left
    cardinality: one
    'on':
      - left: customer_id
        right: id
  - left: o
    right: i
    type: left
    cardinality: many
    'on':
      - left: id
        right: order_id
fields:
  - name: order_date
    label: 'Order date'
    type: date
    table: o
    column: created_at
  - name: status
    type: string
    table: o
    column: status
  - name: total
    label: Total
    type: number
    table: o
    column: total
    semantic_type: currency
    format:
      currency: BRL
      decimals: 2
      compact: false
  - name: country
    label: Country
    type: string
    table: c
    column: country
    semantic_type: country
  - name: product
    label: Product
    type: string
    table: i
    column: product
  - name: total_with_tax
    label: 'Total with tax'
    type: number
    expression: 'total * 1.1'
  - name: net_total
    label: 'Net total'
    type: number
    expression: 'round(coalesce(total_with_tax, 0) - 5, 2)'
metrics:
  - name: revenue
    label: Revenue
    agg: sum
    field: total
  - name: paid_revenue
    label: 'Paid revenue'
    agg: sum
    field: total
    filters:
      - field: status
        op: '='
        value: paid
  - name: orders_count
    agg: count
    field: '*'
  - name: buyers
    label: Buyers
    agg: countDistinct
    field: country
materialization:
  mode: table
  schedule:
    kind: daily
    hour: 5
    timezone: America/Sao_Paulo
```

A SQL-based model (`base: sql`) replaces `primary`/`tables`/`joins` with the statement and
its parameters:

```yaml
version: 1
model: paid-orders
name: 'Paid orders (SQL)'
source: demo-sales-sqlite
status: active
base: sql
sql: |-
  SELECT o.id AS id, o.total AS total, o.created_at AS created_at, c.country AS country
  FROM orders o JOIN customers c ON c.id = o.customer_id
  WHERE o.status = 'paid' AND (:country IS NULL OR c.country = :country)
params:
  - name: country
    type: string
fields:
  - name: id
    label: 'Order id'
    type: number
    column: id
  - name: total
    label: Total
    type: number
    column: total
metrics:
  - name: revenue
    label: Revenue
    agg: sum
    field: total
```

### Key reference

| Key | Required | Meaning |
| --- | --- | --- |
| `version` | yes | Format version. Currently `1`. An unknown or missing version is **refused** |
| `model` | yes | The model's slug — its identity in every environment |
| `name` | yes | Display name (≤ 255 chars) |
| `description` | no | Free text (≤ 2000 chars) |
| `source` | yes | The connection this model reads from — see [Slugs](#slugs-and-collision-rules) |
| `collection` | no | The folder slug the model is filed under |
| `status` | no | `draft` (default) or `active` |
| `base` | no | `sql` for a raw-SELECT model. Absent = table mode |
| `primary` | table mode | Alias of the primary table |
| `tables[]` | table mode | `alias`, `table`, `schema?`, `key?` |
| `joins[]` | no | `left`, `right`, `type` (`left`/`inner`), `cardinality?` (`one`/`many`), `on[]` of `{left, right}` |
| `sql` | sql mode | The base SELECT, as a literal block |
| `params[]` | no | `name`, `type` (`string`/`number`/`date`/`date_range`), `default?`, `required?`, `multiple?`, `column?`, `op?`, `time?`: [filters in SQL](dashboard-filters.md#in-sql) |
| `fields[]` | yes | `name`, `label?`, `type`, then either `table`+`column` (`column` alone in sql mode) or `expression`; plus `description?`, `semantic_type?` and `format?` |
| `segments[]` | no | `name`, `label?`, `description?` and `filters` of `{field, op, value?}` |
| `metrics[]` | no | `name`, `label?`, then either `agg`, `field`, `percentile?` and `filters?` of `{field, op, value?}` or `{segment}`, or `expression` over other metrics; plus `description?`, `semantic_type?` and `format?` |
| `materialization` | no | `mode` (`off`/`table`) and `schedule` (`kind`, `hour`, `weekday?`, `monthday?`, `timezone`) |

Everything these keys accept — identifier shapes, join-graph rules, the expression
grammar and its function allowlist, semantic-type pairings, metric aggregations, every
cap — is exactly what [semantic-layer.md](semantic-layer.md) documents. There is no
second set of rules for files: import runs the **same** checks the model
builder saves through, so a file and a form report identical errors.

### Naming

The document is snake_case where the stored definition is camelCase, plus one key
renamed for readability. This is the complete list of differences — there are no others:

| document | definition | why |
| --- | --- | --- |
| `tables[].table` | `tables[].name` | `name` already means "field name" three keys down |
| `fields[].semantic_type` | `fields[].semanticType` | snake_case |
| `fields[].format` | `fields[].formatOptions` | snake_case, and shorter |
| `metrics[].semantic_type`, `metrics[].format` | `metrics[].semanticType`, `metrics[].formatOptions` | the same as in a field |
| `metrics[].filters` | `metrics[].filter` | it is a list |

The exporter writes `'on':` quoted, because `on` is a reserved word in YAML 1.1 and the
dumper stays conservative about it. A hand-written `on:` is read as the string it looks
like, so you never have to type the quotes yourself — the exporter just puts them back.

**Enum values are not renamed.** `agg: countDistinct` keeps its camelCase, because it is
the vocabulary the validator, the API errors and the UI already share; forking it here
would mean two spellings for one concept.

### Unknown keys are errors

A typo (`semanticType` instead of `semantic_type`, `keys` instead of `key`) fails
validation at the exact path, with the closest known key suggested:

```
models/sales.yaml.tables[0] has unknown keys: keys. Did you mean "key"?
```

Silently ignoring it would mean noticing months later that the money column is not
formatted as money.

### Version refusal

`version:` is mandatory and is checked before anything else. A file written by a newer
mad-dash may use keys this build would drop on the floor, and dropping half a model is
worse than refusing to read it:

```
Unsupported model format version 2. This build reads version 1 only.
```

`details.reason` is `unsupported_version` (or `missing_version`), so a CI step can tell
"you need to upgrade mad-dash" apart from "this file is wrong".

## Determinism

**Exporting twice with nothing changed produces byte-identical files.** This is the
property everything else rests on: without it, a `git diff` stops meaning "someone
changed the model" and starts meaning "someone ran the exporter". A test pins it.

It holds because everything variable is excluded by construction:

- no timestamps, no generator version, no export metadata;
- no ULIDs, ids, row counts or content hashes;
- a fixed key order at every level;
- **defaults are omitted** — a label equal to the field name, an empty metric filter, a
  null schema, `required: false`. Export leaves them out and the validator puts them
  back on import, so nothing is lost and no diff carries noise.

Models are written in slug order, and so is the index.

### Comments

YAML has comments and hand-written files should use them; **import never rewrites your
files**, so anything you wrote survives there forever.

Export regenerates the file from the database and therefore cannot preserve comments in
general. There is one exception, chosen because it
is the one that matters in practice: the **leading comment block**. If a file already
exists, its header (the contiguous `#` lines at the very top) is read back and re-emitted
verbatim, so a `# owned by @data-platform` banner survives every re-export. Comments
anywhere else in a re-exported file are lost.

Export never deletes a file. One that no model has any more is named in a warning, and
stays until you remove it.

## Slugs and collision rules

Files carry **slugs, never ULIDs**. A ULID is meaningless in a pull request and different
in every environment, so a file carrying one could only ever be applied back to the
database it came from.

| Reference | Comes from | If it does not resolve on import |
| --- | --- | --- |
| `model:` | `datasets.slug`, unique per organization | created |
| `source:` | derived from the connection name | **conflict** |
| `collection:` | `collections.slug`, unique per organization | created |

**Connections** have no slug column of their own (everything else addresses them by
ULID), so the slug is derived from the name, without accents. Two connections can legitimately
slugify to the same value ("Sales DB" and "sales db"), so the derivation is
disambiguated deterministically — the connections are walked in `id` order, the first
keeps the bare slug and each later collision gets `-2`, `-3`, … (the same convention
dataset slugs already use). The identical walk runs on import, so the mapping is stable
in both directions as long as the set of connections is. On import, a `source:` that
matches no derived slug is also matched against the connection **name**,
case-insensitively — which is what someone hand-writing a file naturally types.

A connection is **never created by an import**: it carries credentials, and inventing one
would mean inventing a database to point it at. A **folder** is the opposite — it holds
nothing but a display name — so a missing one is created from its slug
(`vendas-br` → "Vendas Br"). Folder names are not synced; only membership is.

More refusals, all deliberate:

- **A slug held by a trashed model.** The unique index spans soft deletes, so importing
  onto it would either fail at the database or silently resurrect something. Restore the
  model (or empty the trash) first — `details.reason` is `slug_in_trash`.
- **A folder in the trash**, for the same reason: `details.reason` is
  `collection_in_trash`. A model that was already in it stays where it is.
- **Moving a model to a different connection.** Every widget, cache key and materialized
  table hangs off it, and the studio does not allow it either
  (`details.reason` is `source_change_unsupported`).
- **A slug that belongs to a model you may not see.** An editor without access to a
  restricted connection or folder gets neither its models in the archive nor its name in
  the list of connections; `details.reason` is `slug_taken`. The commands see everything.

## Importing

```
laravel mad-dash:import semantic/ --org=acme [--dry-run] [--prune] [--json]
```

Import runs in two phases, always. The **plan** reads, resolves and validates everything
without writing a byte; the **apply** walks the plan it was given. `--dry-run` is
therefore not a simulation of the import — it *is* the import, minus the last step. A
green dry-run in CI is a promise, not an estimate.

### The diff

```
$ laravel mad-dash:import semantic/ --org=acme --dry-run
  Status     Model        Detail
  conflict   churn        dataset.unknown_field: Metric 'rate' references unknown field 'custmers'.
  created    assinaturas  models/assinaturas.yaml
  updated    sales        fields (+net_total ~total), metrics (-margin)
  unmanaged  ad-hoc-2024
1 created, 1 updated, 6 unchanged, 1 conflicting, 0 to the trash, 1 without a file.
```

| Outcome | Meaning |
| --- | --- |
| `created` | a file for a model this organization does not have |
| `updated` | the model exists and the file says something different |
| `unchanged` | file and database already agree (the common case in CI) |
| `conflict` | the file cannot be applied as written — the error says why |
| `removed` | the organization has this model, no file does, and `--prune` was given |
| `unmanaged` | the same, **without** `--prune`: reported, and left alone |

Changes are described **by name** ("the fields `net_total` and `total` moved"), never by
value — the values are in the diff of the file you are already reading. That is also what
keeps a model's base SELECT off the wire when the diff is rendered in the browser.

Both sides of the comparison are canonicalized first, so a file that spells a default
out explicitly, or orders its keys differently, is correctly reported as **no change at
all**.

### Errors keep their vocabulary

A conflict carries the original error code and details — the same ones the model builder
shows and the same ones the frontend translates under `errors:<code>`:

| Problem | Code | Details |
| --- | --- | --- |
| Broken YAML | `validation.failed` | `reason: malformed_yaml`, `line` |
| Missing / unknown `version` | `validation.failed` | `reason: missing_version` / `unsupported_version` |
| Unknown key | `validation.failed` | `field`, `unknown`, `suggestion` |
| Calculated field that will not parse | `dataset.invalid_expression` | `field`, `line`, `col` |
| Metric over a missing field | `dataset.unknown_field` | `metric`, `field`, `suggestion` |
| Unresolvable connection | `validation.failed` | `reason: unknown_source`, `available` |
| Two files, one model slug | `validation.failed` | `reason: duplicate_model`, `files` |

### Deleting

`--prune` is the **only** way an import deletes anything. Without it, a model that exists
here and has no file is reported as `unmanaged` and left alone — the right default for an
organization that keeps some models in git and builds others in the UI.

With it, those models are moved to the **trash** (a soft delete), so a mistaken prune is
undone from `/lixeira` rather than from a backup. An interactive run asks for
confirmation first; in CI (non-interactive) the flag *is* the confirmation.

### All or nothing

The apply runs inside one transaction. A directory is a coherent description of a
semantic layer — half of it applied is a state nobody described and nobody reviewed. A
failure anywhere rolls back everything, including models already written earlier in the
same run.

### Exit codes

| Code | Meaning |
| --- | --- |
| `0` | applied, or nothing to do |
| `1` | conflicts, a failed apply, or a declined confirmation |
| `2` | bad invocation (no such directory, unknown `--org`) |

## Validating in CI

```
laravel mad-dash:validate semantic/ [--engine=pgsql] [--json]
```

`mad-dash:validate` reads **bytes and nothing else** — no database, no connection, no
organization. That boundary is the whole design: a pull request is reviewed on a runner
that has the repository and little else.

It reports:

- YAML that does not parse, with the line;
- a missing or unknown `version:`;
- unknown keys at any level, with the nearest known key suggested;
- a definition the real validator refuses — broken join graphs, calculated fields that do
  not parse (with `{line, col}`), metrics over fields that do not exist (with a "did you
  mean"), every cap in [semantic-layer.md](semantic-layer.md#limits--caps);
- two files claiming the same model.

It deliberately does **not** report what it cannot know offline: whether the `source:`
connection exists, whether the folder exists, or whether importing would create or
update. Those need a database, and they are what `mad-dash:import --dry-run` is for.
A check that cries wolf gets switched off, and then it checks nothing at all.

Two severities: **errors** fail the check (exit 1); **warnings** — a file named
differently from the model it declares, a stale `index.yaml` — are reported and never
fail a build.

SQL-based models are guarded fail-closed by default, which is the strictest reading:
anything that passes here passes on every engine. A model that leans on one engine's
literal syntax can name it with `--engine=`.

| Exit code | Meaning |
| --- | --- |
| `0` | every file parses, versions and validates |
| `1` | at least one file would not import |
| `2` | the directory does not exist (a wrong path in a workflow file) |

`--json` writes the findings to standard output for a step that annotates the diff. What
a person reads goes to standard error, so both are there after `--json > report.json`:

```json
{
  "ok": false,
  "models": 7,
  "errors": 1,
  "warnings": 0,
  "findings": [
    {
      "severity": "error",
      "file": "models/sales.yaml",
      "model": "sales",
      "code": "dataset.invalid_expression",
      "message": "Field 'net_total': unexpected token at line 1, col 24.",
      "details": { "field": "net_total", "line": 1, "col": 24 }
    }
  ]
}
```

### GitHub Actions

Drop this in `.github/workflows/semantic-layer.yml`:

```yaml
name: Semantic layer

on:
  pull_request:
    paths:
      - 'semantic/**'

jobs:
  validate:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version-file: backend/go.mod

      # Reads the YAML files only — no database, no connection, no secrets.
      - name: Validate models
        working-directory: backend
        run: go run . mad-dash:validate ../semantic/ --json > ../semantic-report.json

      - name: Upload findings
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: semantic-report
          path: semantic-report.json
```

To go further and check the plan against a real environment, add a job on the
protected branch that runs the dry run with a token-scoped `.env`:

```yaml
  plan:
    runs-on: ubuntu-latest
    needs: validate
    steps:
      - uses: actions/checkout@v4
      # …set up Go and the variables of the target environment…
      - name: Dry-run the import
        working-directory: backend
        run: go run . mad-dash:import ../semantic/ --org=acme --dry-run --json
```

## In the studio

**Settings › Modelos como código** carries the two moments a browser beats a shell:

- **Download** the organization's models as a `.zip` of YAML — the identical bytes
  `mad-dash:export` writes, ready to commit;
- **Upload** an archive, read the dry-run diff on screen, then apply it.

The diff is not decoration: applying an archive can rewrite every model in the
organization, so the apply button only becomes usable after the plan has been shown, and
a single conflicting file blocks the whole apply. The prune checkbox mirrors the CLI flag.

Roles mirror the API: downloading and planning are **editor+**, applying is **admin+**.

The plan endpoint is stateless (it stores nothing), so the archive is uploaded again for
the apply. A server-side staging area for half-applied imports would be a whole lifecycle
— expiry, quotas, cleanup, a way to leak a definition to the next caller — bought for one
saved upload of a few kilobytes.

## What is deliberately not synced

| Not in the files | Why |
| --- | --- |
| **Query results and caches** | Derived data. A file describing them would be stale the moment it was written |
| **Connection credentials** (host, user, password, SSH keys, warehouse JSON) | They belong to an environment, not to a model. The file names the connection and nothing else, which is exactly what lets one directory apply to staging *and* production |
| **Materialization run state** (`last_run_at`, row counts, status, cache token) | Facts about a job that ran against one specific database. The mode and schedule *are* synced; claiming a freshness the target environment does not have is the one lie a BI tool must not tell |
| **ULIDs, ids, timestamps, `version`, `definition_hash`** | Environment plumbing. A diff full of them would drown the one line that actually changed |
| **Widgets, dashboards, subscriptions, alerts, permissions** | A different scope. This is the semantic layer — the definitions numbers are computed from |
| **Folder display names** | Only membership is synced; a missing folder is created from its slug |

## What is deliberately not here

**There is no git client inside mad-dash.** No remote to configure, no personal access
token to store, no webhook to receive, no branch to check out, no automatic pull.

That is a decision, not a gap. A BI server that clones repositories needs credential
storage, host-key trust, merge-conflict resolution, a webhook endpoint exposed to the
internet and an answer for "what happens when the pull fails at 3am" — and every one of
those is something your CI already does, with the audit trail your organization has
already approved. mad-dash reads and writes files; your repository does the versioning,
the review and the merge; your pipeline moves the bytes between them.

Concretely, the workflow that replaces it is four lines:

```yaml
- run: ./mad-dash mad-dash:validate semantic/            # on every pull request
- run: ./mad-dash mad-dash:import semantic/ --org=acme --dry-run   # on the merge queue
- run: ./mad-dash mad-dash:import semantic/ --org=acme             # on deploy
```

Aggregate-aware routing and per-model access rules in the file remain outside this
semantic YAML workflow. To transport widgets and dashboards alongside their models,
use [solution packages](solution-packages.md).

## See also

- [semantic-layer.md](semantic-layer.md) — the definition format, the expression
  grammar, fan-out, semantic types, materialization
- [self-hosting.md](self-hosting.md) — running the commands in a container
- [api-errors.md](api-errors.md) — the error codes an import reports
