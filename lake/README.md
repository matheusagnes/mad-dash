# The engine of the copies of the data

`mad-lake` answers queries about the published tables of **one organization**. It reads
Parquet files with DuckDB, through the DuckLake format. The server does not use it yet, and an
installation without it has everything that it had.

```
docker build -t mad-lake:latest lake
docker run --network none --read-only --tmpfs /tmp -v <data>:/data mad-lake \
  -folder /data/<organization>/published -socket /data/<organization>/engine.sock
```

It answers on a socket, so it needs no network at all, and it is given no secret:

- `POST /query` with `{"sql", "params", "limit"}` gives `{"columns", "rows", "truncated"}`, or
  `{"code", "message"}`, where the code is `refused`, `failed`, `memory`, `timeout`, `too_large`
  or `busy`. Closing the request stops the query.
- `GET /healthy` gives 204.

## Why it is a module and a process of its own

DuckDB is C++. With it in another module, the server is still one static binary without cgo,
and a test of `backend/engine` fails if it ever requires DuckDB. In another process, a failure
or a lack of memory ends the engine of one organization, and the next question starts it again.

## What is between a query and the rest of the disk

No layer is enough alone. The tests try each one without the others.

1. **One process for each organization**, which is only given the folder of its published tables.
2. **The locks of DuckDB** (`engine/reader.go`): one folder, no download of extensions, the
   catalog attached to read, limits of memory and of temporary disk, and then no more access to
   the outside and no change of settings.
3. **The guard** (`engine/guard.go`). DuckDB reads the statement and gives its tree. The guard
   walks all of it and accepts only what is in `engine/names.go`: clauses, published tables,
   types, and functions that compute a value. Whatever it does not know is refused.
4. **Views**. The statement runs in a transaction where the name of each table that it reads is
   a view with only the published columns. DuckDB adds other columns to a table (`filename`,
   `file_row_number`, `file_index`, `rowid`, `snapshot_id`), and the first is the path on the
   server. They are not in a view, whatever a new version adds.
5. **The container**: no network, no root, and a disk that it cannot write.

The guard is needed because inside the allowed folder the locks still let a query write a file,
attach a database, read the tables of the catalog, and go back to a version of a table with the
rows that were deleted since. The views are needed because a list of forbidden names is not
enough: `USING`, `NATURAL JOIN` and the `GROUP BY` of a `PIVOT` reach a column without
mentioning it as one, and a `NATURAL JOIN` can even compute its name.

## Reading while somebody writes

A query reads one version from beginning to end: the transaction of its views is also the one of
the catalog. Whoever makes the catalog has to turn on the write-ahead log of SQLite. Without it
a query that is running makes the next publication fail with `database is locked`.

## Another version of DuckDB

Change it in `go.mod`, and `go run ./extensions <folder>` downloads its extensions. Then run the
tests: `TestEveryAllowedFunctionExists` tells which names went away. What is new stays refused
until somebody adds it to `engine/names.go`.

## Tests

```
go run ./extensions /tmp/duckdb
MD_LAKE_EXTENSIONS=/tmp/duckdb go test ./engine
```

`.github/workflows/lake.yml` runs them inside the image, without a network, on amd64 and arm64,
and looks for a query that escapes for ten minutes. The fuzz tests do not trust the guard:
`EXPLAIN` tells what DuckDB is going to read, and the rows are searched for a text that only the
forbidden files have.
