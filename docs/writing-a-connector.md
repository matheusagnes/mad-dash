# Adding a database

What a new database needs to be one of the engines of mad-dash. There are no plugins: a driver is
code of this repository, reviewed and tested with the others, because it holds the passwords of the
customers and decides what may be run with them.

## Before writing it

- **A driver in Go**, with no C library: the server is one program with nothing to install beside it.
  An HTTP API is as good, and often better.
- **A license that goes with the AGPL-3.0**: MIT, BSD, Apache-2.0. It goes in
  `backend/DRIVER-LICENSES.txt`, which is in the image.
- **A way to dial**: the driver has to take our `DialContext`. The guard against private addresses
  and the SSH tunnel are in it. One that opens its own connections goes around both.
- **A real database to test with**, in a container of the CI. Without one, a server that imitates it,
  and the documentation says that it was never tried on the real one.

## The parts

| Part | Where | What it answers |
|---|---|---|
| Transport | `engine/transport` | connecting, a query with a limit of time and of size, stopping it when the person leaves, version, tables and columns, what each error means |
| Reading SQL | `engine/sqltext` | how its texts, names and comments are written, so that the guard reads what the server will |
| Guard | `engine/guard` | the functions that read files, call addresses or change something |
| Writing SQL | `engine/sqlgen` | the dialect: dates, divisions, nulls, texts, limits, joins, windows |
| Parameters | `engine/params` | how a value travels outside of the text |
| Types | `engine/result`, `engine/meaning` | its types, as text, number, date, moment and boolean |
| Connection | `models.Engines`, `sources/settings.go` | the fields of its form, and which ones send the password somewhere else when they change |
| Studio | `features/datasources` | the fields, the words in four languages and the connection string |

## What it has to do

1. **Never write.** A read-only session or transaction when the database has one, the guard always, and
   everything undone when it has transactions.
2. **Values as parameters.** Nothing that a person wrote is put in the text of a query.
3. **Stop.** Leaving the page or the limit of time ends the query in the database, and not only here.
4. **Bounded answers.** Rows are counted while they arrive: an answer that is too large is refused
   before it is all in memory.
5. **UTC.** The session is in UTC, whatever the server says. The zone of the organization goes in the SQL.
6. **Names with quotes**, always, with the quote doubled inside.
7. **The same answers.** Null is below every value, a division by zero is null, a division of integers
   has decimals, weeks begin on Monday, months are added by the calendar.
8. **Encryption checked** as [SSL](connectors.md#postgresql-mysql-oracle-and-mongodb-ssl) says, and a
   token never sent without it.
9. **Reasons.** A wrong password, an unknown column, a missing right and a limit of time have names
   that the studio knows. The message of the driver may have the address or the password in it, and is
   not shown.

## The tests it joins

- `engine/dbtest`: the database, and how a table is made in it.
- `engine/sqlgen`: the same few hundred questions as every other engine, with the same answers, and the
  golden file of the dialects.
- `engine/transport`: types, names with quotes, limits, stopping, encryption, tables and columns.
- `engine/guard` and `engine/sqltext`: what it refuses, and the texts that try to go around it.
- `.github/workflows/databases.yml`: the container.

Then `docs/connectors.md`: how to connect, a user that only reads, and what is different in it.
