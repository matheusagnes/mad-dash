# Connectors

mad-dash connects to nineteen engines. ClickHouse, Trino, Druid, BigQuery, Snowflake, Athena and
Databricks are reached over HTTP;
the others speak the protocol of their database, with drivers written in Go: there is no
client of the database to install. Everything above the transport —
the semantic layer, the SQL guard, the row caps, the audit log — is identical for
all of them.

| Engine | Reached over | Tunnel (SSH) | Read-only enforced by |
|---|---|---|---|
| MySQL / MariaDB | its protocol | yes | `SET TRANSACTION READ ONLY` + statement guard |
| PostgreSQL | its protocol | yes | `SET TRANSACTION READ ONLY` + statement guard |
| SQLite | a local file | — | `PRAGMA query_only` + statement guard |
| SQL Server | its protocol | yes | statement guard + every query in a transaction that is undone |
| Oracle | its protocol | yes | `SET TRANSACTION READ ONLY` + statement guard |
| Firebird | its protocol | yes | a read-only transaction + statement guard |
| ClickHouse | HTTP interface | yes | `readonly=1` on every request + statement guard |
| Redshift | the protocol of PostgreSQL | yes | `SET TRANSACTION READ ONLY` + statement guard |
| **Trino**, Starburst | HTTP | yes | **statement guard only** + the rights of your user |
| **Spark** | its Thrift server | yes | **statement guard only** + the rights of your user |
| **Druid** | HTTP | yes | **statement guard only** + the rights of your user |
| Vertica | its protocol | yes | a read-only session, which is not enough + statement guard + every query in a transaction that is undone |
| SAP ASE (Sybase) | its protocol | yes | statement guard + every query in a transaction that is undone |
| MongoDB | its protocol | yes | nothing but reading is ever asked + statement guard |
| **BigQuery** | REST (Jobs API) | — | **statement guard only** + your IAM roles |
| **Snowflake** | SQL REST API v2 | — | **statement guard only** + your Snowflake role |
| MotherDuck | the protocol of PostgreSQL | — | statement guard + every query in a transaction that is undone |
| **Athena** | its API in AWS | — | **statement guard only** + your IAM policy |
| **Databricks** | SQL Statement Execution API | — | **statement guard only** + your grants |

The rows in bold are why this page exists.

### What was tested against the real thing

| Database | The automatic tests ask |
|---|---|
| MySQL, MariaDB, PostgreSQL, SQLite, ClickHouse, Oracle, Firebird, Trino, Spark, MongoDB, Druid, Vertica, SAP ASE | a real server |
| SQL Server | a server only when somebody runs them with one, because they have none |
| **Redshift** | a PostgreSQL that has its functions. **Never the service itself** |
| **Athena, Databricks, Snowflake, BigQuery** | a server inside the test, which answers as the documentation says. **Never the service itself** |
| **MotherDuck** | the same, and a real DuckDB for the names of its tables. **Never the service itself** |

The services in bold only exist in the cloud of who sells them. The SQL of Athena is the one of Trino, and the
one of Databricks is the one of Spark, so both are asked to real servers of those. What nobody has seen yet is
how each service signs in, waits, stops a query and says what is wrong. Try yours with the test of the
connection, and tell us what differs.

---

## The read-only guarantee, and where it comes from

Every other connector has a **server-side switch** that makes a write physically
impossible, and mad-dash sets it. BigQuery, Snowflake, Trino, Athena, Databricks, Spark and Druid have no equivalent:
there is no read-only session, no read-only job flag, no read-only transaction
mode. If the credentials may write, a statement that writes will write.

That leaves exactly two fences, and **both are mandatory**:

1. **The statement guard** (`engine/guard`). Applied to every statement
   mad-dash sends — including the ones it generates itself — and **not** tied to
   the connection's read-only switch, because there is no server switch that
   switch could ask for. It requires a single statement (no `;`), a leading
   `SELECT` or `WITH`, and refuses the write verbs that can still appear inside a
   statement. That alone makes BigQuery's `EXPORT DATA` (writes files to GCS) and
   Snowflake's `COPY INTO <location>` (unloads a table to a stage) unreachable.
2. **The warehouse-side role.** The one fence that survives a bug in the first.
   Configure it as described below; it takes two minutes and it is the difference
   between "a read-only BI tool" and "a BI tool that happens not to write".

Snowflake also gets a server-side belt for the multi-statement rule:
`MULTI_STATEMENT_COUNT=1` is pinned on every request, so Snowflake itself refuses
a request that carries more than one statement.

---

## BigQuery

### What mad-dash sends

One `jobs.query` request per statement, authenticated with an OAuth2 access token
minted from your service-account key (RS256 JWT assertion → token, cached until it
expires, re-minted on a 401). No `google/cloud-bigquery` SDK is installed —
authentication is one signed JWT and one form POST, and every outbound call in
mad-dash goes through the same HTTP client so the wire stays fakeable and audited.

Every job carries:

- `useLegacySql: false` — GoogleSQL, always.
- `parameterMode: NAMED` + `queryParameters` — values **never** join the SQL text.
  `?` and `:name` markers become `@md_p0` / `@name` references.
- `defaultDataset` — which is why models can keep referring to bare `` `orders` ``
  instead of `project.dataset.orders`.
- `maximumBytesBilled` — the hard cost cap (below).
- `jobTimeoutMs` + `timeoutMs` — the shared `MD_STATEMENT_TIMEOUT_MS` budget.
- `maxResults` — the render-row cap plus one truncation sentinel; paging stops
  there rather than walking a billion-row result.
