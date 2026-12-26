# The lake

A lake keeps copies of tables of your databases, for dashboards that would be slow or heavy in the
database itself. The copies are files in your own server. **Nothing is ever written to your
database**, and an installation without a lake has everything else.

It is being built. For now the tables are copied and kept, through the API under
`/api/v1/lake`. The studio does not show them yet.

## What is copied, and how

| Database | Copied | Key |
|---|---|---|
| MySQL, MariaDB, PostgreSQL | tables and views | the primary key, or a unique index without empty values |
| spreadsheets and SQLite | tables | the same, or none |

- **All of it** each time, or **only what changed**: the rows whose date of change is newer than the
  last one copied. That needs a key, and a column that says when a row changed. A little of what
  came before is read again, for whoever was still writing then. Once a week the keys are read, to
  take away the rows that were deleted.
- A table without a key is copied whole, up to a million rows.
- Files, images and shapes are not copied. Times of the day, lists and documents are texts. A date
  that does not exist, as `0000-00-00`, is empty. A `numeric` of PostgreSQL that says no size keeps 28
  digits before the point and 10 after it.
- A new column in your table is not copied until somebody chooses it. One that goes away stays in
  the lake, empty in the rows that come from then on. When the table, its key or its date of change
  goes away, the copy stops with `lake.source_changed`, and what was there stays.

## Your database comes first

A table is read in short queries of ten thousand rows by its key, never by counting rows to skip,
one table at a time for each database. For each database you can choose how many rows a second, and
the hours when it may be read: a copy that is in the middle when they end goes on from there when
they come again.

## Nothing is half done

What was read is written down after each part, so a server that stops goes on from there. A copy
is published all at once or not at all, and only once, whatever was killed in the middle. Until
then everybody reads the one from before.

Before it is published, the copy is checked: no two rows with the same key, and not half of the rows
gone. You can also ask for columns without empty values and for a number of rows. When a check
fails the version from before stays, and a person decides: publish it anyway, or forget it.
After a week without an answer it is forgotten.

## Personal data

Columns with documents, cards, emails, phones, addresses, dates of birth, health and passwords are
looked for by their names and by some of their values, which are not kept or sent anywhere.

| | What the lake has |
|---|---|
| Not copied | nothing. It is what is suggested for all of them |
| Hidden | `j***@example.com`, `***5678` |
| Code | a text that is always the same for the same value, to join tables by it. It is still personal data: who has the key of the server can find out whose it is |
| As it is | only an administrator can choose it |

It is done while reading, before anything is written to a file. When a column stops being copied, the
table is copied again and the files of its old versions are deleted.

Finding them is a help, and not a promise. Look at the list before you copy.

## Who may do what

Editors copy the tables of the data sources that they may edit, and only administrators take a copy
away. Whoever does not see a data source does not see its copies. A data source with
[rules for its rows](studio-row-security.md) cannot be copied, and people whose rows are restricted do not
know of any copy: a copy has every row.

The limits are in [Configuration](configuration.md#copies-of-whole-tables).
