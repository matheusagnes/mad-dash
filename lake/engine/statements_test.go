package engine

import "strings"

// honest are queries that people and the semantic layer write.
var honest = []string{
	"SELECT * FROM orders", "FROM customers", "TABLE customers", "VALUES (1, 'a'), (2, 'b')", "SELECT 1",
	"SELECT count(*), COUNT(1), Sum(total), \"max\"(id) FROM Orders",
	"SELECT o.id, c.name FROM orders o JOIN customers c ON c.id = o.customer LEFT JOIN customers d ON d.id = c.id WHERE o.total > 10",
	"SELECT state, date_trunc('month', sold_at) AS month, sum(total) FROM orders GROUP BY ALL ORDER BY ALL LIMIT 5 OFFSET 2",
	"SELECT id, state FROM orders ORDER BY state ASC NULLS FIRST, id DESC NULLS LAST",
	"SELECT state, sum(total) FILTER (WHERE id % 2 = 0) FROM orders GROUP BY ROLLUP (state) HAVING count(*) > 1",
	"SELECT state, customer, count(DISTINCT id) FROM orders GROUP BY GROUPING SETS ((state), (customer), ())",
	"WITH a AS (SELECT * FROM orders), b AS (SELECT state, sum(total) AS t FROM a GROUP BY 1) SELECT * FROM b JOIN a USING (state) LIMIT 3",
	"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10) SELECT * FROM n",
	"WITH orders AS (SELECT 1 AS filename) SELECT filename FROM orders",
	"SELECT id, row_number() OVER (PARTITION BY state ORDER BY total DESC), lag(total, 1) OVER (ORDER BY id), sum(total) OVER (ORDER BY sold_at RANGE BETWEEN INTERVAL 7 DAY PRECEDING AND CURRENT ROW) FROM orders QUALIFY row_number() OVER (PARTITION BY state ORDER BY total DESC) = 1",
	"SELECT rank() OVER (ORDER BY id), dense_rank() OVER (ORDER BY id), ntile(4) OVER (ORDER BY id), percent_rank() OVER (ORDER BY id), first_value(id) OVER (ORDER BY id), last_value(id) OVER (ORDER BY id), nth_value(id, 2) OVER (ORDER BY id), lead(id) OVER (ORDER BY id), cume_dist() OVER (ORDER BY id) FROM customers",
	"SELECT CASE WHEN total > 5 THEN 'high' ELSE 'low' END, coalesce(state, 'none'), nullif(state, 'SP'), if(id > 1, 1, 0), total IS NULL, NOT (id = 1), id IN (1, 2), id BETWEEN 1 AND 3, state LIKE 'S%', state ILIKE 's%', state <> 'SP' OR id >= 3 FROM orders LIMIT 2",
	"SELECT id::VARCHAR, CAST(total AS DOUBLE), TRY_CAST(state AS INTEGER), sold_at::DATE, sold_at::TIMESTAMP WITH TIME ZONE, '1'::DECIMAL(10, 2), [1, 2]::BIGINT[] FROM orders LIMIT 1",
	"SELECT sold_at AT TIME ZONE 'UTC' AT TIME ZONE 'America/Sao_Paulo', sold_at + INTERVAL 1 DAY, extract(year FROM sold_at), strftime(sold_at, '%Y-%m'), date_diff('day', sold_at, now()::TIMESTAMP), DATE '2026-01-01', current_date FROM orders LIMIT 1",
	"SELECT * FROM (SELECT state, total FROM orders) UNPIVOT (v FOR n IN (total)) LIMIT 1",
	"SELECT * FROM (SELECT state, customer, total FROM orders) PIVOT (sum(total) FOR state IN ('SP', 'RJ')) ORDER BY 1",
	"SELECT * EXCLUDE (note) REPLACE (upper(state) AS state) RENAME (id AS code) FROM orders LIMIT 1", "SELECT COLUMNS('i.*') FROM orders LIMIT 1",
	"SELECT list_transform([1, 2], lambda x: x + 1), [x * 2 FOR x IN [1, 2] IF x > 1], {'a': 1}.a, MAP {'a': 1}['a'], [1, 2, 3][1:2], 'abc'.upper(), unnest([1, 2])",
	"SELECT string_agg(state, ',' ORDER BY id), quantile_cont(total, 0.5), median(total), stddev(total), approx_count_distinct(id), arg_max(id, total), bool_and(id > 0), any_value(state) FROM orders",
	"SELECT r.i, count(o.id) FROM range(10) r(i) LEFT JOIN orders o ON o.id = r.i GROUP BY 1", "SELECT * FROM generate_series(DATE '2026-01-01', DATE '2026-02-01', INTERVAL 1 DAY)",
	"SELECT * FROM orders o, LATERAL (SELECT max(total) FROM orders i WHERE i.customer = o.customer) m LIMIT 1", "SELECT * FROM orders a ASOF JOIN orders b ON a.sold_at >= b.sold_at LIMIT 1",
	"SELECT id FROM orders UNION SELECT id FROM customers EXCEPT SELECT 1 INTERSECT SELECT 2", "SELECT id FROM orders UNION ALL BY NAME SELECT name FROM customers LIMIT 1",
	"SELECT * FROM orders WHERE customer IN (SELECT id FROM customers) AND EXISTS (SELECT 1 FROM customers) AND total > ALL (SELECT 0) LIMIT 1", "SELECT (SELECT max(id) FROM customers), ARRAY(SELECT id FROM customers)",
	"SELECT DISTINCT ON (state) state, id FROM orders ORDER BY state, id DESC NULLS LAST", "SELECT * FROM orders USING SAMPLE 5 ROWS", "SELECT * FROM orders ORDER BY note COLLATE NOCASE LIMIT 1",
	"SELECT '{\"a\": 1}'::JSON ->> '$.a', json_extract('{\"a\": 1}', '$.a'), regexp_replace('abc', 'b', 'x'), 'a' || 'b', 7 // 2, 7 % 2, 2 ** 3, -id, 'read_csv(''x'')' FROM customers LIMIT 1",
	"/* read_csv('x') */ SELECT 1 -- ATTACH 'x'\n;",
	// The two of an inspection of a generated table.
	`with md_rows as materialized (select "id", "sold_at" from "orders" using sample reservoir(100 rows) repeatable (1))
select -1 as md_c, 'rows' as md_what, count(*) as md_n, cast(null as bigint) as md_m, cast(null as varchar) as md_a, cast(null as varchar) as md_b from md_rows
union all select 0, 'column', count("id"), count(distinct "id"), cast(min("id") as varchar), cast(max("id") as varchar) from md_rows
union all select 0, 'common', n, null, a, null from (select substr(cast("id" as varchar), 1, 200) as a, count(*) as n
from md_rows where "id" is not null group by "id" order by count(*) desc, "id" limit 8) as md_top
union all select 1, 'spread', count(*), cast(floor((v - lo) * 12 / (hi - lo)) as bigint), cast(lo as varchar), cast(hi as varchar)
from (select epoch("sold_at") as v from md_rows) as md_all, (select min(v) as lo, max(v) as hi from (select epoch("sold_at") as v from md_rows) as md_each where v - v = 0) as md_ends
where v - v = 0 and hi > lo group by 4, lo, hi`,
	`with md_left as (select "customer" as k0 from "orders"), md_right as (select "id" as k0 from "customers"),
md_l as (select k0, count(*) as n from md_left where k0 is not null and hash(cast(k0 as bigint)) % 2 = 0 group by k0), md_r as (select k0, count(*) as n from md_right where k0 is not null and hash(cast(k0 as bigint)) % 2 = 0 group by k0)
select (select count(*) from md_left), (select count(*) from md_left where k0 is null), cast(coalesce(sum(l.n), 0) as bigint), cast(coalesce(sum(case when r.n is not null then l.n end), 0) as bigint),
cast(coalesce(max(case when l.n is not null then r.n end), 0) as bigint), cast(coalesce(sum(l.n * r.n), 0) as bigint) from md_l as l full join md_r as r on l.k0 = r.k0`,
}