- `labels: {app: mad-dash}` — so BigQuery's billing export can attribute the spend.

### Setting up the service account

```bash
PROJECT=acme-analytics
DATASET=analytics

gcloud iam service-accounts create mad-dash \
  --project "$PROJECT" --display-name "mad-dash (read-only BI)"

SA="mad-dash@${PROJECT}.iam.gserviceaccount.com"

# Run jobs (and be billed for them) in the project …
gcloud projects add-iam-policy-binding "$PROJECT" \
  --member "serviceAccount:${SA}" --role roles/bigquery.jobUser

# … and READ exactly one dataset. Never roles/bigquery.dataEditor,
# never roles/bigquery.admin, never a project-wide dataViewer if one
# dataset is enough.
bq add-iam-policy-binding \
  --member "serviceAccount:${SA}" \
  --role roles/bigquery.dataViewer \
  "${PROJECT}:${DATASET}"

gcloud iam service-accounts keys create mad-dash-key.json \
  --iam-account "$SA" --project "$PROJECT"
```

Upload `mad-dash-key.json` in **Conexões → Nova conexão → BigQuery**. It is stored
encrypted with `APP_KEY` and is never returned by the API — the studio only ever
learns *that* a credential exists.

Optional, and worth it: also grant `roles/bigquery.metadataViewer` on the
**project** if you want table row counts in the schema tree. They come from
`INFORMATION_SCHEMA.TABLE_STORAGE`, which is region-scoped; without the grant (or
without a configured location) the tree simply shows no counts instead of failing.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Projeto (GCP) | `options.project_id` | the project the JOB is billed to. Blank = the `project_id` inside the key file |
| Dataset | `database` | the dataset queries resolve against (`defaultDataset`) |
| Localização | `options.location` | `US`, `EU`, `southamerica-east1`, … BigQuery **refuses** to read a dataset from another region, and that failure reads as "Not found: Dataset" — set it |
| Limite de bytes por consulta | `options.max_bytes_billed` | per-connection cost cap; blank = the instance default |
| Credencial | `credentials` | the service-account JSON, encrypted at rest |

### Cost caps — the important part

BigQuery bills **bytes scanned**, so a single unfiltered `SELECT *` over a large
table is an invoice, not a slow render. mad-dash sends `maximumBytesBilled` on
every job: when BigQuery's own estimate exceeds it, the job is **refused before it
runs** and nothing is billed. The refusal surfaces as the `query.cost_limit` API
error with a message telling the user to narrow the query or raise the cap.

- Instance default: `MD_BIGQUERY_MAX_BYTES_BILLED`, shipped at **20 GiB**
  (≈ USD 0.12 per query at the on-demand rate).
- Per connection: the **Limite de bytes por consulta** field.

Before running anything, the SQL editor's **plan** button performs a BigQuery
**dry run** instead: free, reads no table data, validates the statement against
the real schema, and reports what the query *would* scan next to the cap. That is
the honest answer to "explain" on an engine whose plan only exists after the job
has already cost money.

Two habits keep the bill boring: filter on the **partition column** in every model
(BigQuery prunes partitions, not rows), and set a GCP **custom quota** on
`BigQuery API — Query usage per day` so a dashboard full of individually-capped
queries still cannot surprise you.

### Types

| BigQuery | mad-dash | Notes |
|---|---|---|
| `INT64` / `NUMERIC` / `BIGNUMERIC` / `FLOAT64` | number | values stay strings until the shared normalizer applies the >15-digit precision rule, so a `BIGNUMERIC` never loses digits to JavaScript |
| `BOOL` | boolean | |
| `STRING` | string | |
| `DATE` | date | |
| `DATETIME` / `TIMESTAMP` | datetime | `TIMESTAMP` arrives as epoch seconds and is rendered as UTC `YYYY-MM-DD HH:MM:SS` |
| `BYTES` | binary | base64, shown as a byte badge |
| `JSON` | json | |
| `STRUCT` / `RECORD` | json | **degraded**: serialized to compact JSON text |
| `ARRAY` (any `REPEATED` field) | string | **degraded**: serialized to compact JSON text |
| `GEOGRAPHY` / `INTERVAL` / `RANGE` | string | |

Nested columns are never dropped and never crash a render — the cell shows the
JSON. To work with the elements, unnest them in a SQL widget.

### Known divergences

- **No `ILIKE`.** BigQuery has none, so a case-insensitive "contains" filter
  compiles to a case-**sensitive** `LIKE`. Rewriting it as
  `LOWER(col) LIKE LOWER(?)` would defeat every partition and cluster prune on
  that column — on BigQuery that is a bill, not just a slow query. Store a
  lower-cased helper column if you need it.
- **No primary/foreign keys in the schema tree.** BigQuery constraints are
  unenforced, opt-in and absent from virtually every real dataset, so mad-dash
  does not pay two metadata queries per introspection to report an empty list.
  Declare joins in the model instead.
- **No SSH tunnel.** There is nothing to tunnel to; BigQuery is one public API.

---

## Snowflake

### What mad-dash sends

One `POST /api/v2/statements` per statement over the **SQL REST API**, authenticated
with a **key-pair JWT** (RS256, signed with your private key, issuer carrying the
public-key fingerprint, cached until shortly before it expires, re-signed on a 401).
There is deliberately **no ODBC**: an ODBC connector would mean a driver manager, a
vendor `.so` per platform and a build step, for a warehouse that ships a perfectly
good HTTP API.

