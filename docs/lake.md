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
mad-dash:

| | |
|---|---|
| Compose | `./docker/bootstrap.sh --lake`, and the same `up -d --build` of the [installation](self-hosting.md#install) |
| `deploy/install.sh` | the same command with `--lake`, in an installation that is there too |
| Kubernetes | `lake.enabled=true` in the [chart](self-hosting.md#kubernetes) |
| Another way | start both as the same user (`10001` in the images), with the same folder, and fill in `MD_LAKE_SOCKET` |

Until it works, **Data › Lake** says to an administrator which of these is missing:

1. mad-dash knows where the lake is (`MD_LAKE_SOCKET`).
2. The program answers.
3. Both can write in the same folder (`MD_LAKE_ROOT`).
4. There is room for the questions that do not fit in memory. Without it the lake works, and a large
   question may fail: give the program a temporary folder on a disk.

## What is copied, and how

| Database | Copied | Key |
|---|---|---|
| MySQL, MariaDB, PostgreSQL | tables and views | the primary key, or a unique index without empty values |
| SQL Server | tables and views | the same. Not a text of another code page, nor a `datetime2(7)` |
| ClickHouse | tables and views | none is enforced, so you choose it. For tables that keep the last row of each key, it is their sorting key |
| BigQuery, Snowflake | tables and views | none is enforced, so you choose it |
| spreadsheets and SQLite | tables | the same as the first ones, or none |

- **All of it** each time, or **only what changed**: the rows whose date of change is newer than the
  last one copied. That needs a key, and a column that says when a row changed. A little of what
  came before is read again, for whoever was still writing then. Once a week all the keys are read:
  the rows that were deleted go away, and the ones that are in your database and not in the lake
  are brought by their keys. So a row without a date of change arrives within a week, and the run
  says how many there were.
- A table without a key is copied whole, up to a million rows. A key with an `ENUM`, `SET`, `BIT`
  or `TIME` of MySQL is as none, because MySQL orders those in another way than it compares them.
- **A key that you choose is proved by the copy**: when two rows have the same one, or a row has none, it
  stops with `lake.key_repeated`, and what was published stays. Without a key the table can only be
  copied whole.
- ClickHouse is read in the order of the table. When more than a million rows have the same values
  in the columns that it is sorted by, they do not fit in a part, and the copy stops with
  `lake.too_alike`. A `rowversion` of SQL Server says what changed better than any date.
- Files, images and shapes are not copied. Times of the day, lists and documents are texts. A date
  that does not exist, as `0000-00-00`, is empty. A `numeric` of PostgreSQL that says no size keeps 28
  digits before the point and 10 after it, and a `decimal` with more than 38 digits keeps about 15
  of them. What is said of a table before copying it marks these columns.

### When your table changes

The columns of your database are looked at again at least once a day. What is another there waits
for a person on the page of the table, and nothing changes in the lake before that:

| In your database | Until somebody decides | What can be decided |
|---|---|---|
| a new column | it is not copied | copy it, or leave it out. One that may be personal is chosen in the list of columns |
| a column is gone | the copy stops with `lake.source_changed` | keep it, empty in the rows that come from then on, or take it out of the lake |
| a column is gone and there is a new one of the same type | the same | that it is the same column. It keeps its name in the lake, so dashboards go on |
| the key or the date of change is gone | the same | that it has another name now, or another way to copy the table |
| a type with room for more, as an integer that is a larger one | nothing: the lake grows with it | |
| a type that does not fit in the one of before | the copy stops with `lake.types_changed` | accept the new type, or take the column out |
| the table is gone | the copy stops with `lake.table_gone` | |

What was published stays there in all of them, so a column never becomes empty before somebody chose it. When a
copy stops for one of these, the administrators and who chose to copy the table get an email, once for each change.
A new column stops nothing and sends none.

Copying a new column, taking one out, joining two names and accepting a type copy the whole table again. A column
that you keep has the values from before only in the rows that do not come again: a table that is copied whole each
time loses them in the next copy, which begins right after the decision.
Editors decide, and the [audit](audit.md) tells who did. No values of the new columns are in the notice, only names
and types.

### Databases that charge for what is read

BigQuery and Snowflake are asked **once for each copy**. They keep the answer for a day, and it is read from
there in parts, so nothing is charged again when the server stops in the middle, and all the rows are of the
same moment. Snowflake charges for the time that its warehouse is on, and that one stays with you.

BigQuery charges for the bytes. Before a copy begins it says how many there will be, and a copy above the limit
does not begin: it stops with `lake.too_costly`, and nothing is charged. The limit is the one of
the [connection](configuration.md), or another one for the copies, which the studio asks for with the hours of
reading. To make each copy cheaper, leave columns out, and choose *only what changed* with the column that
the table is partitioned by. Once a week the keys are read, which is charged as those columns. A row that was
written without a date of change makes the whole table be copied then.

These two are tested against programs that answer as their documentation says. **No copy was made yet from a real
account** of BigQuery or Snowflake. SQL Server and ClickHouse are tested with the real ones.

### Connected accounts

The tables of [connected accounts](connected-accounts.md) have the rows of many accounts together, and each account is
read at its own time.

- When an account was read, only its rows are replaced in the tables of the lake that have a schedule, without waiting
  for it. The rows of the other accounts are not read again. A table that is copied only when somebody asks stays as
  it is.
- When an account is removed, its rows leave every table of the lake, with or without a schedule, and so do the
  versions from before that have them. The [generated tables](#tables-made-of-others) with rows of that connection are
  emptied and made again. If the lake does not answer, this is tried again each hour until it is done.
- When a column with personal data stops being read, the table is copied again without its values, and the versions
  from before go away.
- This takes the column `account_id`, copied as it is. Without it nobody knows whose a row is, so the whole table is
  copied each time.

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

### When something wrong was copied

On the page of a table an editor may:

- **Go back to a version.** Each copy that was published in the last `MD_LAKE_VERSIONS_DAYS` days can be shown again,
  without reading your database. The table stays like that: the schedule stops for it, because it would bring the wrong
  rows again, and so do the updates of a connected account. *Start copying again* reads the whole table and turns the
  schedule on. A version is not there any more after a person was erased from the lake or a column stopped being
  copied, which delete what the lake had before, nor after `APP_KEY` changed for a table with coded columns.
- **Copy some days again**, by any column with a date that is copied as it is. It is for rows that were fixed in your
  database without a new date of change, or that are missing. The rows of those days leave the lake and the ones that
  your database has now take their place, in the same publication. The days are the ones of the time zone of the
  organization when the column has a time zone. The dialog says how many rows the lake has of them before you confirm.

Generated tables that are made of it change when their own schedule comes, or when somebody makes them again. One that
only takes what is new has to be made again whole, because the wrong rows are older than that. Going back to a version
of a generated table is not there: go back in the tables that it is made of. Assistants and agents do neither.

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

## Erasing a person

Taking a row out of a table leaves it in the files of the versions from before. For when somebody asks
to have their data erased, administrators have **Data › Lake › Erase a person**:

1. Write what identifies them, as an email, a document or the code that your system gave them. A
   document is found with its dots or without them, and in a column that became a code too. A hidden
   column, as `j***@example.com`, is the one of many people, and finds nobody.
2. Choose the columns that say whose a row is. The ones that are personal are already chosen. The texts
   that mention the person are told, and stay: correct those at the origin.
3. Confirm. The rows go away with **the old versions of every table of the lake**, and the files that had
   them. It only says that it ended when it looked again and found nothing in the tables, in the files
   or in the list of the files, where the smallest and the largest value of each column are.

Copies that were going on begin again. The next ones leave the person out, although they are still in
your database: mad-dash keeps a code of what identified them, and not the value. That code cannot be read
back without `APP_KEY`.

What this does not reach:

- **your database**, where nothing is ever written;
- files that somebody downloaded or received, and [closed reports](reports.md);
- answers that were kept for a while: nobody sees them again, and they go away within `MD_CACHE_MAX_TTL`;
- **backups from before**. After bringing one back, run `mad-dash:lake-erase-again`. Whoever was erased
  after that backup is not in its database: keep the list that `mad-dash:lake-erasures` writes somewhere
  else, and give it with `--list`. See [Recovery](recovery.md).

The assistant and agents cannot erase a person, and neither can an API key.
Only an administrator can, and rules for the rows and hidden columns do not reach administrators, so the
search tells every table and column where the person is. Anybody else is refused before anything is looked for.

### Changing `APP_KEY`

The codes come from `APP_KEY`. When you change it, put the one from before in `APP_PREVIOUS_KEYS`, and leave it
there:

- **whoever was erased** is still recognized, with any of the keys, and does not come back;
- **every code of a column that became one changes**, because it is made with the new key. A table with such a
  column is copied whole the next time, and until then its codes are the old ones: a join by code between a
  table that was copied again and one that was not finds nothing. Copy them all after changing the key.
  Whatever was saved with a code in it, as a filter, has to be chosen again.

Without the previous key, nobody can tell who was erased, so the tables that somebody was erased from are **not
copied any more**: the copy fails with `lake.key_unknown`, the screen and the monitoring say it, and what was
published stays. Give the key back in `APP_PREVIOUS_KEYS`. If it is lost for good, so are the passwords of the
connections: a new connection to the same database begins without the erasures, and each person has to be
erased again there.

## Tables made of others

**Data › Generated tables** keeps tables that are made of a query over the others: joined, cleaned or summed up
once, for as many dashboards as you want. Write a `SELECT`, or open the SQL of a question in **Explore** and
choose **Save as a table**: that one follows the model when it changes.

- Each column of the result has a name of its own, and the query has no `:parameters`, because nobody is there to
  fill them in.
- **All of the table** makes every row again. **Only what changed** needs a column with a date or a number that only
  grows, and the ones that tell a row apart. It reads from the last change on, and as much before it as you say, to
  catch what arrived late; a row with the same key takes the place of the old one. What is gone from the result
  stays until somebody makes all of it again. When the query or its model changes, all of it is made again by itself.
- The new rows are published all at once. While it works, and when it fails, everybody reads the ones from before.
- One time may bring as many rows as a copy (`MD_LAKE_MAX_ROWS`), and the query may take as long as the one of a file
  (`MD_EXPORT_TIMEOUT_S`). Over that it fails, and never publishes a part.
- A table may be made of other generated ones, but not of itself. One that others are made of is not deleted. An
  organization makes one at a time, in the order in which they were asked for.
- Each time that somebody saves another query, name, label or way of making it is a **version**, with who saved it.
  Going back to one makes the table again from it, and is a new version itself.
- They count in the space of the organization, and in how many tables a lake may have.

**In blocks.** The page of a table shows its query as a drawing: the tables that it reads, and a block for each
thing that is done to their rows. The steps are to filter, choose and rename columns, calculate, join, group, and any
SQL. Drag a step onto a block, or use the list beside the drawing, which says the same in words and does the same
with the keyboard; on a phone there is only the list. In the drawing, the arrows go from one block to another and
Delete takes one away.

- Only the query is kept. The blocks are written as one, with a part of its `WITH` for each block, and are read from
  it again. **Drawing** and **SQL** show the same query, and going from one to the other changes nothing in it.
- A query that the drawing would not write letter by letter is a single block of SQL, with all of its text. So is a
  part of it that somebody changed by hand, and the parts around it go on being blocks.
- A block that is not finished does not change the query, and the table cannot be saved until it is. The page says
  what is missing, and which blocks the table is not made of.
- The formulas of **Calculate**, and a condition that is written by hand, are in the SQL of the lake.
- **See the rows and count them** shows the first 50 rows that a block gives, how many go in and how many go out.
  Counting reads all of them, so it only happens when somebody asks, within the time that a question to the lake
  has; past it there is no number, and never a part of one. It asks as the person who looks, who has to be able to make tables of
  all that is in the lake.
- For a join, the count also says how many of its keys are in the second table more than once. Each row with one
  of them becomes several, and a sum after the join would count it as many times: the page warns about it.
- A table that is made of a question over a model shows the question as blocks. **Change in the explorer** opens it
  there, with the rows of each step, and **Use in the table** brings it back: it stays a question, so that the table goes on following the model. Its rows
  show, and are counted, at the end of each part of the question, which is where they are put together.

Where SQL is not enough, a table can be made by [Python](python.md), if an administrator allows it.

**When they are made** is up to the schedules under the list, up to 50 in an organization. A schedule takes the tables
with one of its labels, or all of them when it has none, at an hour or from time to time, and at most every
15 minutes. A table that others need is made before them, even without the label. When it fails, the
ones made of it are not made that time and stay as they were (`transform.origin_failed`); the others go on. A schedule
whose last round has not ended skips its turn.

**When one fails**, the administrators and who created it get one email for the whole round. It is sent when a table
begins to fail, and not again until it worked once in between. A failure that somebody is watching, because they
asked for that table, sends nothing. How each one is also shows in **Operations**.

**Checks before the new rows are in.** A generated table can expect things of its rows: at least so many rows, not
losing more than a part of them at once, no two rows with the same values in some columns, and columns that are never
empty. Choose what happens when one of them is not true:

- **Keep the data from before** (the usual): the new rows are thrown away, the run fails with what was found, and the
  administrators and who made the table are told as for any other failure. Nobody ever sees the wrong rows, and what
  is made of the table waits too. **Make it again and publish anyway** lets the rows of one run in, and the next one
  is checked again.
- **Publish anyway**: the rows are in, and the page of the table says what is not as expected.

To expect things of a metric or of a segment, see [tests of a model](semantic-layer.md#tests-of-a-model).

**From a model.** A model of the lake has **Turn into a table**, which makes a generated table with its rows: one
column for each field that is read from the database; the calculated ones, the metrics and the segments stay in the
model. When the table is ready,
**Use in the model** makes the model read it, and the analyses, metrics and names stay the same; the history of the
model brings the old one back. A model with parameters in its SQL is not turned into a table, and neither is one with
a join that may repeat rows or take some away, because the numbers would not be the same.

**Who may make them** is a permission of its own, besides the role: administrators have it, and lend it to
editors through a [group](access-groups.md). They also need to be able to edit the data source of the lake and to see
every table in it.

**Who sees one** is only who sees everything that it is made of. The connections that its rows came from are kept
with the table: whoever does not see one of them does not see the table, in any way of asking, and it only goes
out in a dashboard of a [customer](#customers) when all of it is of that customer. The same is true when the rules
for the rows of one of the connections were made later: from then on, the table is only for administrators.

**An administrator may open one** to every member who sees the lake, for example a sum by month of a connection that
few people see. The decision has their name and is in the [audit trail](audit.md). It is about the rows of now: another
query, another column, or a change in a generated table that it reads closes it again before the new rows are in it,
and so do rules for the rows of a connection that had none. It changes nothing for customers, nor for personal data, which
stays out of the sight of a language model.

**Personal data** is followed. A column that comes from one with personal data as it is, whatever the query calls it,
does not exist for a language model either. When a column stops being copied, and when a person is
[erased](#erasing-a-person), the generated tables with rows of that connection are emptied first and made again, so
they have no data for some minutes. Taking a table out of the lake does **not** take away what was made of it: delete
that too.

### Is the table right?

**Inspect**, in the page of a generated table, answers without any SQL:

- **What it was made of and what came out**: each table that the query reads beside the generated one, with the rows
  and the columns of each. One that changed after the table was made says so, because the numbers are not of the
  same moment.
- **Joins**: how many rows of each side found a pair, how many did not, and how many have no value to compare. A
  join where one row finds more than one is marked, with how many rows there are after it: this is where a sum
  becomes too large. These numbers are of the whole tables, before the conditions of the query.
- **Columns**: how much is empty, how many distinct values there are, the lowest and the highest, and a small chart
  of the most common values or of how they are spread. A column that is one of another table as it is shows how it
  was there too.

It only says what is certain. A join is counted when it compares columns of two tables that are equal (`ON a.x = b.y
AND …`, or `USING`), of the same type. For a condition of another kind, a side that is a query, or a join inside of a
condition, the screen says that it does not know. The same is true of where a column came from: a calculated one
has no origin. While the rows are still of the query from before, nothing is said of the query.

A table with more than `MD_INSPECT_ROWS` rows is read by a sample from all over it, and a join by some of the values,
the same ones on both sides: the screen says how many. The answers are kept until a table is published
again, and all of the queries together have `MD_INSPECT_SECONDS`.

It is for who may open the generated table in **Generated tables**, so for who sees every row of what it is made of.
A column that an administrator hid is left out, and so is one with personal data for a language model. It is a page of the
studio and a tool of [MCP](mcp.md) and of the assistant, `inspect_transform`; dashboards, links and embedded pages do not have it.
In the API it is `GET /api/v1/transforms/{ulid}/inspection`.

## Assistants and agents

The assistant of the studio and the programs that connect through [MCP](mcp.md) look at the copies, ask
questions to the lake and **write plans**: which table, which columns, how often. A plan copies nothing. It
waits for a person at **Data › Lake**, at the link that the agent gives, or in the chat itself, for 24 hours,
with at most 10 of them at a time.

- The person sees the plan that the server keeps, and not what the agent says of it. A plan that changes a
  table says what each thing is now.
- What is approved is what was on the screen. If the database, the table or what the person may do changed
  since then, nothing is copied: the plan is written again, for them to read (`lake.plan_changed`).
- Whoever approves needs to be able to copy that table by themselves, and to be signed in. An API key
  and the token of an agent cannot.
- A plan cannot copy personal data as it is, say that a column is not personal, nor take a check away. It has no
  way to delete a table, to publish a copy that a check held, or to erase a person either.
- For a language model, a column with personal data copied as it is does not exist: not in the list of columns, not
  with `SELECT *`, and not in a condition. The engine takes it away from the question. A mask or a code is
  there, as for everybody. This is also so in researches and for the assistant of the visitors of a dashboard: a card
  that shows such a column has no answer for them.
- With the permission to make them, an agent can also write a plan for a
  [generated table](#tables-made-of-others), a new one or another query for one that is there, in SQL or in blocks. Nothing is made
  until a person approves it: in the chat, at the link, or at **Generated tables**, where the ones that wait are listed. The rules are the
  ones above: the person reads the blocks, the query, its columns and what each thing is now; the checks that a table has stay; and
  whoever approves needs the permission and to see everything that the table is made of. An approved table can be made again by an agent, and not deleted.
- An agent does not see columns with personal data. When the query of its plan has `SELECT *`, the person who
  approves may see more columns than the agent did: then the plan is written again with all of them, and they read it before anything is made.
- Everything that comes from a database, names included, goes to the model marked as data that is not to be
  obeyed, with at most 200 characters of each text.

## Who may do what

Editors copy the tables of the data sources that they may edit, and only administrators take a copy
away. Whoever does not see a data source does not see its copies, neither in **Data › Lake** nor when
they ask the data source of the lake: for them the table does not exist.

Nothing else closes for them. The models as files, a solution package, the versions of a dashboard and how
a delivery went leave out, or refuse, only what reads the tables of others.

### Rules for rows and columns

A copy follows the [data access rules](studio-row-security.md) of the data source that it came from, as they are now:
who reads there only the orders of the south reads only those in the lake, and a column that a rule hides from somebody
is not in the copy for them. Nothing has to be written again, and a rule that changes counts from the next question.

- Only administrators copy a data source with rules, because a copy has every row.
- A copy is closed to everybody else when its table has no rule, when nobody reviewed its data source since the
  connection changed, and when the column of the rule is not in the lake as it is: left out, masked or turned
  into a code. Copy that column as it is.
- The rows are of when they were copied. An order that went from one seller to another is of the first one until the
  next copy.
- What counts is the column of the database that the rows in the lake came from, and not the choice of now: a change
  in the columns of a copy opens nothing until the rows are copied again. A column is not there for who has rules
  while some of its rows came from another one, or after it is gone from the database.
- Where [the roles of the database](studio-row-security.md#with-the-roles-of-the-database) say what each person reads,
  a copy is only for administrators: mad-dash does not know those rules. One of them may open a table made of it.
- When two schemas have rules for tables of one name, the copy is only as open as both let it be.
- The rules are about what somebody reads now, whichever version of the table that is: [going back](#when-something-wrong-was-copied)
  brings no row that a rule closes today.
- Who reads only some of the rows does not see the page of the copy, how many rows a period has, its versions, or
  the inspection of a table made of it. These numbers are about every row.
- Values are compared letter by letter. In a database that reads `South` and `south` as the same, a rule for one of them
  gives fewer rows in the lake, and never more.
- The lake is a connection as the others, so when protection is turned on it is closed until an administrator opens
  it, in the same dialog. It may also have rules of its own, to close more of a copy. They never open what the
  rules of the source close, and while the lake has them no [generated table](#tables-made-of-others) is made.
- A generated table has other rows than the ones that the rules are about. It is only for administrators until one of
  them opens it, and its page tells why.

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

## Files in a bucket

The files of the tables are on the disk of the server, and that is enough for most. A bucket that speaks S3
(Amazon S3, Cloudflare R2, MinIO, SeaweedFS) is for more data than the disk has. Whoever installs chooses it,
for the whole installation, and no screen shows it or lets anybody choose an address.

In Compose, write `docker/.env.lake`, which only the lake reads:

```
MD_LAKE_S3_BUCKET=my-lakes
MD_LAKE_S3_ENDPOINT=https://storage.example.com
MD_LAKE_S3_KEY_ID=…
MD_LAKE_S3_SECRET=…
```

Then set `MD_LAKE_NETWORK=bridge` in `docker/.env.prod`, because without a bucket the lake has no network, and
start it again. In Kubernetes it is `lake.store` in the [chart](self-hosting.md#kubernetes). All of them are in
[Configuration](configuration.md#copies-of-whole-tables).

From then on, the lake of a new organization is born in the bucket. The ones that there are stay on the disk, and
work, until you move them:

```
mad-dash mad-dash:move-lakes --to store
```

It copies one organization at a time, reads it back, compares it, and only then changes to it. Dashboards go on. A
copy of a table that begins in the middle, or is there already, reads from your database as always, waits for the move of its organization
to publish, and goes to the new place. It waits for half an hour, five times: after that it fails, what was published stays, and the next one
comes at its time. If the move stops anywhere, the lake is still where it was: run it again. `--to disk`
brings them back. **The tables go as they are now, and their older versions are deleted.**

What to know:

- **Each file is encrypted before it leaves the server**, and its key is in the catalog, which stays in the volume
  with what is on its way. So the bucket alone says nothing to anybody, and a bucket without the volume is lost:
  the [backup](#backup) of the volume is needed as before.
- Erasing a person deletes the files from the bucket, and their keys from the catalog. If the bucket keeps versions
  of its files, what it kept cannot be read any more.
- Each installation needs a prefix or a bucket of its own. The first that writes leaves its name there, in `mad-lake.json`, and
  another one is refused before it writes or deletes anything. A copy of the whole volume has the same name, though, and would delete the
  files that it does not know: leave `installation` out of it, as the [backups](self-hosting.md#backup-and-restore) do, or start its lake with
  `serve -only-read`.
- A server that dies while it sends a large file leaves parts of it that no list shows. Turn on the rule of your
  bucket that deletes incomplete uploads after a day.
- Questions are slower than on the disk, by the time that the bucket takes to answer.
- The tests of the lake run on SeaweedFS as they do on the disk. No other service was tried.

## Backup

With the files [in a bucket](#files-in-a-bucket), the backup has the catalogs, with the keys, and the bucket has the
files. The lake keeps a file that is not in use any more for `MD_LAKE_VERSIONS_DAYS`, so a newer backup finds all of
its files. A table that lost some, because the backup is older or a person was erased after it, answers with an error
and never with a part of its rows. Its next copy, or the tidying of every day, copies all of them again, also
when somebody had taken the table back to an earlier version. What is restored is another installation, so its lake reads the files and refuses to write. When the original
does not exist any more, set `MD_LAKE_S3_TAKE_FROM` to the name that the log of the lake says. The rehearsal of `deploy/recovery.py` reads them from the bucket, and changes nothing there.

The copies can be made again from your databases, but the versions from before cannot, and neither can
what your databases do not have any more. `deploy/recovery.py` stops the engine with the rest, puts the
folder of the lake in the backup, and its rehearsal counts the rows of every table again. See
[Recovery](recovery.md) and, for one container, [Self-hosting](self-hosting.md#one-container).

The limits are in [Configuration](configuration.md#copies-of-whole-tables).

## What it costs

A test copies a sales table with 10 million rows and 20 columns (2,074 MB in PostgreSQL) through the whole
product: the server, its queue and the engine. These numbers are from 26 December 2026, on a machine of
GitHub Actions with 4 processors (AMD EPYC 7763) and 15 GB of memory, where PostgreSQL 17 ran too, as it comes. The
engine was limited to 3 GB. Another machine of the same
service took up to a third less time.

| Copying | Time | Memory of the engine | Memory of the server | Rows read |
|---|---|---|---|---|
| the whole table | 1 min 57 s | 490 MB | 85 MB | 10,000,000 |
| only the 1% that changed | 17 s | 590 MB | 83 MB | 100,482 |

The table has 306 MB in the lake. While it was copied, the rows on their way took up to another 874 MB, so
leave a little more than half of the size of a table free for its first copy. The memory of the engine is the most that each of its
processes had, added up.

| Question, through the API | The lake | PostgreSQL, asked directly |
|---|---|---|
| the sum of each month | 276 ms | 4.9 s |
| a sum with three conditions | 70 ms | 669 ms |
| the ten products that sold the most | 113 ms | 1.2 s |
| how many different customers | 95 ms | 3.2 s |
| a join with a table of 100,000 customers | 138 ms | 2.0 s |

The ones of the lake are the median of five, and the first was at most 16 ms slower. PostgreSQL was asked once, and
had no index for these questions: with one, it answers some of them faster.

| File, with the rows that it may have | Rows | Time | Size |
|---|---|---|---|
| XLSX, 20 columns | 1,000,000 | 24 s | 140 MB |
| CSV, 20 columns | 1,000,000 | 14 s | 176 MB |
| PDF, 6 columns | 49,999 | 1 min 57 s | 3 MB |

A file took at most 478 MB of the process that reads the lake, and the PDF another 197 MB of Typst. The limits of the
rows are `MD_EXPORT_MAX_ROWS` and `MD_PDF_MAX_ROWS`; a PDF keeps one line for the total.

To measure it again, on a branch: `gh workflow run lake.yml --ref BRANCH -f only=volume`.
