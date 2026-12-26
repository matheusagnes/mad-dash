# Business kits

Open **Home → Business kits**, or choose **Business kits** after a CSV upload.
The `/kits` page offers three recipes for a single indexed table. An editor,
administrator or owner chooses the table, maps compatible columns and validates
the mapping before creating a dashboard draft. No SQL or prebuilt model is required.

## Recipes and interpretation

| Kit | Required columns | Indicators | Row meaning |
|---|---|---|---|
| Sales | Sale date, numeric sale value | Row count, sum of values, average non-null value | One sale per row; consolidate line items first |
| Receivables | Due date, numeric outstanding balance | Count, sum and average of **positive** balances | One invoice per row; subtract payments in the source first |
| Operations | Activity date, numeric duration | Row count and average non-null duration | One activity per row; all durations in the same unit |

Each kit creates a KPI card, a monthly trend and a daily summary of the latest
50 days containing records. An optional category mapping adds a top-ten bar chart:
sales and receivables rank by total value; operations ranks by average duration.
The operations trend counts activities. The other trends sum the mapped values.

All available history is included. Sums and averages ignore null values; counts
include every matching row. Receivables applies `balance > 0` to every card, so
zero, negative and null balances are excluded from its counts as well.

An optional **status column + exact value** restricts every card to that status.
Without it, all statuses participate. Sales does not automatically deduct returns,
taxes, costs or cancellations. Operations includes open activities unless filtered.
The receivables schedule groups existing balances by due date; it is neither a cash
forecast nor an overdue classifier.

Currency is explicit: no symbol, BRL, USD or EUR. This is formatting, not currency
conversion. Operations keeps the duration unit from the source. The review explains
these definitions and records the source, selected fields and inclusion rule in
the generated dashboard and model descriptions.

## Reader explanations

Every newly generated card also carries a reader definition derived from its
actual recipe: row count, sum or average, non-null handling, fixed filters,
grouping and the top-ten/latest-fifty limit where applicable. **Validate mapping**
shows these texts before creation. An optional reader-facing source label can be
entered explicitly; the system does not fill it from connection credentials,
database paths or SQL. Changing that label invalidates the current review.

The same definitions and source text are saved in each card's
`display.style.readerNotes`. Readers can open **About this analysis** in the
ordinary analysis reader and dashboard information/fullscreen views. Embeds and
public readers receive the published version when shared. Units come from the
rendered formats, as described in [reader information](analysis-editor.md#reader-definitions-source-notes-and-units).

The text is a starting explanation for the generated recipe. It must be reviewed
if an author changes the calculation later; it is not continuously regenerated.
Existing kits and user-authored definitions are not rewritten. Generated
definitions that exceed the 2,000-character reader limit are rejected during
preview and creation rather than truncated.

## Result and access

Creation uses the same checks as the editors do, in one app-database
transaction. Every card is a normal model widget; every generated object can be edited
with the existing builders. The result is a draft and is not automatically published,
shared or scheduled. No new kind of widget or dashboard is introduced.

The field list and mapping validation use the cached schema through the existing
table model builder. They run no customer queries and create no objects. Widget data
loads through the regular render pipeline after creation. If source types change,
sync the connection before mapping again. Unsupported table/column names follow the
same rules as creating a semantic model from the table.

All endpoints require authentication, current organization and editor-or-higher role.
Every source lookup goes through `catalog` and its permissions.
An inaccessible or foreign-organization connection returns 404. Viewer access returns
403. A failed write rolls back the model, widgets and dashboard together.

## API

```text
GET  /api/v1/browse/business-kits/fields?datasource=<ulid>&table=<name>
POST /api/v1/browse/business-kits/preview
POST /api/v1/browse/business-kits
```

Preview and creation accept the same payload:

```json
{
  "kit": "sales",
  "datasource": "<connection-ulid>",
  "table": "orders",
  "name": "Sales overview",
  "description": "One row per sale; only paid orders are included.",
  "locale": "en",
  "readerSource": "Company ERP sales",
  "mapping": {
    "date": "order_date",
    "value": "total",
    "group": "channel",
    "status": "status"
  },
  "statusValue": "paid",
  "currency": "BRL"
}
```

`kit` is `sales`, `receivables` or `operations`. `group`, `status`, `statusValue`,
`currency` and `description` are optional; a status mapping requires a nonempty
status value. Dates must map to date/datetime fields, values to numbers, status to
text, and categories to text/number/boolean. `labels` optionally supplies content
names for `count`, `sum`, `avg`, `kpis`, `trend`, `breakdown` and `detail`; the Studio
sends translated names. The API defaults to English content labels.

`locale` is optional (`pt-BR`, `en`, `es`, default `en`) and selects the generated
explanation language. `readerSource` is optional plain text, up to 300 characters;
blank text is omitted. Neither field changes the query or access policy.

Preview returns card names, types and `readerNotes` without SQL or persisted objects.
Creation returns the standard dashboard representation with HTTP 201. Validation
errors use `validation.failed`, with a field detail for incompatible mappings.

## Verification

`backend-go/engine/kit` and the recorded answers render every generated card against a real SQLite fixture,
checks totals, null treatment, status filtering and currency, rejects incompatible
mappings, verifies rollback, and exercises viewer, restricted-source and cross-tenant
boundaries. Frontend tests cover validation before saving, invalidating review when
fields change, recoverable errors and viewer controls. `e2e/first-value.spec.ts` covers
CSV upload → kit mapping → rendered dashboard in Portuguese and a phone viewport.
`e2e/kit-reader-notes.spec.ts` covers previewed text → draft creation → saved reader
with the paid-sales total from the isolated business fixture. API tests verify
preview/saved/rendered text equality, null handling and source omission; sample
tests cover fixed dates in all three languages and preservation of edited notes.
