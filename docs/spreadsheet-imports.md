# Spreadsheet imports and recurring updates

Open **Connections → Upload spreadsheet**, or use the first-run spreadsheet
action. The same dialog accepts UTF-8 CSV and XLSX files. For a workbook, select
the worksheet containing your table; its first non-empty row supplies headers.

## Review before importing

The server reads the entire selected sheet before enabling import. The review
shows ten sample rows, total row count and editable column types: text, integer,
decimal and ISO date/time. Types are inferred across all rows, including rows
after the original CSV importer's 500-row sample. Mixed numeric/text columns
become text, and text identifiers such as `00123` retain their leading zeros.
Choosing an incompatible type reports the column and row; **Use detected types**
recovers the original inference. CSV decimal values use a period. Locale-specific
decimal strings remain text until corrected in the source file.

XLSX date cells become ISO strings, and boolean cells become `true`/`false` text.
Formatting, images and macros are not imported. Formula cells use their saved
results, with a visible count in the preview; nothing executes or recalculates
formulas. Missing or empty cached formula results and spreadsheet error cells
are refused. Recalculate and save in Excel, or export a sheet containing values.
OpenSpout provides the streaming XLSX reader; see its
[reader documentation](https://github.com/openspout/openspout/blob/4.x/docs/documentation.md).
The importer checks missing formula caches before OpenSpout can interpret them
as numeric zero.

## Update an existing table

Expand **Import history**, choose **Update this table**, then select the new file
and worksheet. The table name stays fixed to the selected history entry. The
replacement review shows previous and new row counts, existing column names and
types, and the proposed types. Review column changes carefully because existing
analyses depend on those names. The complete data file replaces the table; this
is not an append or a merge by key.

The file, worksheet, target, mode, column types, current table schema/count and
latest import revision are bound into a signed review token. Changing them
requires a new preview. Imports for an organization share a filesystem lock;
even the older one-step CSV API advances the revision and invalidates older
replacement reviews. Table replacement and all inserted rows use one SQLite
transaction. A failed data load rolls back that table, leaving other tables
untouched. The source's query cache is invalidated and its schema refreshed after
a successful load. Independently materialized models retain their own refresh
schedule and freshness indicators.

History records successful imports: filename, worksheet, table, mode, row count,
columns and time. Original files are not retained, so history is not a file
backup or an undo mechanism. New imports continue using the same managed SQLite
database and ordinary read-only data source, preserving existing analysis links.
Connections restricted by access grants also restrict import and history access.

Table names cannot start with `sqlite_`, `mat_` or `rollup_`; these names belong to
database metadata or the stored copies of models. Filename suggestions adjust
these prefixes automatically. The server enforces the same rule for reviewed
imports and the legacy CSV endpoint.

The internal [Studio row-security work](studio-row-security.md) also supports
restricted reads of importer-recorded CSV/XLSX tables. When that unfinished mode
is internally enabled, complete-table imports and global import history require
an administrator. Import records bind to their canonical storage file; an old
record without that binding does not authorize restricted reads until reimport.
There is still no supported row-security activation UI or endpoint.

## API and deployment

- `POST /api/v1/uploads/preview`: multipart `file`, `table`, `mode` (`create` or
  `replace`), optional `sheet` and `types` (JSON array of logical types).
- `POST /api/v1/uploads/spreadsheet`: the same inputs plus the returned
  `reviewToken`. The server revalidates the file and the reviewed destination.
- `GET /api/v1/uploads/history?page=1`: paginated successful imports, optionally
  filtered by `table`.
- `POST /api/v1/uploads/csv`: the previous one-step CSV endpoint remains available
  for existing integrations. It now shares write locking, history and explicit
  cache invalidation. Use the reviewed endpoint for whole-file type validation.

All endpoints require editor or administrator access in the current organization.
Default limits remain 10 MB uploaded, 200,000 rows and 200 columns, configurable
through `MD_UPLOAD_MAX_KB`, `MD_UPLOAD_MAX_ROWS` and `MD_UPLOAD_MAX_COLUMNS`.
XLSX archives additionally have a 100 MB expanded-size cap, 3,000 ZIP-entry cap
and 100-worksheet cap. PHP needs `zip`, `xmlreader` and `dom`, in addition to the
existing application requirements. Run Composer install and migrations during
upgrade; the new `upload_imports` table stores history metadata. Existing imports
predating the migration have no retrospective history.

## Google Sheets decision still awaiting pilot evidence

This release covers recurring file replacement. It does not automatically sync
Google Sheets. Small businesses using an ERP database plus occasional files can
use the existing connections and this workflow. A pilot that keeps its source of
truth in Google Sheets needs a different contract: authorized sheet selection,
refresh cadence, owner changes, revoked access, failed refresh recovery and a
clearly visible last successful synchronization time.

Validate which workflow the first customers actually use before selecting that
integration's priority. Record update frequency, acceptable delay, sheet size,
who owns the account and whether unattended synchronization is required. Export
to CSV/XLSX is an interim manual workflow and should not be presented as automatic
Google Sheets integration. The delivery tracker retains that validation item.
