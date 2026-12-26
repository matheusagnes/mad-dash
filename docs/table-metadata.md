# Table metadata

Make a raw database **presentable** without modelling it.

A freshly connected warehouse shows `cust_id_fk`, `tot_amt_cnts` and `is_del`
everywhere a name reaches a human — the browse catalog, the table preview, the
model builder's pickers, the schema tree, the titles X-ray generates. Table
metadata lets an admin fix that once, per connection:

| Level | What can be set |
|---|---|
| Table | display name, description, hidden, **primary label column**, owner, what its rows are, only for creators, in the [library](metrics.md#the-library) |
| Column | display name, description, hidden, **semantic type**, format options, **FK display target** |

It is the layer between "a connection exists" and "somebody built a semantic
model": everything here is per *physical table and column*, so it applies to
tables nobody has modelled yet.

---

## 1. The contract: advisory presentation, never a query input

**Nothing stored here changes what any saved widget queries or returns.**

- Hiding a column removes it from **pickers, previews and generated models**. A
  widget whose spec already selects that column keeps running and keeps
  returning the same bytes.
- A semantic type produces a **format hint**, exactly like the one a dataset
  field carries. It never changes an aggregation, a filter or a `SELECT` list.
- An FK remap replaces a *displayed cell* with the target's label. The value
  underneath is untouched, nothing downstream reads the label back, and the SQL
  the preview ran is byte-for-byte what it would have been.

This is what makes the screen safe to hand to an admin: curating a customer's
schema does not require auditing every dashboard first. The guarantee is pinned
by a recorded case that renders one saved widget before and after applying every kind of
metadata at once and asserts the payload is identical.

The one place hiding *does* change an artefact is **creating** something new:
"criar modelo a partir desta tabela" seeds the generated definition from the
metadata (labels, semantic types, and no hidden columns), so the modelling step
starts correct instead of blank. Once saved, that definition is an ordinary
model the user owns — changing the metadata afterwards does not rewrite it.

---

## 2. Where it applies

| Surface | Effect |
|---|---|
| `/browse` connection list | hidden tables are excluded from `tablesCount` |
| `/browse` table list + search | hidden tables are filtered out **in SQL** (so `meta.total` and the pager stay honest); rows carry `displayName`; a hidden column never appears as a "matched in:" hit |
| `/browse` table preview | hidden columns dropped from `columns` **and** from every row; each column carries `label`, `description`, `semanticType`, `formatOptions`, `fk`; FK columns show the target's label |
| `/browse` column profile | hidden columns are not profiled at all (they would burn one of the 16 **column** slots — each column costs up to four aggregates, and the builder caps a query at 50) and never appear in the payload |
| Model builder › Tables | hidden tables/columns are not offered; a curated column name becomes the field's starting label |
| Connection detail › schema tree | display names, with the physical name kept in the `title` |
| X-ray widget titles | inherited through the seeded model's field labels ("Receita por país" instead of "Tot amt cnts por cty") |

The **physical name is never lost**: every payload keeps `name` (the client
still needs it to address the column), and the UI shows it beside the label
whenever the two differ.

### Who finds a table

| | List, search and pickers | Dictionary, preview and profile |
|---|---|---|
| **Hidden** | nobody | whoever has its address |
| **Only for creators** | editors and administrators | editors and administrators; it does not exist for a reader |

Neither is a rule of access to the data: saved analyses over the table keep answering to
everybody who may open them. To close data, use [the access rules](studio-row-security.md).

**What its rows are** (people, products, transactions, events, places or reference) and the
**owner** only tell readers what they are looking at.

---

## 3. Semantic types — one vocabulary

`semanticType` reuses the **dataset field vocabulary** rather than inventing a
second one:

```
currency | percent | quantity   (numeric columns only)
country | url | email | identifier   (textual columns only)
```

with `formatOptions {currency, decimals, compact}` under a numeric intent. The
pairing is enforced at save time against the storage type mad-dash infers from
the engine's native type (`engine/meaning`), which is exactly the type
the model builder will write when the table is seeded into a definition — so an
intent that is accepted here is an intent the generated model can save.

Attempting `currency` on a text column answers `422 validation.failed` with
`details.reason = semantic_type_mismatch`.

### Reading a column as another type

`readAs` says that the values of a column of text or numbers are of another type: a day written as
`31/12/2026`, seconds since 1970, a number with a decimal comma. It has a `type` and a `read`, with the
words of [the models](semantic-layer.md#reading-a-column), and every model made from the table starts
with it. The models that exist do not change. It takes the place of the semantic type, which was for
the type of the column.

In SQLite, and so in what people upload, a date is a text. A column that has only ISO 8601 dates in
the first rows is already read as a date, and the answer of the columns has it in `found`. What a
person says wins over it: `{"type": "string", "read": ""}` says that the column is a text after all,
and `null` goes back to what was found.

---

## 4. FK display remapping

> "Show `customers.name` wherever `customer_id` appears."

A column stores `fk_table`, `fk_key_column` (what it matches on) and an optional
`fk_label_column`. When the label column is left empty, the **target table's own
`label_column`** is used — so setting `customers.label_column = name` once makes
every id pointing at `customers` read as a name.

### One batched lookup, never one per row

The naive implementation ("for each row, select the label") turns a 50-row
preview into 50 queries against a customer database. Instead:

1. every FK column of the preview is grouped by its **target** — the triple
   (target table, key column, label column);
2. the distinct raw values of all columns in a group are collected from the rows
   already in memory;
3. **one** `SELECT key, label FROM target WHERE key IN (…)` per group resolves
   every one of them.

So the query count equals the number of **distinct targets** in the preview —
one, in the common case of several id columns pointing at the same lookup table
— and it does not move when the preview goes from 5 rows to 500. Two ids
pointing at two different tables genuinely cost two lookups: a single statement
would have to UNION relations whose key types need not match, which no supported
engine accepts portably. `metadata.fk_max_targets` caps the total either way.

A query-count test asserts exactly this (`query_runs` rows with
`source = fk_remap`).

### Fallbacks

| Situation | What the preview shows |
|---|---|
| the label row exists | the label |
| no row for that id | **the raw id** (never a blank cell) |
| the lookup fails (target dropped, permission revoked, type mismatch) | the raw ids, and a debug log line |

A remap must never be the reason a table cannot be looked at.

### Safety

Target table / key / label are checked against the semantic layer's identifier
rule at **write** time and again at **read** time, then quoted by the engine's
own grammar; values travel as positional bindings. The statement goes through
the package `sources` like every other read, so it runs on the same read-only session and is audited.

---

## 5. Sync safety: orphans, not deletions

`mad-dash:sync-schemas` (and every other path that refreshes a cached schema)
reconciles metadata against what introspection now reports.

- a row whose table or column is no longer reported gets `orphaned_at` **stamped**;
- a row that comes back gets it **cleared** and resumes working as before;
- **nothing is ever deleted automatically.**

A customer schema changes for boring reasons — a migration renames a column, a
view is dropped and recreated — and losing the label somebody typed because a
deploy renamed a column away and back within the hour would be the fastest way
to make the whole feature untrustworthy.

Orphans are listed in the admin UI with a **"Limpar órfãos"** action, which is
the only thing that deletes them.

The reconciliation is one `SELECT` of the (sparse) metadata rows plus at most
two bulk `UPDATE`s per table — never a query per column.

---

## 6. Performance

- One connection's metadata loads once in a request, with one query for its tables and one
  for their columns, so applying it to 200 columns costs nothing more.
- The key of a kept column profile has a fingerprint of the metadata, so hiding a column
  leaves behind a profile computed before the change.

### Configuration

| Env | Default | Meaning |
|---|---|---|
| `MD_METADATA_FK_MAX_VALUES` | `200` | different ids in one lookup |
| `MD_METADATA_FK_MAX_TARGETS` | `8` | lookups in one preview |

---

## 7. The admin UI

**Settings › Metadata**, for administrators, for [analysts](access-groups.md#parts-of-the-administration)
and for who manages the connection. The API has the same rule.

Pick a connection → find a table (search + `Todas / Visíveis / Ocultas`) → edit
its columns:

- **inline editing** of display name, hidden, semantic type and currency;
- an expandable row for the description and the FK target;
- **bulk actions**: hide every `*_id`-shaped column, hide/show the selection,
  apply a semantic type to the selection (columns whose storage type cannot take
  the intent are skipped rather than failing the batch);
- a **live preview** of the effect, rendered from the draft, before saving;
- **"restaurar padrão"** per column — clears every override; saving then deletes
  the stored row entirely, so it is a real reset rather than an override that
  happens to match the default;
- an **orphan banner** with the list and the cleanup action.

Edits accumulate in a local draft and travel in **one request and one
transaction**: column work is bulk work, and a save-per-keystroke would turn one
decision into forty chances to leave the schema half curated. Only what actually
changed is sent.

---

## 8. API

| Method | Path | Role |
|---|---|---|
| `GET` | `/api/v1/metadata/datasources/{ulid}` | any member who can see the connection |
| `GET` | `/api/v1/metadata/datasources/{ulid}/tables?q=&hidden=&page=` | admin, `data` or who manages the connection |
| `GET` | `/api/v1/metadata/datasources/{ulid}/columns?table=` | admin, `data` or who manages the connection |
| `GET` | `/api/v1/metadata/datasources/{ulid}/orphans` | admin, `data` or who manages the connection |
| `PUT` | `/api/v1/metadata/datasources/{ulid}` | admin, `data` or who manages the connection |
| `DELETE` | `/api/v1/metadata/datasources/{ulid}?table=&column=` | admin, `data` or who manages the connection |
| `DELETE` | `/api/v1/metadata/datasources/{ulid}/orphans` | admin, `data` or who manages the connection |

The **map** is readable by any member because it is what the data browser, the
model builder and the schema tree render names from — gating it would un-apply
the feature for everyone but admins. It carries no data, only labels an admin
chose. Everything else is administrative.

A connection the caller cannot see is a `404`, never a `403` (existence must not
leak).

### The write payload

```jsonc
PUT /api/v1/metadata/datasources/{ulid}
{
  "table": "orders",
  "attributes": {                    // omit to leave the table row alone
    "displayName": "Pedidos",
    "description": null,             // null clears
    "hidden": false,
    "labelColumn": "numero"
  },
  "columns": [                       // a bulk action is just many entries
    { "column": "total_cents",
      "displayName": "Valor total",
      "semanticType": "currency",
      "formatOptions": { "currency": "BRL", "decimals": 2 } },
    { "column": "customer_id",
      "displayName": "Cliente",
      "fk": { "table": "customers", "keyColumn": "id", "labelColumn": "name" } },
    { "column": "due", "readAs": { "type": "date", "read": "dmy" } },
    { "column": "is_del", "hidden": true }
  ]
}
```

Omitted keys are left alone; an explicit `null` clears that one override.
A new `semanticType` drops the `formatOptions` chosen for the old one, unless the
same patch brings others.
Clearing **every** attribute of a column deletes its row rather than storing a
document full of nulls.

Refusals are `422 validation.failed` with `details.reason` one of
`unknown_table`, `unknown_column`, `invalid_semantic_type`,
`semantic_type_mismatch`, `invalid_format_options`, `invalid_reading`, `invalid_fk`,
`unsupported_identifier`, `invalid_value`.

---

## 9. Storage

`table_metadata` and `column_metadata`, both keyed by **name**
(`data_source_id` + `table_name` [+ `column_name`]) — never by a foreign key to
`browse_tables`, which is a derived index fully rebuilt on every sync and would
therefore destroy the rows that orphan-marking exists to survive.

The boolean column is `is_hidden`. The API spells it `hidden`.