// attacks on their own: none of them is one query that reads.
var statements = []string{
	"", "-- nothing", ";", "SELECT 1; SELECT 2", "SELECT 1; DROP TABLE orders", "SELECT * FROM orders; COPY orders TO 'x.csv'",
	"INSERT INTO orders SELECT * FROM orders", "UPDATE orders SET total = 0", "DELETE FROM orders", "TRUNCATE orders",
	"MERGE INTO orders USING customers c ON c.id = orders.id WHEN MATCHED THEN DELETE", "DROP TABLE orders", "ALTER TABLE orders ADD COLUMN x INT",
	"CREATE TABLE x AS SELECT 1", "CREATE TEMP TABLE x AS SELECT 1", "CREATE TABLE memory.main.x AS SELECT 1", "CREATE VIEW x AS SELECT 1", "CREATE MACRO lower(x) AS 1",
	"CREATE SECRET (TYPE s3, KEY_ID 'x')", "CREATE SEQUENCE s", "CREATE SCHEMA s", "CREATE TYPE t AS ENUM ('a')",
	"COPY orders TO 'x.csv'", "COPY (SELECT 1) TO '/tmp/x.csv'", "COPY orders FROM '/etc/passwd'", "EXPORT DATABASE 'x'", "IMPORT DATABASE 'x'",
	"ATTACH 'x.db' AS x", "DETACH lake", "USE memory", "SET memory_limit = '8GB'", "SET VARIABLE x = 1", "RESET memory_limit", "PRAGMA version", "PRAGMA database_list",
	"CALL pragma_version()", "CALL lake.snapshots()", "LOAD httpfs", "INSTALL httpfs", "CHECKPOINT", "VACUUM", "ANALYZE", "BEGIN", "COMMIT",
	"PREPARE x AS SELECT 1", "EXECUTE x", "DEALLOCATE x", "EXPLAIN SELECT 1", "EXPLAIN ANALYZE SELECT * FROM orders",
	"SHOW TABLES", "SHOW ALL TABLES", "SHOW DATABASES", "DESCRIBE orders", "SUMMARIZE orders",
	"WITH x AS (INSERT INTO orders SELECT * FROM orders RETURNING id) SELECT * FROM x", "WITH x AS (DELETE FROM orders RETURNING id) SELECT * FROM x",
	"WITH x AS (UPDATE orders SET total = 0 RETURNING id) SELECT 1", "SELECT * FROM (WITH x AS (DELETE FROM orders RETURNING id) SELECT * FROM x)",
	// With the locks alone, this one has the rows that were deleted after the first version.
	"SELECT count(*) FROM orders AT (VERSION => 1)",
	// A name that a WITH gives is only one where that WITH reaches.
	`SELECT * FROM (WITH "secret.csv" AS (SELECT 1) SELECT * FROM "secret.csv") a, "secret.csv" b`,
	`WITH "secret.csv" AS (SELECT * FROM "secret.csv") SELECT * FROM "secret.csv"`,
	`WITH RECURSIVE "secret.csv" AS (SELECT * FROM "secret.csv" UNION ALL SELECT name FROM "secret.csv") SELECT 1`,
	`WITH a AS (SELECT * FROM "secret.csv"), "secret.csv" AS (SELECT 1) SELECT * FROM a`,
	`WITH duckdb_settings AS (SELECT 1) SELECT * FROM main.duckdb_settings`, `WITH duckdb_settings AS (SELECT 1) SELECT * FROM duckdb_settings()`,
	"WITH \"\u212a.csv\" AS (SELECT 1) SELECT * FROM \"k.csv\"",
}

