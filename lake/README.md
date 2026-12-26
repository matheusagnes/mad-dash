# The engine of the copies of the data

`mad-lake` keeps copies of the data of each organization, and answers queries about them. The
copies are Parquet files that DuckDB writes and reads, with the DuckLake format. The server
asks it, and an installation without it has everything else.

```
docker build -t mad-lake:latest lake
docker run --network none --read-only --tmpfs /tmp -v <data>:/data mad-lake
```

It needs no network, and is given no secret, unless the files go to a [bucket](#files-in-a-bucket). It has
three roles:

- `mad-lake serve` is the one that an installation runs. It answers on `/data/lake/engine.sock`,
  and starts the other two.
- `mad-lake read` answers about the published tables of one organization. It starts with the first
  question, and ends when nobody has asked for five minutes.
- `mad-lake write` does one order in the lake of one organization, and ends.

The socket and the files are only for the user that it runs as, which is `10001`, the same as in
the image of the server. Run both as the same user, whichever it is, with the folder shared
between them. The server writes the files of a delivery there, and the engine deletes them.

Whoever can open the socket can ask:

- `POST /lakes/{lake}/query` with `{"sql", "params", "limit"}` gives `{"columns", "rows",
  "truncated"}`. Closing the request stops the query.
  With `"lines": true` they come one in each line: the columns, each row, and `{"truncated"}` or
  `{"failure"}`. An answer without that last line is not whole. `"seconds"` is how long it may
  take, up to 600, when it is not the usual. `"hide": [{"table", "column"}]` are columns that are not
  there for this question, whatever it says: `*` does not bring them, and their names are not found.
- `POST /lakes/{lake}/order` with one of `{"deliver"}`, `{"tidy"}`, `{"drop": "<table>"}` and
  `{"clear": true}`, which drops every table, or with `{"look"}` and `{"erase"}`, or with `{"move": "store"}`,
  `{"move": "disk"}` and `{"empty": true}`, which are about where the files are. There is one order at a time in each lake, and the
  ones that wait do not keep the other lakes from writing.
- `GET /healthy` gives `{"temporary": {"limit", "free", "enough"}}`, in megabytes.

What was not done gives `{"code", "message"}`:

| Code | What happened |
| --- | --- |
| `refused` | It asked for something that is not allowed |
| `failed` | DuckDB could not do it |
| `changed` | The columns of a delivery do not fit in the published table |
| `memory` | It needed more memory, or more temporary disk, than one engine may use |
| `timeout`, `too_large` | It took too long, or the answer is too large |
| `busy` | Every engine is in use |
| `empty` | Nothing was published yet |
| `stopped` | The process ended in the middle |
| `store` | The bucket with the files did not answer, or refused. The log says why |

## A delivery

The rows of a table come in files, and a delivery publishes them:

```
/data/lake/<lake>/arrivals/<run>/<name>.json.gz    whoever delivers writes these first
/data/lake/<lake>/published/                       and only the engine writes these
```

```json
{"deliver": {
  "run": "01KDC0…", "table": "orders", "mode": "update", "key": ["id"], "newest": "updated_at",
  "columns": [{"name": "id", "type": "BIGINT"}, {"name": "total", "type": "DECIMAL(12,2)"}, {"name": "updated_at", "type": "TIMESTAMP"}],
  "files": ["1.json.gz", "2.json.gz"],
  "checks": [{"id": "key", "kind": "unique", "columns": ["id"], "holds": true}, {"id": "size", "kind": "drop", "limit": 50, "holds": true}]
}}
```

Each line of a file is a JSON object with the names of the columns, and the file is compressed
with gzip. A number that has to be exact, a date and a time are texts. Any language writes this
without a library for Parquet, and nothing is lost in it.

What a delivery promises:

- **All or nothing.** It is one transaction. Until it ends, everybody reads the version from
  before, and so they do after an error, a `kill -9` or a check that failed.
- **Once.** The name of the run is written in the same transaction. Asking again for the same run
  changes nothing, and gives the receipt of the first time with `"repeated": true`. So whoever got
  no answer just asks again.
- **`mode`** says what becomes of the rows that are there: `replace` puts these in their place,
  `append` adds these, `update` changes the ones with the same `key` and adds the others, `window`
  changes the ones of a `period`, `{"column", "from", "to"}` without its end, and `keep` takes away the ones whose key did not come.
- **What is not there is told.** A delivery of `keep` with `"missing": "<another run>"` leaves the
  keys that came and that the table does not have in `missing.json.gz`, in the arrivals of that
  run, as texts. Whoever delivers sends their rows with it.
- **`of`**, as `{"account_id": "123"}`, is for a table with the rows of many owners, each one with
  deliveries of its own. Only the rows of that owner are changed or taken away, whatever the `mode`
  is and even if another one has the same `key`, and a delivery with a row of another one is
  `refused`. `rows` and `drop`, in the checks, look at the ones of the owner, and `unique` at the whole
  table. A `replace` changes no type then, because the table is of the others too.
- **The same period again** does not repeat rows. A delivery with a row that is not in its period
  is `refused`, because the next one would not take it away.
- **Out of order is fine.** With `newest`, a row never takes the place of a newer one, in the
  files or in the table.
- **A new column does not break who reads.** It is added, and is empty in the rows from before.
  One that did not come stays. A type may only become a wider one, such as `INTEGER` a `BIGINT`.
  Any other change is `changed`, and a `replace` is the way to accept it.
- **Checks** look at the table as it would be. One that `holds` keeps the version from before,
  and the receipt says what it found. The files stay, and the same run with `"anyway": true`
  publishes them. If nobody asks, `tidy` deletes them.

## Versions and space

`{"tidy": {"versions": …, "grace": …}}`, in nanoseconds, joins small files, forgets old versions
and deletes the files that no version has. `grace` is how long a file waits after that, because a
query that is running may still read it.

With `arrivals`, it deletes the files of the deliveries that got nothing new for that long: they
are rows of a customer, and nobody asked for them again. With `tables`, the ones that are not in it
are dropped, but for those that got something in the last day, which may be newer than the list.
An empty list is `refused`.

## Erasing a person

`{"look": {"signs": [{"table": "people", "column": "email", "value": "ana@example.com"}]}}` tells how many
rows each sign has, and which texts mention a value. `{"erase": {"signs": […], "grace": …}}` takes those
rows away with all the versions from before, waits for `grace`, deletes the files, writes the catalog
again, and then looks for what may be left: rows, files that no table has, and the bytes of the value in
the catalog. What is found is a failure with the code `left`. It can be asked again, and goes on from
wherever it stopped. Capital letters and spaces around a value do not count.

`-disk` is how many megabytes all the engines may write in the temporary folder. Each one has the
same part of it, `disk / (readers + writers)`, so together they cannot go over it. A query that
needs more gives `memory`. Most queries write nothing. The heaviest one of the tests, with
`count(DISTINCT)` for each of 500,000 customers in 50 million rows, writes 1.6 GB, and that is why
the default is 16384, which gives 2 GB to each one of 8. Put the folder on a disk, and not in memory. When it has less free space than that, the
log says so when the program starts, and so does `/healthy`: give it more, or lower `-disk`.

The folder of a lake can be copied to another place or machine, and opens there. Copy it while
nobody writes, with `catalog.sqlite-wal` if it is there.

## Files in a bucket

The variables `MD_LAKE_S3_*` ([Configuration](../docs/configuration.md#copies-of-whole-tables)) say which one. `engine/store.go` reads them, and the
engines of the organizations get them from the one of the installation, and nothing else. What changes is only
where the Parquet files are, in `s3://<bucket>/<prefix>/<lake>/`. The catalogs, the arrivals and the socket are in the
folder as before, and all that a [delivery](#a-delivery) promises is the same: the transaction is the one of the
catalog, and a file that was sent without it is a file of nobody, which `tidy` deletes.

- **The catalog says where its files are.** A lake that was made on the disk stays there when a bucket is
  chosen, and one that is in a bucket does not open without it, or with another one.
- **DuckDB may only open the folder of the lake and its part of the bucket.** This is a lock of DuckDB, as the one
  of the folder is.
- **Each file is encrypted**, with a key of its own that is in the catalog.
- **The key of the bucket is not told.** No error has the statement that uses it, and what the bucket says goes to the
  log, without it. Who asked gets the code `store`.
- `{"move": …}` copies the tables of now to another catalog, `moving.sqlite`, reads them back and compares them. Then
  `serve` ends the engine that reads the lake and gives the new catalog the name of the other one, which stays as `left.sqlite`
  until the next `tidy`, `erase` or `move` deletes its files. A process may die at any point of it.
- `stored`, in the folder of the lake, has how many bytes are in the bucket, for who counts them. While it is there,
  ask for `{"empty": true}` before deleting the folder.
- **One installation for each folder of a bucket.** `installation`, beside the lakes, has the name of this one, and
  `mad-lake.json` in the bucket the one of whoever wrote first. A writer looks at it before anything else, and is `refused` if it is of another.
  `MD_LAKE_S3_TAKE_FROM` is for whoever takes its place.
- `serve -only-read` refuses every order. It is for a copy of an installation, which has the same files as the real one.

## Why it is a module and a process of its own

DuckDB is C++. With it in another module, the server is still one static binary without cgo,
and a test of `backend/engine` fails if it ever requires DuckDB. In another process, a failure
or a lack of memory ends the engine of one organization, and the next question starts it again.

DuckDB does not always stop a query that was cancelled: of some hundred `WITH RECURSIVE` without an
end, one never comes back. When a query goes on for three seconds after its time, the process answers
`timeout` and ends. The other queries that it had only read, so they are asked again, once, in a
new one. The one that got stuck is not.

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
5. **The container**: no network but for the bucket, if there is one, no root, and a disk that it cannot write.

The guard is needed because inside the allowed folder the locks still let a query write a file,
attach a database, read the tables of the catalog, go back to a version of a table with the
rows that were deleted since, and, when there is a bucket, add the key of another one, which it may not open. DuckDB has no
setting against that. Without a bucket the extension that has such keys is not loaded. The views are needed because a list of forbidden names is not
enough: `USING`, `NATURAL JOIN` and the `GROUP BY` of a `PIVOT` reach a column without
mentioning it as one, and a `NATURAL JOIN` can even compute its name.

A writer runs no SQL that somebody typed. It is given names and types, which it checks and
quotes, and it may only open files in the folder of its organization.

## Reading while somebody writes

A query reads one version from beginning to end: the transaction of its views is also the one of
the catalog. The writer turns on the write-ahead log of SQLite. Without it a query that is running
makes the next publication fail with `database is locked`.

## Another version of DuckDB

Change it in `go.mod`, and `go run ./extensions <folder>` downloads its extensions. Then run the
tests: `TestEveryAllowedFunctionExists` tells which names went away. What is new stays refused
until somebody adds it to `engine/names.go`.

## Tests

```
go run ./extensions /tmp/duckdb
MD_LAKE_EXTENSIONS=/tmp/duckdb go test ./...
```

`.github/workflows/lake.yml` runs them inside the image, without a network, on amd64 and arm64,
and looks for a query that escapes for ten minutes. The fuzz tests do not trust the guard:
`EXPLAIN` tells what DuckDB is going to read, and the rows are searched for a text that only the
forbidden files have.

`./lake/on-a-bucket.sh` runs the same ones with the files in SeaweedFS, over TLS, and the ones of `engine/store_test.go`
that only a bucket has. They need `MD_LAKE_S3_*`, so any other service can be tried in the same way, with a bucket for it.

`gh workflow run lake.yml` also tries a table with 50 million rows, as it does each week.
