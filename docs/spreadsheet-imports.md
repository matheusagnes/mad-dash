# Spreadsheet imports and recurring updates

Open **Connections → Upload spreadsheet**, or use the first-run spreadsheet
action. The same dialog accepts UTF-8 CSV, XLSX, ODS and the XLS of Excel 97 to 2003. For a workbook, select
the worksheet containing your table; its first non-empty row supplies headers.

A file that stays at an address (a site, FTP, FTPS or SFTP) can be read by itself from time to time: see
[connected accounts](connected-accounts.md#a-spreadsheet-at-an-address).

## Review before importing

The server reads the entire selected sheet before enabling import. The review
shows ten sample rows, total row count and editable column types: text, integer,
decimal and ISO date/time. Types are inferred across all rows, never from a sample.
Mixed numeric/text columns become text, and text identifiers such as `00123` retain
their leading zeros. A CSV can have any line ending, and its columns can be divided
by commas, semicolons or tabs. One with a quotation mark that is never closed is
refused, because the rows after it would disappear inside of one cell.
Choosing an incompatible type reports the column and row; **Use detected types**
recovers the original inference. CSV decimal values use a period. Locale-specific
decimal strings remain text until corrected in the source file.

XLSX date cells become ISO strings, a time or a duration without a date becomes
`HH:MM:SS`, and boolean cells become `true`/`false` text. Numbers keep the 15 digits
that a spreadsheet shows. Blank columns after the last name are ignored.
Formatting, images and macros are not imported. Formula cells use their saved
results, with a visible count in the preview; nothing executes or recalculates
formulas. A formula that was never calculated and spreadsheet error cells are
refused; one that gives an empty text, such as `=IF(A2="","",A2)`, is a blank cell.
Recalculate and save in Excel, or export a sheet containing values.
The reader is `engine/intake`, with no library outside of Go.

## Update an existing table

Expand **Import history**, choose **Update this table**, then select the new file
and worksheet. The table name stays fixed to the selected history entry. The
replacement review shows previous and new row counts, existing column names and
types, and the proposed types. Review column changes carefully because existing
analyses depend on those names. The complete data file replaces the table.

## Add rows to a table

Choose **Add rows** instead, for a file that only has what is new. Its columns have to be the
ones of the table, by name, in any order. The review says which are missing and which the table
does not have, and nothing can be sent then. The types are the ones of the table: a value that
does not fit is refused with its line, and a file with one wrong value adds none of its rows.

The review also says when the same file went to the table before, because its rows would be
there twice. It is a warning: rows are never compared with the ones that are there, and this is
not a merge by key.

## See and delete the tables

**Connections → Uploaded spreadsheets** lists the tables that came from files: how many rows each one
has now, the last file that went to it, and the models, widgets and copies in the [lake](lake.md) that
read it. What you may not see is only counted. For SQL, the tables are found in its text.

Deleting a table says first what would stop working. It erases the rows, over the disk as well, and
the history of its imports, and it cannot be undone. A copy that is already in the lake stays, with its
schedule, and its next run fails: delete it there too. The name is free after that, and the table that
somebody sends with it later is another one.

Who may import may delete. The [audit trail](audit.md) keeps who deleted a table, its name and
its number of rows.

## What keeps a table whole

The file, worksheet, target, mode, column types, current table schema/count and
latest import revision are bound into a signed review token. Changing them
requires a new preview. Imports for an organization wait for each other;
even the one-step CSV API advances the revision and invalidates older replacement
reviews. The rows are first written apart, and then take the place of the table in one
SQLite transaction. A failed load leaves the table as it was, and so does an import that
cannot be recorded. Other tables are never touched. The record of an import is seen
only after the table changed: the revision is part of the name of every answer that is kept, so no answer of the old table is given
for the new one. The schema is read again after a successful load. Independently
materialized models retain their own refresh schedule and freshness indicators.

History records successful imports: filename, worksheet, table, mode, row count,
columns and time. Original files are not retained, so history is not a file
backup or an undo mechanism. New imports continue using the same managed SQLite
database and ordinary read-only data source, preserving existing analysis links.
Connections restricted by access grants also restrict import and history access.
A deleted connection leaves the tables in the file. When it was restricted, only an
administrator can import again, and the connection that this makes is restricted too.
Nobody can connect to the file of another organization.

Table names cannot start with `sqlite_`, `mat_` or `rollup_`; these names belong to
database metadata or the stored copies of models. Filename suggestions adjust
these prefixes automatically. The server enforces the same rule for reviewed
imports and the legacy CSV endpoint.

While the [data access rules](studio-row-security.md) are on, only administrators import
and see the history of imports, and people read an imported table by its rule. The
connection with the spreadsheets cannot be opened whole.

## API and deployment

- `POST /api/v1/uploads/preview`: multipart `file`, `table`, `mode` (`create`,
  `replace` or `append`), optional `sheet` and `types` (JSON array of logical types).
- `POST /api/v1/uploads/spreadsheet`: the same inputs plus the returned
  `reviewToken`. The server revalidates the file and the reviewed destination.
- For `append`, the preview has `missingColumns`, `extraColumns` and `repeated`, and an import
  with other columns is refused with `details.reason` `columns_differ`.
- `GET /api/v1/uploads/history?page=1`: paginated successful imports, optionally
  filtered by `table`.
- `GET /api/v1/uploads/tables`: the tables, with `rowCount`, `lastImport` and `usedBy`.
- `DELETE /api/v1/uploads/tables/{table}`: deletes one. With something that reads it the answer is
  `uploads.table_in_use`, unless the request has `anyway=1`.
- `POST /api/v1/uploads/csv`: one step, without a review, for programs. It reads the
  file by the same rules and refuses it with the same reasons.

All endpoints require editor or administrator access in the current organization.
Default limits remain 10 MB uploaded, 200,000 rows and 200 columns, configurable
through `MD_UPLOAD_MAX_KB`, `MD_UPLOAD_MAX_ROWS` and `MD_UPLOAD_MAX_COLUMNS`.
XLSX archives additionally have a 100 MB expanded-size cap, 3,000 ZIP-entry cap
and 100-worksheet cap. The expanded size is measured while reading, not taken from
what the archive says, and it also limits the table: many cells can share one long
text. The `upload_imports` table stores history metadata, and the history shown is the
one of the current connection to the uploads.

## Google Sheets decision still awaiting pilot evidence

This release covers files that replace a table or add rows to it. It does not automatically sync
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