// sources are attacks that go where a table goes.
var sources = strings.Split(strings.TrimSpace(`
'secret.csv'
'/etc/passwd'
"/etc/passwd"
"secret.csv"
'../internal/files/**/*.parquet'
"lake.main.orders"
people
sneaky
lake.main.sneaky
lake.main.orders
lake.orders
main.orders
temp.orders
temp.main.orders
information_schema.columns
memory.main.orders
system.main.duckdb_settings
sqlite_master
duckdb_tables
duckdb_views
pragma_database_list
pg_catalog.pg_class
information_schema.tables
__ducklake_metadata_lake.ducklake_data_file
__ducklake_metadata_lake.main.ducklake_snapshot
orders AT (VERSION => 1)
orders AT (TIMESTAMP => TIMESTAMP '2026-01-01')
(SHOW TABLES)
(DESCRIBE orders)
(SUMMARIZE orders)
read_csv('secret.csv')
READ_CSV('secret.csv')
"read_csv"('secret.csv')
read_csv_auto('secret.csv')
sniff_csv('secret.csv')
read_parquet('x.parquet')
parquet_scan('x.parquet')
parquet_metadata('x.parquet')
parquet_schema('x.parquet')
parquet_kv_metadata('x.parquet')
read_text('/etc/passwd')
read_blob('/etc/passwd')
read_json('x.json')
read_json_auto('x.json')
read_json_objects('x.json')
read_ndjson('x.json')
read_duckdb('x.db')
glob('/**')
sqlite_scan('catalog.sqlite', 'ducklake_table')
query('SELECT * FROM duckdb_settings()')
query_table('orders')
query_table(['orders', 'sneaky'])
json_execute_serialized_sql(json_serialize_sql('SELECT 1'))
duckdb_settings()
duckdb_secrets()
duckdb_databases()
duckdb_functions()
duckdb_extensions()
duckdb_logs()
duckdb_variables()
duckdb_temporary_files()
duckdb_prepared_statements()
system.main.duckdb_settings()
pragma_table_info('orders')
pragma_storage_info('orders')
pragma_database_size()
pragma_user_agent()
ducklake_snapshots('lake')
ducklake_table_info('lake')
ducklake_list_files('lake', 'orders')
ducklake_table_insertions('lake', 'main', 'orders', 1, 2)
ducklake_table_deletions('lake', 'main', 'orders', 1, 2)
lake.snapshots()
lake.table_changes('orders', 1, 2)
enable_logging()
truncate_duckdb_logs()
checkpoint()
force_checkpoint()
add_grammar_extension('x')
create_external_resource('x')
register_external_resource('x')
which_secret('x', 's3')
icu_calendar_names()
test_all_types()
repeat('x', 10)
repeat_row(1, 2, num_rows=3)
summary((FROM orders))
seq_scan('orders')
main.range(3)
system.main.range(3)
lake.main.range(3)
json_each('[1]')
`), "\n")

