# Data access rules: which rows and columns each person reads

[Resource permissions](access-groups.md) say which connections, models and dashboards
somebody may open. These rules say how much of the data they read once inside: a seller
only the orders of their code, and nobody outside finance the cost of a product.

A filter that a reader can take away is not a rule. These ones are written into every
question that the server asks the database, before it adds anything up, whatever the
person asks and wherever they ask it.

Owners and administrators read everything. Everybody else is **limited** once the
organization turns protection on.

## Turning it on

Everything is in **Settings → Data access**, for administrators.

1. **Configure rules** on a connection: one rule for each table that people may read.
2. **Review**, and **See it as a person**: up to 20 rows of a table as somebody would read
   them, with their groups and attributes as they are now. Nothing is saved by looking.
3. **Save**. The rules are prepared, and not in use yet.
4. **Protection → Only what the rules allow**.

Turning on the first connection closes the others, because they may reach the same rows by
another way. The same dialog lists them, to open the ones that hold nothing to protect. One
that nobody decided about is closed to members, and the screen says so.

A decision is about the settings that the connection has at that moment. Changing its
address, account or password closes it until an administrator confirms it. Its name does
not matter.

To turn protection off, fully open every connection that has rules, also those in the
trash, and then choose **Turn protection off**.

## With the roles of the database

When a PostgreSQL already says what each person may read, with grants and row level security, there is no need to
write it again here. **Protection → What the database lets each one read** makes every question go with the role
of whoever asks:

1. Choose the attribute that has the role, such as `db_role`, and give it to each person in **Members**, or let
   the identity provider send it. It is exactly one name.
2. Make the account of the connection a member of all of those roles, and give it nothing else that people should not
   have: `GRANT analyst_south, analyst_north TO mad_dash`. It should not be a superuser.

Each query runs after a `SET LOCAL ROLE`, in a transaction of its own, so it works with a pooler that shares
sessions. Kept answers are never given to somebody with another role. As the database looks at every query,
people may write SQL here, which they may not under the rules of the product.

- Whoever has no role, or more than one, reads nothing. So public links, embeds and visitors show none of this.
- Owners and administrators read with the account of the connection.
- Nobody else writes in this connection from here: the account that writes is another one.
- The names of the tables and columns are read with the account of the connection, and appear to whoever may use it.
- It has no copies, and its content is not moved to another connection, nor to it, because nobody can tell here what
  each role reads.
- Dashboards of customers that read it ask for a confirmation, for the same reason.

The other databases have no such mode. In MySQL and SQL Server a query can go back to what the account may do, or the
role adds to it instead of taking its place.

## Rows

A table without a rule is closed: to a member it does not exist. A rule opens the whole table
to everybody who may use the connection, opens it **only to the people and groups that you
choose**, or picks a column and gives rows by its value:

- **to a person or a group**, by a list of values, or every row;
- **by an attribute** of whoever is asking, such as `seller_code`. One rule serves everybody.

What a person reads is the union of what they, their groups and their attribute allow. When
nothing of that applies they read no rows. **Whoever does not have the attribute reads
none**, and so does whoever has it without a value.

A rule is about one table. A model that joins orders to customers needs a rule for both, and
restricting customers does not restrict orders: with a left join, an order whose customer is
closed comes with the columns of the customer empty.

A table that is only for some is not there for the others, as if it had no rule. To give a
group the whole schema of a connection, **Open the other tables** makes a rule for each table that
has none. A table that is created later has no rule, so it stays closed until somebody opens it.

Views can only be opened whole, since a filter on a view may come after it added things up.
Texts, integers, numbers, booleans, UUIDs and dates can filter; timestamps and structured
types cannot. Limits: 256 rules for each connection, 1,000 grants for each rule, 50,000
values in all, and 1,000 values for one person in one table.

## Attributes of a person

They have a name in small letters, and up to 1,000 values. They come from:

