# Writing in your databases

A dashboard can have a **button** that adds a row or runs a procedure, and a **table that people edit**.
It writes in your own database, so it is off until an administrator turns it on, and only touches what
the administrator opened.

It works in PostgreSQL, MySQL (and MariaDB) and SQL Server. Every other kind of connection says that it is
only read, and so does the [lake](lake.md).

## Turn it on

In **Connections › a connection › Writing**, which only administrators see:

1. **Login that writes.** Another login of the same database. It cannot be the one that reads, and
   nothing but this feature ever uses it. Give it only the tables and the operations that you will open:

   ```sql
   CREATE ROLE dash_writer LOGIN PASSWORD '…';
   GRANT SELECT, INSERT, UPDATE ON orders TO dash_writer;
   ```

   It always enters with its password, also when the one that reads uses the identity of a cloud. It is
   erased when the connection goes to another server, database, tunnel or kind of database, and
   when the connection goes to the trash.
2. **What can be written.** A table, with its fields, or a procedure, with its parameters.
3. **Who uses it.** People and groups. An editor does not write because they edit dashboards, and a reader
   may be given this and nothing else. Whoever uses it also needs access to the connection. Administrators
   always may.

### A table

Only a table with a primary key can be opened: the key says which row changes, and it never changes after the
row exists. For each field you choose when it can be filled in (only shown, when the row is created, or always),
whether it is required, its smallest and largest value, the length of a text, and a list of options. A column
that is not a field is not shown, not kept, and cannot be asked for. SQL Server also needs `ALTER` on the table
to bring back a deleted row with the number that it had.

You also choose whether rows can be created, changed and deleted, and how many go in one action (up to 500).

### A procedure

The name of the procedure and its parameters, each with a kind. People fill in the values, and nothing else of
theirs gets there. A parameter marked as secret is not kept in the history. What a procedure does inside is not
known here, so it cannot be undone from here, and people who only see some rows cannot run one.

A procedure can also keep a part by itself, with a `COMMIT` of its own, and fail after. So each run is in the
history before it starts, and one that fails stays there, as *failed, and may have changed something*.

## On a dashboard

In the editor, **Text › Button that writes** or **Table to edit**. A filter of the dashboard can give its
value to a field: it chooses the rows of the table and is already filled in the form.

- Nothing is saved while somebody types. They review what is there **before** and **after**, and confirm.
- All the changes of one action in a table are kept, or none. In MySQL this takes a table of InnoDB, as they are
  by default: MyISAM keeps each row at once.
- When somebody else changed the row in the meantime, nothing is saved and the person is told.
- The same request sent twice, after a lost connection, writes once.
- Whoever may not write sees the dashboard without the card. A PDF, a subscription and a public link never
  have it.

Files of [content as code](content-as-code.md), [packages](solution-packages.md) and the copies of a
[template](templates.md) do not have these cards: where they write is of one database.

## Who sees what

- The [rules about rows](studio-row-security.md) hold. A row or a column that a person does not see cannot be changed, and
  the answer is the same as for one that does not exist. A row cannot be moved to where they would not see
  it. When the database refuses something because of rows that they do not see, they are not told why.
- Where [each customer has its own database](customers.md#one-database-for-each-customer), the change goes to
  the one of the customer, with the login that writes **there**.
- The people of a [customer](customers.md) only use it in a connection of that customer, in one where each customer has a
  database, or in one with rules about rows.
- **No key of the API and no agent writes**: not the assistant, not a program connected through
  [MCP](mcp.md). A person confirms each change.

## In an embed

Three things have to be true: the administrator allowed it for the table (**Can be used in embedded
dashboards**), the published dashboard has the card, and the [token](embedding.md) names it:

```json
{ "params": { "customer_id": "42" }, "writes": ["01j9…"], "subject": "maria@portal" }
```

Whoever asks for the token has to be somebody who may write there. When it is the server of your site, with a
[key](api-keys.md), give the use of the table to the account of the key. Every value in `params` has to choose a field
in the card, or the token is refused: the visitor would write outside of what it locks. `subject` is the name in the history. Taking the
permission away from the table closes it for every token at once.

> **A token with `writes` and no `params` writes in any row of the table**, or runs the procedure with any
> values. That is right for a portal of your own team. For a page of your customers, lock in `params` what
> says whose each row is. The studio warns when nothing is locked.

## Undoing, and what is kept

**History** in the table shows what was written, by whom and when, with the values before and after. People see
their own, and administrators see all. The rules about rows do not reach
administrators, here as everywhere. **Undo** puts the rows back while they still are as that change left
them. It is not possible when somebody changed the row after, for a procedure, and for a deleted row that had
columns that are not among the fields.

The values are encrypted in the database of mad-dash, and are forgotten with the [audit trail](audit.md), after
`MD_AUDIT_RETENTION_DAYS`. The trail itself has who, when, where and how many rows, and never a value.

If the connection is lost while the database is saving, the answer is `write.unknown`: it may have been saved,
and the history says that it was not confirmed. A procedure that fails answers `write.failed`. Look at the rows
before trying again, in both.

## API

Everything is under `/api/v1/writes`, for a person who is signed in, and the same under
`/api/embed/v1/writes` with the token of an embed.

| Request | What it does |
| --- | --- |
| `GET /writes` | what you may use. Administrators also get how each one is set |
| `POST /writes`, `PUT /writes/{ulid}`, `DELETE /writes/{ulid}` | open, change and close (administrators) |
| `GET /writes/{ulid}` | its fields, and why it cannot be written now, if so |
| `GET /writes/{ulid}/records` | the rows, 25 at a time: `page`, `search`, `sort`, `descending`, `where[field]=value` |
| `POST /writes/{ulid}/changes` | `{request, changes: [{do, key, version, values}]}`, with `do` as `create`, `update` or `delete` |
| `POST /writes/{ulid}/calls` | `{request, values}` runs the procedure |
| `GET /writes/{ulid}/changes` | the history |
| `POST /writes/{ulid}/changes/{change}/undo` | undoes one |
| `GET`, `PUT /datasources/{ulid}/writing` and `POST …/writing/test` | the login that writes (administrators). The password is never answered |

`key` and `version` come with each row and go back with the change. `request` is an id of 16 to 64 characters
that you make, and the same one is never done twice. The errors are in [API errors](api-errors.md).