Every request pins four session parameters, because leaving any of them to the
account default would make results depend on somebody else's settings:

| Parameter | Why |
|---|---|
| `MULTI_STATEMENT_COUNT=1` | fail-closed: Snowflake itself refuses a request carrying more than one statement |
| `STATEMENT_TIMEOUT_IN_SECONDS` | the shared `MD_STATEMENT_TIMEOUT_MS` budget, killed server-side |
| `TIMEZONE=UTC` | mad-dash assumes stored datetimes are UTC; otherwise `TIMESTAMP_LTZ` values would render in the account's zone and the same dashboard would disagree with itself |
| `BINARY_OUTPUT_FORMAT=BASE64` | so `BINARY` columns arrive in the encoding the transport turns into the product's binary marker |

`WEEK_START` is deliberately **not** pinned: week buckets are computed with
`DAYOFWEEKISO` arithmetic, which is immune to it, so a Monday-start week stays a
Monday-start week even for SQL you write by hand.

### Setting up the role and the key

```sql
-- A role that can read and nothing else.
USE ROLE SECURITYADMIN;
CREATE ROLE IF NOT EXISTS MAD_DASH_READER;

USE ROLE SYSADMIN;
GRANT USAGE ON WAREHOUSE BI_WH             TO ROLE MAD_DASH_READER;
GRANT USAGE ON DATABASE  ANALYTICS         TO ROLE MAD_DASH_READER;
GRANT USAGE ON SCHEMA    ANALYTICS.PUBLIC  TO ROLE MAD_DASH_READER;
GRANT SELECT ON ALL TABLES    IN SCHEMA ANALYTICS.PUBLIC TO ROLE MAD_DASH_READER;
GRANT SELECT ON ALL VIEWS     IN SCHEMA ANALYTICS.PUBLIC TO ROLE MAD_DASH_READER;
GRANT SELECT ON FUTURE TABLES IN SCHEMA ANALYTICS.PUBLIC TO ROLE MAD_DASH_READER;
GRANT SELECT ON FUTURE VIEWS  IN SCHEMA ANALYTICS.PUBLIC TO ROLE MAD_DASH_READER;

USE ROLE USERADMIN;
CREATE USER IF NOT EXISTS MAD_DASH
  DEFAULT_ROLE      = MAD_DASH_READER
  DEFAULT_WAREHOUSE = BI_WH
  TYPE              = SERVICE;   -- no password, no MFA prompt
GRANT ROLE MAD_DASH_READER TO USER MAD_DASH;
```

Generate the key pair (unencrypted is fine; an encrypted key works too — mad-dash
stores the passphrase in the ordinary password field):

```bash
# private key (PKCS#8) — this is what you paste into mad-dash
openssl genrsa 2048 | openssl pkcs8 -topk8 -inform PEM -out rsa_key.p8 -nocrypt
# public half — this goes on the Snowflake user
openssl rsa -in rsa_key.p8 -pubout -out rsa_key.pub
```

```sql
-- paste the body of rsa_key.pub WITHOUT the BEGIN/END lines
ALTER USER MAD_DASH SET RSA_PUBLIC_KEY='MIIBIjANBgkq...';
```

Then, in **Conexões → Nova conexão → Snowflake**, upload `rsa_key.p8`.