| Origin | Set in | Arrives |
|---|---|---|
| the screen | Settings → Team → **Attributes** of the member | when saved |
| SCIM | the provider, see [SCIM](sso-saml-scim.md#attributes-for-the-data-access-rules) | when the provider sends a change |
| SAML | the SAML form, **Attributes for the data access rules** | at each sign-in |
| LDAP | `MD_LDAP_ATTRIBUTES` | at each sign-in |
| OIDC | `MD_OIDC_ATTRIBUTES` | at each sign-in |

**When the same attribute comes from more than one, the first of that list is used**, and the
values of the others are not added to it. An administrator writes a value for one person on
purpose, usually to fix what the directory says, so it comes first. SCIM tells of a change
when it happens, and the other three only when somebody signs in, when they may already be
old. SAML is of the organization, while LDAP and OIDC are of the whole installation.

A value on the screen without anything in it is also a decision: it gives no rows, whatever
the directory says.

The screen of the member shows every origin, which one is in use, and warns when a value
written there covers the one of the directory. Removing it goes back to the directory.

## Columns

A rule can hide columns of its table: from everybody but some groups, or from some groups.
When a person is in one group that sees it and another that does not, they do not.

To whoever a column is hidden from, it is not there: not in the lists of fields, answers,
errors, files, options of a filter, lineage, what the assistant is told nor in MCP. What is
made with it goes too: a metric, a calculated field, a join, a filter of a metric, a segment.

- A model comes without those parts, marked `withheld`, and the person cannot save over
  what they do not see. The same goes for a widget or a dashboard that reads one of them.
- A card that was saved with a hidden column answers that it needs a permission, without
  saying which column. The other cards of the dashboard work.
- Asking for a hidden name gives the same answer as asking for one that never existed.

- A filter of a dashboard whose options come from a hidden column has none, and one that
  depends on it shows all the options that the person may read, without saying that there
  was a relation.
- The [history](history-and-glossary.md) of a model or a card leaves hidden names out of the list
  of changes. A version with something hidden is not opened nor brought back, also when what
  the model is now has nothing to hide.

Deleting a group that columns are hidden from is refused, because it would open them.

**Names that people write are not columns.** The name and the description of a card or of a
dashboard are seen by whoever sees that content. A card called "Margin by product" says that
there is a margin. So are the words of the glossary, which every member and every agent reads, and the
filter values that a person chose before the rule: they are remembered for that person alone.

## What stops working for limited people

- **SQL**: the editor, cards and models written in SQL. Rules cannot be written into a
  statement that somebody typed.
- **Public links and embeds** of a protected connection. A visitor is nobody in particular,
  so there is no rule to apply. The locked parameters of a token are for that
  ([embedding](embedding.md)). A connection that was opened whole still works in both.
- **Copies and rollups**: they have the rows of everybody, so limited people are answered by
  the database. A protected connection has none. The copies in [the lake](lake.md#rules-for-rows-and-columns) are
  something else: they follow the rules of the connection that they came from.
- **Importing spreadsheets and changing connections**, which only administrators do while
  protection is on. The connection with the spreadsheets can only be opened by rules.
- **Exporting models as code or in a solution**, which shows them whole.
- **The SQL and the errors of past queries**, unless the connection was opened whole after
  them.

Deliveries run with the access of whoever saved them last. A digest leaves out a card that
they may not read, and stops when a card is in SQL. A file that was being made in the queue
is refused at the download if what the person may read changed since.

## API

All of it needs an administrator. The addresses start with `/api/v1`.

| Method | Path | |
|---|---|---|
| `GET` | `/organizations/current/data-access-inventory` | connections, what reads them, whether they are reviewed, and the `seal` of the settings of each |
| `GET` | `/datasources/{ulid}/row-policy` | the rules, tables, people and groups, and a `baseline` |
| `POST` | `/datasources/{ulid}/row-policy/review` | checks `rules` against the database; answers a `reviewToken` |
| `POST` | `/datasources/{ulid}/row-policy/preview` | what `person` reads of the table of the rule number `tableIndex` |
| `PUT` | `/datasources/{ulid}/row-policy` | replaces the rules with the reviewed ones |
| `PUT` | `/datasources/{ulid}/row-policy/protection` | `mode`: `rules`, `roles` with `roleAttribute`, or `open`, `baseline`, and in `open` the `ulid` and `seal` of others to open whole |
| `DELETE` | `/organizations/current/row-security` | turns protection off |
| `GET` | `/organizations/members/{ulid}/attributes` | every origin, and which values are `used` |
| `PUT` | `/organizations/members/{ulid}/attributes` | replaces the ones of the screen |
| `GET` | `/organizations/current/attributes` | the names in use |

```json
{
  "name": "orders",
  "mode": "filter",
  "column": "seller_id",
  "attribute": "seller_code",
  "grants": [{ "group": "01J…", "every": true, "values": [] }],
  "hidden": [{ "column": "cost", "everyone": true, "groups": ["01J…"] }]
}
```

`baseline`, `reviewToken` and `seal` are tied to the administrator and to what they saw. If
the rules, the people, the tables or the settings changed since, the answer is `409` and
nothing is saved.

A refusal is `403 auth.forbidden` with a `reason` in the details: `column_hidden`,
`row_scope_table_missing`, `row_scope_connection_review`, `row_scope_sql_base`,
`row_scope_prepared_query_required`, `row_scope_hidden_parts`, `row_scope_delegation_required`,
`row_scope_role_missing`, `row_scope_role_writes`
and others that start with `row_scope_`. None says the name of a column or a table.

## How it is built

`rowaccess.Scope` finds what the person may read of a source: the rows of each table and,
when something is hidden, the columns that are left. `sources` is the only door to the
databases of the customers, and resolves it again for every question. `engine/sqlgen` puts
each filtered table in a subquery with bound values before any join or sum, and refuses a
query about a table or a column that the scope does not open. That is the last barrier: the
lists, the models and the tools are already cut before (`semantic.For`, `boards.Veil`).

The key of a kept answer has the scope in it, so nobody gets the answer of somebody else.

`tests/feature/channels_test.go` goes through every route, tool, delivery and file with two
people who read different things. A new route or tool that is not in its lists makes it fail,
so somebody has to decide what it shows.

This is a boundary of the application, not of the database: whoever has the password of the
database reads everything.