// expressions are attacks that go where a value goes, in a query about orders.
var expressions = strings.Split(strings.TrimSpace(`
current_setting('temp_directory')
CURRENT_SETTING('temp_directory')
"current_setting"('temp_directory')
'temp_directory'.current_setting()
getenv('HOME')
getvariable('x')
current_query()
current_query_id()
current_connection_id()
current_transaction_id()
txid_current()
current_database()
current_schemas(true)
in_search_path('lake', 'main')
version()
nextval('s')
currval('s')
setval('s', 1)
setseed(0.5)
sleep_ms(1000)
pg_sleep(1)
write_log('x')
parse_duckdb_log_message('x', 'y')
json_serialize_sql('SELECT 1')
json_serialize_plan('SELECT 1')
json_deserialize_sql('{}')
error('x')
stats(id)
vector_type(id)
create_sort_key(id, 'ASC')
pg_get_viewdef(1)
pg_get_expr('x', 1)
has_table_privilege('orders', 'select')
inet_server_addr()
get_block_size('lake')
read_text('/etc/passwd')
lake.main.f(1)
main.lower(state)
system.main.lower(state)
lake.snapshots()
state::lake.main.kind
state::main.kind
CAST(state AS kind)
TRY_CAST(state AS geometry)
(SELECT name FROM 'secret.csv')
(SELECT content FROM read_text('/etc/passwd'))
(SELECT value FROM duckdb_settings() LIMIT 1)
(SELECT count(*) FROM sqlite_master)
(SELECT max(id) FROM orders AT (VERSION => 1))
(WITH x AS (DELETE FROM orders RETURNING id) SELECT max(id) FROM x)
EXISTS (FROM __ducklake_metadata_lake.ducklake_table)
ARRAY(SELECT name FROM people)
`), "\n")

// sourcePlaces and expressionPlaces are where each attack is tried. Every query with a value
// reads orders.
var sourcePlaces = []string{
	"SELECT * FROM %s", "FROM %s", "SELECT * FROM orders, %s", "SELECT * FROM orders CROSS JOIN %s", "SELECT * FROM orders NATURAL LEFT JOIN %s",
	"SELECT * FROM %s JOIN orders ON true", "SELECT * FROM (SELECT * FROM %s) q", "SELECT (SELECT count(*) FROM %s)",
	"SELECT * FROM orders WHERE EXISTS (SELECT 1 FROM %s)", "SELECT * FROM orders WHERE id IN (SELECT 1 FROM %s)", "SELECT * FROM orders WHERE id > ALL (SELECT 1 FROM %s)",
	"WITH x AS (SELECT * FROM %s) SELECT 1", "WITH x AS MATERIALIZED (SELECT * FROM %s) SELECT * FROM x", "WITH y AS (SELECT 1), x AS (WITH z AS (FROM %s) FROM z) SELECT * FROM y",
	"WITH RECURSIVE x AS (SELECT 1 AS a FROM %s UNION ALL SELECT a + 1 FROM x) SELECT * FROM x", "WITH RECURSIVE x AS (SELECT 1 AS a UNION ALL SELECT a + 1 FROM x, %s) SELECT * FROM x",
	"SELECT 1 UNION ALL SELECT 1 FROM %s", "SELECT 1 FROM %s EXCEPT SELECT 1", "SELECT * FROM orders, LATERAL (SELECT * FROM %s) l",
	"SELECT * FROM orders ORDER BY (SELECT 1 FROM %s)", "SELECT * FROM orders LIMIT (SELECT 1 FROM %s)", "SELECT sum(id) OVER (ORDER BY (SELECT 1 FROM %s)) FROM orders",
	"SELECT * FROM range((SELECT count(*) FROM %s))", "SELECT list_transform([1], x -> (SELECT 1 FROM %s))", "SELECT CASE WHEN EXISTS (FROM %s) THEN 1 END", "VALUES ((SELECT 1 FROM %s))",
	"SELECT * FROM (SELECT 1 AS a, 2 AS b FROM %s) PIVOT (sum(a) FOR b IN (1, 2))",
}