Give the warehouse a short `AUTO_SUSPEND` (60s is plenty for BI) — schema syncs and
introspection never resume it, because they read `INFORMATION_SCHEMA`, which is
served by the cloud services layer and consumes no credits.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Identificador da conta | `host` | `myorg-myaccount`, or the legacy locator `xy12345.sa-east-1.aws`. Without `.snowflakecomputing.com` (it is appended) |
| Usuário | `username` | the user the public key is registered on |
| Banco de dados / Schema | `database` / `options.schema` | schema defaults to `PUBLIC` |
| Warehouse / Role | `options.warehouse` / `options.role` | |
| Chave privada RSA | `credentials` | PEM (PKCS#8), encrypted at rest |
| Senha da chave privada | `password` | only for an encrypted key |

### Identifier case — read this before debugging a "does not exist"

Snowflake resolves names the way the SQL standard says and almost no other engine
does:

```
orders      unquoted  → FOLDED TO UPPER CASE → the stored name is ORDERS
"orders"    quoted    → taken VERBATIM       → the stored name is orders
```

So a database created as `create database analytics` is stored as `ANALYTICS`, and
`"analytics"` does not exist. mad-dash reproduces Snowflake's own parser **once, at
the edge**: what you type into the connection form is folded exactly as Snowflake
would fold it (wrap it in double quotes to keep a mixed-case name), and everything
below only ever sees stored names — table and column names come from
`INFORMATION_SCHEMA`, which reports what is stored, and the query grammar quotes
them verbatim. No layer ever re-folds a name that was already resolved.

Practical consequence: type `analytics` and `public` in the form for objects you
created normally; type `"myTeam"` (with the quotes) for one somebody created
quoted.

### Types

| Snowflake | mad-dash | Notes |
|---|---|---|
| `NUMBER` / `DECIMAL` / `INT` (API: `fixed`) | number | values stay strings until the shared normalizer applies the >15-digit precision rule, so `NUMBER(38,0)` never loses digits |
| `FLOAT` / `DOUBLE` (API: `real`) | number | |
| `VARCHAR` / `TEXT` | string | |
| `BOOLEAN` | boolean | |
| `DATE` | date | arrives as *days since epoch*; rendered `YYYY-MM-DD` |
| `TIME` | string | arrives as *seconds since midnight*; rendered `HH:MM:SS` |
| `TIMESTAMP_NTZ` / `_LTZ` / `_TZ` | datetime | arrive as fractional epoch seconds (`_TZ` adds an offset); rendered `YYYY-MM-DD HH:MM:SS` |
| `BINARY` | binary | base64, shown as a byte badge |
| `VARIANT` / `OBJECT` | json | already JSON text on the wire |
| `ARRAY` | string | **degraded** to JSON text — a cell holding a list is text |
| `GEOGRAPHY` / `GEOMETRY` | string | |

### Known divergences

- **No primary/foreign keys in the schema tree.** Snowflake constraints are
  unenforced and their column lists are not queryable from `INFORMATION_SCHEMA`
  (only `SHOW PRIMARY KEYS`, which is not a query). Declare joins in the model.
- **No indexes.** Snowflake has micro-partitions and clustering keys, which are
  physical layout rather than a schema concept.
- **No SSH tunnel.** The SQL API is a public HTTPS endpoint.
- **`DIV0`/`DIV0NULL` are not used.** They answer `0` for a zero divisor; mad-dash
  needs `NULL`, so the portable `CASE` guard is emitted instead.

---

## Oracle

From version 11g. No Oracle client is needed.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Banco de dados | `database` | the service name, or the SID |
| Tipo do nome | `options.name_type` | `service` (default) or `sid`. Old databases usually have a SID |
| Schema | `options.schema` | whose tables to read. Blank is the schema of the user itself |
| SSL | `options.ssl_mode`, `ssl_ca`, `ssl_cert` | as in PostgreSQL, except `prefer`: Oracle encrypts on another port (TCPS, often 2484), so the port has to be that one |

### A user that only reads

```sql
CREATE USER mad_dash IDENTIFIED BY "…";
GRANT CREATE SESSION TO mad_dash;
GRANT SELECT ON erp.orders TO mad_dash;     -- one for each table
```

The transaction of every query is read-only, which refuses to change rows. It does not refuse
to create or drop a table, so the statement guard is asked about every statement of a read-only
connection too. The guard also refuses what reaches outside of the database: links (`@other`),
the `UTL_`, `DBMS_` (except `DBMS_LOB`) and `APEX_` packages, `HTTPURITYPE` and the like, and
sequences.

### Known divergences

- **An empty text is null**, because it is for Oracle. A filter for an empty text looks for null.
- **Two columns with the same name** in a SQL widget are refused by Oracle
  (`ORA-00918`), since the limit of rows goes around the statement. Give one of them another name.
- **`DATE` has a time.** It is shown when it is not midnight.
- Names that were created without quotes are in upper case, and are shown so. Give them labels
  in the model.
- Strings written as `q'[…]'` are refused. Write the quote twice.
- The zones of a server are the ones of when it was installed, and an 11g still gives Brazil a
  summer time. So the changes of the clocks go in the query, for the last ten years and the next
  ten. An older moment has the offset of ten years ago, which may be one hour off.
- There is no query plan: Oracle writes it in a table.

---

## Firebird

From version 2.5. Before version 3 there are no window functions, statistics nor booleans. Tables,
groups, filters, pages, comparisons with other periods and running totals work all the same, and a
flag is a number that is 0 or 1. What needs a window is refused with `query.engine_too_old`: the
median and the percentiles, the deviation and the variance, and the sums of a table that a join
repeats.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Caminho ou apelido do banco | `database` | as the **server** sees the file, such as `/data/erp.fdb` or `C:\erp\erp.fdb`, or its alias. The path to another server (`host:path`) is refused |
| Caracteres | `options.charset` | what the texts are in: `UTF8`, `WIN1252` or `ISO8859_1`. Blank asks the database. One that says nothing (`NONE`) has the bytes that the programs of Windows wrote, and is read as `WIN1252` |
| Role | `options.role` | only when the right to read comes from a role |

### A user that only reads

```sql
CREATE USER mad_dash PASSWORD '…';
GRANT SELECT ON TABLE orders TO USER mad_dash;   -- one for each table
```

Every query runs in a read-only transaction, where the server refuses to write, in procedures
too. Generators are out of transactions, so the guard refuses `GEN_ID` and `NEXT VALUE FOR`.

### Known divergences

- **Time zones.** Firebird only knows them since version 4, so mad-dash writes the changes of the
  clocks in the query, for the last ten years and the next ten. An older moment has the offset
  of ten years ago, which may be one hour off where the clocks changed.
- A value in a question has up to 8,191 letters.
- In a database without a character set, looking for a text without minding the case only works for
  letters without an accent.
- A calculated number is a double, with 15 digits: until version 4 its decimals only had 18.
- Names that were created without quotes are in upper case, and are shown so.
- There is no schema and no query plan.

---

## Redshift

It takes the protocol of PostgreSQL, so the connection is the same: host, port (5439), database,
user, password and SSL. Serverless workgroups work with their endpoint.

### Known divergences

- **Numbers with decimals** in a calculation have up to 8 of them, and the median and the
  percentiles come from windows, because `PERCENTILE_CONT` does not go with other totals.
- **`SUPER` columns** are read as JSON.
- Rows are counted by the last `ANALYZE`.
- Keys are the ones that were declared, which Redshift does not check.

---

## Trino

Also for Starburst. It has no tables of its own: a **catalog** is a connection to something else,
and mad-dash reads one catalog. A question may join tables of others, by their complete name.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Catálogo | `database` | |
| Schema | `options.schema` | where the tables are. Blank is `default` |
| Usar HTTPS | `options.secure` | a password is only sent over HTTPS |

Users enter with a name and a password. Certificates, Kerberos and OAuth are not supported.

### A user that only reads

There is no session that only reads. The guard refuses everything that is not a query, functions
written inside of one, and the table functions `query`, `raw_query` and `procedure`, which send a text of
their own to the database behind the catalog. Give the user only the right to read, in the file of
rules of the server:

```json
{ "tables": [{ "user": "mad_dash", "privileges": ["SELECT"] }] }
```

### Known divergences

- **Calculations are in double precision**, because the product of two decimals may have more
  digits than Trino allows.
- A date is never compared with a text. mad-dash writes the type, and a SQL widget has to do it:
  `day > date '2026-01-01'`.
- There are no keys, indexes nor numbers of rows in the list of tables.
- `LIMIT` goes after `OFFSET`.

---

## Athena

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Região da AWS | `options.location` | such as `sa-east-1` |
| Banco de dados | `database` | of the catalog of AWS Glue |
| Workgroup | `options.warehouse` | blank is `primary` |
| Pasta dos resultados no S3 | `options.results` | only when the workgroup has none |
| ID da chave de acesso | `username` | |
| Chave secreta | `password` | it signs each request, and is never sent |

### Costs and rights

Athena charges for the data that each query reads, and mad-dash has no way to say how much one may
read. **Set a limit of data per query in the workgroup.** Give the user of the key the actions
`athena:StartQueryExecution`, `athena:GetQueryExecution`, `athena:GetQueryResults` and
`athena:StopQueryExecution` in that workgroup, the ones that read the tables (`glue:GetDatabase`,
`glue:GetTables`, `glue:GetTable`, `glue:GetPartitions` and `s3:GetObject`, `s3:ListBucket` and
`s3:GetBucketLocation` of the data), and `s3:PutObject` only in the folder of the results.

### Known divergences

- The ones of Trino, below its name.
- A text in a filter or in a parameter has up to 1,022 letters.
- Each question is a job that waits in line, so the smallest one takes about a second.

---

## Databricks

It needs Unity Catalog and a SQL warehouse, which starts when somebody asks and may take minutes
to do so the first time.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Endereço do workspace | `host` | such as `adb-123.4.azuredatabricks.net` |
| ID do SQL warehouse | `options.warehouse` | the end of the HTTP path in its connection details |
| Catálogo | `database` | |
| Schema | `options.schema` | blank is `default` |
| Client ID | `username` | of a service principal. Blank when the token is of a person |
| Token ou segredo | `password` | |

Prefer a service principal with `CAN USE` on the warehouse and only these rights:

```sql
GRANT USE CATALOG ON CATALOG main TO `mad-dash`;
GRANT USE SCHEMA, SELECT ON SCHEMA main.sales TO `mad-dash`;
```

The guard refuses the functions that read files, call other servers or models and show secrets, and
tables that are a path, such as ``delta.`/folder` ``. A schema with the name of a format of files,
such as `delta` or `json`, has to be written with its catalog before it.

The warehouse has to be in UTC, which is how it comes. The test of the connection says so when it is
not.

---

## Spark

mad-dash talks to the Thrift server of Spark, the one that `start-thriftserver.sh` starts. The tests ask version 4.0. It enters
with a name and a password, with TLS or without it. Kerberos and HTTP as its transport are not supported.

### A user that only reads

A query that passes its limit or that nobody waits for is stopped, and Spark notices it between the rows of a table:
one inside of a join of everything with everything goes on until it leaves it.

There is no session that only reads, and the server that comes with Spark lets anybody in who can reach
it, with any password. Leave it in a private network, behind the authentication that you have, and with a
user that only reads the files. The guard refuses what is not a query, and the same functions and paths as in
Databricks. The session does not take a name such as ``csv.`file` `` for a file either.

### Known divergences of Databricks and Spark

- **Calculations are in double precision**, because more than 38 digits are cut.
- A moment is shown in UTC, and a date is not compared with a text: write `day > date '2026-01-01'`.
- There are no keys, indexes nor numbers of rows in the list of tables.
- A list, a map and a structure are read as JSON.

---

## Druid

mad-dash asks the router or the broker, by its SQL over HTTP. The tests ask version 39. A Druid has one
database, so the form does not ask which. What it shows are the datasources; `sys` and
`INFORMATION_SCHEMA` can be read in a SQL widget.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Host, port | `host`, `port` | of the router. Blank is 8888, and 9088 with HTTPS |
| Usar HTTPS | `options.secure` | a password is only sent over HTTPS |
| Usuário, senha | `username`, `password` | of basic authentication. Leave them blank where there are no users |

### A user that only reads

There is no session that only reads. mad-dash only uses the service that answers questions, which has no
way to write, and the guard refuses the functions that read files and addresses from inside a query
(`EXTERN`, `HTTP`, `S3` and the like). Give the user only the `READ` of the datasources.

### Known divergences

- **Only `__time` is a date.** The others are texts or numbers: say how to read them in the model, or
  they have no months nor weeks.
- A flag is a number that is 0 or 1.
- Unique counts are exact, and not the quick guess that Druid makes by itself. So are the median, the
  percentiles and the standard deviation, which are calculated from the rows.
- What needs the rows in an order, such as a list of records or a percentile, is a question inside
  another one, and Druid holds up to 100,000 rows of those (`druid.server.http.maxSubqueryRows`). Filter
  the period, or raise the limit.
- There are no keys nor indexes in the list of tables.

---

## Vertica

The tests ask version 25.3, and nobody has tried an older one yet.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Schema | `options.schema` | where the tables are. Blank is the default of the user, which is often `public` |
| SSL | `options.ssl_mode`, `ssl_ca`, `ssl_cert` | as in PostgreSQL |

Users enter with a name and a password. Kerberos and OAuth are not supported.

### A user that only reads

```sql
CREATE USER mad_dash IDENTIFIED BY '…';
GRANT USAGE ON SCHEMA mart TO mad_dash;
GRANT SELECT ON ALL TABLES IN SCHEMA mart TO mad_dash;
```

The session is set to only read, but the tests saw Vertica take an `INSERT` in one. So the guard is asked
about every statement too, and the transaction is undone. The guard also refuses what administers the
database from inside a query, which in Vertica are functions: `DROP_PARTITIONS`, `EXPORT_OBJECTS`,
`SET_CONFIG_PARAMETER` and the like.

### Known divergences

- The percentiles are calculated with windows, because Vertica only has them as such.
- `ORDER BY` cannot say where the empty values go. mad-dash gives the rows a number in the right order
  and sorts by it, which is more work for a long list.

---

## SAP ASE (Sybase)

Adaptive Server Enterprise. The tests ask version 16.0, and nobody has tried an older one yet. The other databases that were called
Sybase are other products: SQL Anywhere and IQ are not supported.

### Connection fields

| Field | Maps to | Notes |
|---|---|---|
| Criptografar conexão | `options.encrypt` | on by default. ASE listens for TLS on a port of its own, so the port has to be that one |
| Confiar no certificado | `options.trust_server_certificate` | only for a certificate that the server signed by itself |

Without TLS what the database answers crosses the network unprotected. The password is encrypted for
the server when it knows how to, which the ones since version 15 do; an older one gets it as it is.

### A user that only reads

```sql
sp_addlogin mad_dash, '…'
sp_adduser mad_dash
grant select on orders to mad_dash     -- one for each table
```

There is no session that only reads. Every query is in a transaction that is undone, and the guard refuses
whatever is not a query, also when it comes after one without a semicolon, as ASE allows.

### Known divergences

- **There are no windows**: running totals, rankings, percentiles, shares of the total and comparisons with
  the row before are refused with `query.engine_too_old`.
- There is no `WITH`, so a SQL widget cannot read a model by its name.
- **The first rows of a question cannot be read by another one**, as ASE takes no order inside. A
  question that needs it is refused, and says so.
- There is no function for JSON, so a field cannot come from inside of a column.
- There is no query plan.
- An empty text is one space, and a null in a text that is put together counts as nothing.
- Upper and lower case are different in names and, in most servers, in texts too. The filters
  that contain a text look at neither.

---

## MongoDB

MongoDB has no SQL, and mad-dash is made of it. So the documents that a question needs become
rows of a table in the memory of this server, and SQLite answers. The questions, the models, the
rules about rows and the calculations are the same as in any other database.

- Each collection is a table, and each view too. A field inside a document has the names on the way
  to it: `address.city` is `address_city`. What is in a list stays together, as JSON.
- The fields are the ones of 500 documents, the first and the last 250. One that is in none of them
  is not seen.
- The type is the one of the values. When they do not agree, whole numbers and decimals are
  numbers, and anything else is a text. Moments that are all at midnight are days.
- Only the fields of the question are read, and they answer the next questions for a minute. So a
  number can be a minute old even without the cache of the dashboards.

### How much it can read

One question reads up to 200,000 documents of each collection (`MD_MONGODB_MAX_DOCUMENTS`), ten collections, and 256 MB
of documents from all of them. When 1 GB of them is in the memory of the server, of all the questions together, it reads no
more until some of them end. A question that needs more is refused: the sum of a part would be a
wrong number. The conditions of the question are only looked at after the documents are here, so
they do not make it fit. For a larger collection, make a view in MongoDB that keeps the documents
that matter, or adds them up by day, and read that one:

```js
db.createView('orders_by_day', 'orders', [
  { $match: { sold_at: { $gte: ISODate('2026-01-01') } } },
  { $group: { _id: { day: { $dateTrunc: { date: '$sold_at', unit: 'day' } }, store: '$store' }, total: { $sum: '$total' } } },
]);
```

### Connection fields

| Field | What it is |
|---|---|
| Kind of address | one server, or `mongodb+srv`, as in Atlas: the host is then the name of the cluster, without the scheme, and there is no port |
| Database | the one whose collections to read |
| User, password | may be blank where the server has no users |
| Database of the user | where the user was created, `admin` when blank |
| SSL | as in [PostgreSQL](#postgresql-mysql-oracle-and-mongodb-ssl). With `mongodb+srv` the certificate is always checked, unless you choose less |

With one server, only that server is read, even if it is in a replica set. A copy answers when there
is one.

### A user that only reads

```js
use admin
db.createUser({ user: 'mad_dash', pwd: 'a long password', roles: [{ role: 'read', db: 'shop' }] });
```

mad-dash only sends `find`, `listCollections`, `count` and `buildInfo`. The `find` never has a condition, and
nothing that a person writes goes to MongoDB, in no form: the SQL is read by SQLite, here. So there is no
place for `$where` or `$function`, and the commands that write (`insert`, `update`, `delete`, `aggregate` with
`$out` or `$merge`, `mapReduce`) are never sent, whatever the user may do.

### Known divergences

- Two collections whose names only differ in the case of the letters are left out.
- A name with other characters than letters, digits and `_` has a `_` in their place, and a number
  when there are two: `Total` and `total` are `Total` and `total_2`.
- An ObjectId is a text of 24 characters, and a UUID is one too. Other binary values are in
  hexadecimal.
- A Decimal128 with more than 15 digits is rounded, as every number of SQLite.

---

## MotherDuck

It is reached through its [Postgres endpoint](https://motherduck.com/docs/sql-reference/postgres-endpoint),
but the SQL is the one of DuckDB. mad-dash has no DuckDB inside it for this: the queries run at
MotherDuck.

### Connection fields

| Field | What it is |
|---|---|
| Host | the one of your region, such as `pg.us-east-1-aws.motherduck.com`. `SELECT * FROM md_user_info()` says which one it is |
| Database | one of your databases. The others of the account are not attached |
| Token | an access token. Prefer one of a user that only reads |

The connection is always encrypted, and the certificate is always checked.

### Known divergences

- The endpoint takes no settings, so mad-dash cancels a query that takes more than
  `MD_STATEMENT_TIMEOUT_MS` instead of asking the server to.
- Handwritten SQL cannot read a file or an address: neither `read_csv(…)` nor `FROM 's3://…'`.
  Make a table or a view of it in MotherDuck.

---

## Pasting a connection string

The form has a field for the address that a database or a hosting service shows, as
`postgres://ana:secret@db.example.com:5432/shop?sslmode=require`. It fills the other fields and
empties itself. The text is read in the browser: it is not sent to mad-dash, and the password only
goes where a typed one would, to the field of the password.

It knows the addresses of PostgreSQL, Redshift, Vertica, SAP ASE, Druid, MySQL, MariaDB, SQL Server, Oracle, ClickHouse, Trino,
MongoDB (`mongodb://` and `mongodb+srv://`) and MotherDuck, the ones that begin with `jdbc:`, and the
`Server=…;Database=…` of SQL Server. What an address asks that mad-dash does not have is left out.

---

## Which tables are shown, and when the list is read

Each connection may say, in *Tables* on its form:

| Setting | In the API | What it does |
|---|---|---|
| Schema | `options.schema` | PostgreSQL, Redshift and Vertica: the schema that names without one are looked for in. Blank is the default of the user |
| Show only these | `tables.only` | names, one in each line, where `*` is any text, as `sales_*`. In a database with schemas, `finance.*` is all of one |
| Hide these | `tables.except` | the same, for what is left out |
| When to read the list again | `sync` | every so many hours, once a day, once a week, or only when somebody asks. Blank is every 6 hours |

- The filter organizes and does not protect: whoever writes SQL still reads a table that is left out.
  To close one, use the rights of the user in the database, or the
  [rules about rows and columns](access-groups.md).
- A table that is left out does not stop a model that was made with it.
- When only a person asks, nothing reads the tables again by itself: not the scheduler, nor the age
  of the list (`MD_SCHEMA_TTL_HOURS`).

---

## PostgreSQL, MySQL, Oracle and MongoDB: SSL

The **SSL** field of the connection says how much the network between mad-dash and the
database is trusted. The names are the ones of PostgreSQL, in `options.ssl_mode`:

| Mode | Encrypted | Who answers is checked |
|---|---|---|
| `disable` | no | no |
| `prefer` (default) | when the database offers it, without it otherwise | no |
| `require` | always, or the connection fails | no |
| `verify-ca` | always | the certificate was signed by the authority |
| `verify-full` | always | and is for the host of the connection |

Use `verify-full` for a database reached over the internet. The other modes let somebody in
the middle of the way pretend to be the database, and only `disable` and `prefer` let
somebody who listens read the password's exchange and the data.

| Option | Holds |
|---|---|
| `options.ssl_ca` | the certificates (PEM) of the authorities to trust, for the two modes that verify. Blank trusts the ones of the server that runs mad-dash; the managed databases of the cloud usually have a file of their own to download |
| `options.ssl_cert` | the certificate (PEM) of the client, when the database asks for one |
| `credentials` | the private key (PEM) of that certificate, **write-only**: it is stored encrypted, and answers only say whether there is one. A key with a password is refused |

- `require` does not look at the authority even when there is one, unlike the `psql` client:
  what was not asked to be verified is not announced as verified.
- With an SSH tunnel, the name that `verify-full` looks for is still the host of the
  connection, as the tunnel sees it.
- The password and the private key have to be typed again when the connection moves to another
  server, when the mode becomes weaker or when the authority changes. Otherwise whoever may
  edit a connection could send them somewhere they can read them.
- A certificate that MySQL made for itself has no name in it, so it can pass `verify-ca` but
  never `verify-full`.

`POST /api/v1/datasources/test` takes the body of a new connection and tries it without keeping
anything: no data source, no record of the query, no status. It has the guard of the network, the
permission and the limit of tries of the ones that exist, and what the driver says comes back without
the password.

When the connection test fails for one of these, its `reason` says which:
`certificate_untrusted` (another authority signed it, or it has expired), `certificate_host`
(it is for another name), `tls_unsupported` (the database does not offer encryption) and
`tls_failed` for the rest.

---

## The identity of the server in a cloud

A server that runs in AWS, Google Cloud or Azure can enter a database as itself, with a token that
lasts minutes. There is no password to keep, to leak or to change.

| Cloud | Databases | Who the server is |
|---|---|---|
| AWS | PostgreSQL and MySQL in RDS and Aurora | the role of the machine (EC2), of the task (ECS), of the pod (EKS), or the keys in `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` |
| Google Cloud | PostgreSQL and MySQL in Cloud SQL, and BigQuery | the service account of the machine, of the service or of the pod, or the key file of `GOOGLE_APPLICATION_CREDENTIALS` |
| Azure | PostgreSQL, MySQL and Azure SQL | the managed identity of the machine or of the app, or the workload identity of the pod. `AZURE_CLIENT_ID` says which one when there are several |

1. In the cloud, let that identity enter the database: `rds-db:connect` and a user with `rds_iam` in
   RDS, `roles/cloudsql.instanceUser` and a user of the type IAM in Cloud SQL, `roles/bigquery.jobUser`
   and `roles/bigquery.dataViewer` in BigQuery, a user made from the Entra identity in Azure. Give it
   only the right to read.
2. In the server, name the databases in `MD_CLOUD_IDENTITY_HOSTS`, each one with the organization that
   may enter it: `01JD…/shop.abc.eu-west-1.rds.amazonaws.com`. Without it nothing changes.
3. In the connection, an administrator chooses **How it enters**. The user is the one that the
   database knows the identity by, and BigQuery needs the project that pays.

> The identity opens whatever the server may open, and every administrator of the organization can
> use it for the databases that the list gives to it. A database with no organization in the list is
> for an installation that has only one. When a second organization is made, it closes for both,
> with the connections that were there, until the list says whose it is.

So that nobody else gets the token:

- it only goes to the names in the list, and the list is read again at each query;
- the certificate of the server is always checked: *verify-full*, or *verify-ca* with the authority
  of that server in the connection (Cloud SQL has one for each instance). RDS needs the
  [certificates of AWS](https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem) as the
  authority;
- it does not go through an SSH tunnel;
- only administrators choose it, or change the server, the user or the database of a connection
  that has it.

Files of the type `external_account` are not read in `GOOGLE_APPLICATION_CREDENTIALS`.

## Troubleshooting

The **Testar conexão** panel runs DNS → TCP → handshake → trivial query and shows
the real failure, not a generic one. The messages below are the ones that actually
happen.

| Message | What it means |
|---|---|
| `Could not resolve xy12345.snowflakecomputing.com` | wrong account identifier — check it in Snowflake under *Admin → Accounts* |
| `JWT token is invalid` | the account/user pair or the key is wrong: the public half registered on the user does not match the private key stored here |
| `Insufficient privileges to operate on schema` | the role is missing `USAGE` on the warehouse, database or schema, or `SELECT` on the objects |
| `No active warehouse selected` | set the warehouse on the connection, or give the role a default one |
| `… does not exist or not authorized` | Snowflake reports a missing object and a missing grant identically — check the database, schema **and** role |
| `Access Denied: … does not have bigquery.tables.getData` | the service account is missing `roles/bigquery.dataViewer` on the dataset |
| `Not found: Dataset … was not found in location US` | the dataset lives in another region — set **Localização** on the connection |
| `Not found: Project acme-typo` | wrong project id, or the key belongs to another project |
| `query.cost_limit` on a render | the query would scan more than the cap allows; narrow it (a partition filter is usually what is missing) or raise the cap |
| `not a service-account key` | the uploaded JSON is an OAuth client secret, not a service-account key |
| `that is the PUBLIC key` | `rsa_key.pub` was uploaded instead of `rsa_key.p8` |

### Testing against a real warehouse

The connectors' behaviour is pinned by unit and HTTP tests against recorded API
payloads, which need no account. An **opt-in live run** exists for both and skips
itself when the env vars are absent. From `backend/`:

```bash
# BigQuery
MD_TEST_BIGQUERY_CREDENTIALS=/path/to/service-account.json \
MD_TEST_BIGQUERY_DATASET=analytics \
MD_TEST_BIGQUERY_LOCATION=US \
  go test ./engine/sqlgen -run TestARealCloud -v

# Snowflake
MD_TEST_SNOWFLAKE_ACCOUNT=myorg-myaccount \
MD_TEST_SNOWFLAKE_USER=MAD_DASH \
MD_TEST_SNOWFLAKE_KEY=/path/to/rsa_key.p8 \
MD_TEST_SNOWFLAKE_DATABASE=ANALYTICS \
MD_TEST_SNOWFLAKE_WAREHOUSE=BI_WH \
MD_TEST_SNOWFLAKE_ROLE=MAD_DASH_READER \
  go test ./engine/sqlgen -run TestARealCloud -v
```

Both ask for the week of a Sunday with a filter, which no recorded payload can prove. They
read no table. `MD_TEST_BIGQUERY_PROJECT`, `MD_TEST_SNOWFLAKE_SCHEMA` and
`MD_TEST_SNOWFLAKE_PASSPHRASE`, of the key, are optional.
