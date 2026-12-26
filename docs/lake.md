# The lake

A lake keeps copies of tables of your databases, for dashboards that would be slow or heavy in the
database itself. The copies are files in your own server. **Nothing is ever written to your
database**, and an installation without a lake has everything else.

## From a database to a dashboard

**Data › Lake** in the studio, for editors and administrators. It asks five short questions, each one
with an answer already chosen:

1. **Where the data comes from.** The connection is tried before going on.
2. **Which tables.** The ones that look like the business come first. When you select one, a few of
   its rows are read to find [personal data](#personal-data), which stays out until you decide.
3. **How often**, whether to copy only what changed, and how much to ask of your database.
4. **What to check** before anybody sees the data.
5. A summary: how many tables, about how much space, and what happens to personal data.

Nothing is copied before the last button. Then the tables are one more data source, called **Lake**,
and everything that works with a database works with it: exploring, models, dashboards, embeds,
public links, subscriptions, the assistant and agents through MCP. It appears with the first
table, and has no address or password. A card made from it leads to the table that the copy came
from, in [Lineage](lineage.md).

A model of the lake is already fast, so it has no copies or rollups of its own.

The page of each table has every copy that was made, what happened to the ones that failed, and what
to do. Dashboards always have the last one that was published.

## Turning it on

The lake is a second program in the same server, [`mad-lake`](../lake/README.md), that shares a folder with
mad-dash. Start both as the same user (`10001` in the images), and fill in `MD_LAKE_SOCKET`. Until it works,
**Data › Lake** says to an administrator which of these is missing:

1. mad-dash knows where the lake is (`MD_LAKE_SOCKET`).
2. The program answers.
3. Both can write in the same folder (`MD_LAKE_ROOT`).
4. There is room for the questions that do not fit in memory. Without it the lake works, and a large
   question may fail: give the program a temporary folder on a disk.

## What is copied, and how

| Database | Copied | Key |
|---|---|---|
| MySQL, MariaDB, PostgreSQL | tables and views | the primary key, or a unique index without empty values |
| spreadsheets and SQLite | tables | the same, or none |

- **All of it** each time, or **only what changed**: the rows whose date of change is newer than the
  last one copied. That needs a key, and a column that says when a row changed. A little of what
  came before is read again, for whoever was still writing then. Once a week all the keys are read:
  the rows that were deleted go away, and the ones that are in your database and not in the lake
  are brought by their keys. So a row without a date of change arrives within a week, and the run
  says how many there were.
- A table without a key is copied whole, up to a million rows. A key with an `ENUM`, `SET`, `BIT`
  or `TIME` of MySQL is as none, because MySQL orders those in another way than it compares them.
- Files, images and shapes are not copied. Times of the day, lists and documents are texts. A date
  that does not exist, as `0000-00-00`, is empty. A `numeric` of PostgreSQL that says no size keeps 28
  digits before the point and 10 after it, and a `decimal` with more than 38 digits keeps about 15
  of them. What is said of a table before copying it marks these columns.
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
| Hidden | `j***@example.com`, `***5678`, and only the year of a birth. Not for health and passwords, where a part already tells too much |
| Code | a text that is always the same for the same value, to join tables by it. It is still personal data: who has the key of the server can find out whose it is. For a password only an administrator can choose it |
| As it is | only an administrator can choose it |

It is done while reading, before anything is written to a file. When a column stops being copied, the
table is copied again and the files of its old versions are deleted.

Finding them is a help, and not a promise. Look at the list before you copy. **What people write by
hand**, as notes and descriptions, can have anything about anybody, and nothing finds it there.
Those columns are marked before you choose.

## Who may do what

Editors copy the tables of the data sources that they may edit, and only administrators take a copy
away. Whoever does not see a data source does not see its copies, neither in **Data › Lake** nor when
they ask the data source of the lake: for them the table does not exist. A data source with
[rules for its rows](studio-row-security.md) cannot be copied, because a copy has every row, and the
copies from before it had them are only for administrators.

Nothing else closes for them. The models as files, a solution package, the versions of a dashboard and how
a delivery went leave out, or refuse, only what reads the tables of others.

### Customers

What was copied from a connection of a [customer](customers.md) stays with that customer, although the lake is one
data source for the whole organization:

- whoever does not see the connection does not see the table, as always: that is the team of another
  customer, and its people;
- in a public link, an embed, a subscription or an alert, it only goes out in a dashboard of that
  customer. Anywhere else the link or the delivery is refused with `lake.other_customer`, even when an
  administrator asks, and a link that was there before shows the card as refused.

The people of a customer do not see the lake. To show them a card made from it, give their
group the data source of the lake and the connection that the table came from.

Who chose a table, how many of its columns are personal and go as they are, and who published a copy that
did not pass its checks is in the [audit trail](audit.md).

The limits are in [Configuration](configuration.md#copies-of-whole-tables).