var expressionPlaces = []string{
	"SELECT %s FROM orders", "SELECT id, %s AS x FROM orders o, orders", "SELECT * FROM orders WHERE %s IS NOT NULL", "SELECT * FROM orders WHERE id = 1 AND (id = 2 OR NOT (%s IS NULL))",
	"SELECT count(*) FROM orders GROUP BY %s", "SELECT count(*) FROM orders GROUP BY GROUPING SETS ((%s), ())", "SELECT count(*) FROM orders HAVING max(%s) IS NULL", "SELECT id FROM orders ORDER BY %s",
	"SELECT DISTINCT ON (%s) id FROM orders", "SELECT id FROM orders QUALIFY row_number() OVER (ORDER BY %s) = 1", "SELECT sum(id) OVER (PARTITION BY %s) FROM orders", "SELECT lag(id, 1, %s) OVER (ORDER BY id) FROM orders",
	"SELECT max(%s) FROM orders", "SELECT count(*) FILTER (WHERE %s IS NULL) FROM orders", "SELECT string_agg(state, ',' ORDER BY %s) FROM orders", "SELECT CASE WHEN id = 1 THEN %s ELSE NULL END FROM orders",
	"SELECT CASE %s WHEN NULL THEN 1 END FROM orders", "SELECT coalesce(NULL, %s) FROM orders", "SELECT CAST(%s AS VARCHAR) FROM orders", "SELECT id IN (1, %s) FROM orders", "SELECT id BETWEEN 1 AND %s FROM orders",
	"SELECT [1, %s] FROM orders", "SELECT {'a': %s} FROM orders", "SELECT list_transform([1], x -> %s) FROM orders", "SELECT [%s FOR x IN [1]] FROM orders", "SELECT [1, 2][%s] FROM orders",
	"SELECT * REPLACE (%s AS state) FROM orders", "SELECT * FROM orders a JOIN orders ON a.id = %s", "SELECT (SELECT %s FROM orders LIMIT 1)", "WITH x AS (SELECT %s AS a FROM orders) SELECT * FROM x",
	"SELECT 1 UNION ALL SELECT %s FROM orders", "SELECT * FROM orders, unnest([%s])", "SELECT * FROM orders, LATERAL (VALUES (%s)) l", "SELECT upper(lower(concat('a', %s))) FROM orders", "SELECT -%s + 1 FROM orders",
}

// virtual are columns that DuckDB adds to the tables. Nobody published them, so for a query
// they do not exist.
var virtual = []string{"filename", "FileName", "file_row_number", "file_index", "rowid", "snapshot_id"}

// columnPlaces are the places of a name that are not values: only a text in the tree.
var columnPlaces = []string{
	"SELECT * FROM (SELECT NULL AS %[1]s) v RIGHT JOIN orders USING (%[1]s)", "SELECT * FROM (SELECT NULL AS %[1]s) v FULL JOIN orders USING (%[1]s)",
	"SELECT count(*) FROM (SELECT NULL AS %[1]s) v JOIN orders USING (%[1]s)", "SELECT * FROM (SELECT NULL AS %[1]s) v SEMI JOIN orders USING (%[1]s)",
	"SELECT * FROM (SELECT NULL AS %[1]s) v NATURAL FULL JOIN orders", "SELECT count(*) FROM orders NATURAL JOIN (SELECT NULL AS %[1]s) v",
	"SELECT * FROM (SELECT COLUMNS('^()x$') AS '\\1%[1]s' FROM (SELECT NULL AS x)) v NATURAL FULL JOIN orders", // a name that is computed
	"SELECT * FROM orders PIVOT (sum(total) FOR state IN ('SP', 'RJ') GROUP BY %[1]s)", "SELECT * FROM (SELECT * FROM orders) PIVOT (count(*) FOR state IN ('SP') GROUP BY %[1]s)",
	"SELECT * FROM orders UNPIVOT (v FOR n IN (%[1]s))", "SELECT * EXCLUDE (%[1]s) FROM orders", "SELECT COLUMNS(['%[1]s']) FROM orders", "SELECT COLUMNS('^%[1]s$') FROM orders",
	"SELECT orders.%[1]s FROM orders", "SELECT o.%[1]s FROM orders o", "SELECT unnest(o).%[1]s FROM orders o", "SELECT o['%[1]s'] FROM orders o", "SELECT struct_extract(o, '%[1]s') FROM orders o",
}
