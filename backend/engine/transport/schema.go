package transport

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"app/engine/meaning"
	"app/engine/model"
)

type Schema struct {
	Engine string  `json:"engine"`
	Tables []Table `json:"tables"`
}

type Table struct {
	Name string `json:"name"`
	Type string `json:"type"` // table or view
	// RowCount is an estimate of the database for large tables, and nil for views.
	RowCount *int64  `json:"rowCount"`
	Columns  []Field `json:"columns"`
	Indexes  []Index `json:"indexes"`
	// Merges is for a table of ClickHouse that has the old versions of a row for a while.
	Merges bool `json:"merges,omitzero"`
}

type Field struct {
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	IsPrimary  bool       `json:"isPrimary"`
	IsForeign  bool       `json:"isForeign"`
	AllowNull  bool       `json:"allowNull"`
	References *Reference `json:"references"`
	// ReadAs is what the values of a text are, in SQLite.
	ReadAs *model.ReadAs `json:"readAs,omitzero"`
}

type Reference struct {
	Table  string `json:"table"`
	Column string `json:"column"`
}

type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

// catalog holds the questions about everything a source has, one for each kind of thing:
// asking table by table takes minutes in a database with thousands of them.
type catalog struct {
	tables  string // name, whether it is a view, rows by estimate or null, and whether it Merges
	columns string // table, name, type, whether it takes null
	primary string // table, column
	foreign string // table, column, other table, other column
	indexes string // table, name, whether it is unique, column
	quote   [2]string

	// rows has table and number, where the list of tables cannot say it.
	rows string
	// counted: the database keeps the number of rows, and counting them again is slow or
	// charged. The types of these are written in more than one case.
	counted bool
}

var catalogs = map[string]catalog{
	Postgres: {
		tables: `SELECT c.relname, c.relkind IN ('v', 'm'), CASE WHEN c.relkind = 'r' AND c.reltuples >= 0 THEN c.reltuples::int8 END
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND has_any_column_privilege(c.oid, 'SELECT')
			ORDER BY c.relname`,
		columns: `SELECT c.relname, a.attname, CASE
				WHEN t.typcategory = 'A' THEN 'ARRAY'
				WHEN a.atttypid = 'numeric'::regtype THEN format_type(a.atttypid, a.atttypmod)
				WHEN t.typbasetype = 'numeric'::regtype THEN format_type(t.typbasetype, t.typtypmod)
				WHEN t.typtype = 'd' THEN format_type(t.typbasetype, NULL)
				WHEN tn.nspname = 'pg_catalog' THEN format_type(a.atttypid, NULL)
				ELSE 'USER-DEFINED' END, NOT a.attnotnull
			FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_type t ON t.oid = a.atttypid JOIN pg_namespace tn ON tn.oid = t.typnamespace
			WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND a.attnum > 0 AND NOT a.attisdropped
			ORDER BY c.relname, a.attnum`,
		primary: `SELECT c.relname, a.attname
			FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = ANY (i.indkey)
			WHERE n.nspname = current_schema() AND i.indisprimary`,
		foreign: `SELECT c.relname, a.attname, o.relname, oa.attname
			FROM pg_constraint f JOIN pg_class c ON c.oid = f.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_class o ON o.oid = f.confrelid
			CROSS JOIN LATERAL unnest(f.conkey, f.confkey) AS k (mine, other)
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.mine
			JOIN pg_attribute oa ON oa.attrelid = o.oid AND oa.attnum = k.other
			WHERE n.nspname = current_schema() AND f.contype = 'f'
			ORDER BY f.conname`,
		indexes: `SELECT c.relname, x.relname, i.indisunique, a.attname
			FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid JOIN pg_class x ON x.oid = i.indexrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			CROSS JOIN LATERAL unnest(i.indkey::int2[]) WITH ORDINALITY AS k (number, position)
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.number
			WHERE n.nspname = current_schema()
			ORDER BY x.relname, k.position`,
		quote: [2]string{`"`, `"`},
	},
	// Its catalog is the one of an old PostgreSQL, and svv_ has the views that are not bound to
	// their tables too.
	Redshift: {
		tables: `SELECT t.table_name, t.table_type = 'VIEW', CASE WHEN c.reltuples >= 0 THEN c.reltuples::int8 END
			FROM svv_tables t LEFT JOIN (
				SELECT r.relname, r.reltuples FROM pg_class r JOIN pg_namespace n ON n.oid = r.relnamespace
				WHERE n.nspname = current_schema() AND r.relkind = 'r'
			) c ON c.relname = t.table_name
			WHERE t.table_schema = current_schema() ORDER BY t.table_name`,
		columns: `SELECT table_name, column_name, data_type, is_nullable = 'YES'
			FROM svv_columns WHERE table_schema = current_schema() ORDER BY table_name, ordinal_position`,
		primary: `SELECT k.table_name, k.column_name
			FROM information_schema.table_constraints c JOIN information_schema.key_column_usage k
				ON k.constraint_schema = c.constraint_schema AND k.constraint_name = c.constraint_name AND k.table_name = c.table_name
			WHERE c.table_schema = current_schema() AND c.constraint_type = 'PRIMARY KEY'`,
		foreign: `SELECT c.relname, a.attname, o.relname, oa.attname
			FROM pg_constraint f JOIN pg_class c ON c.oid = f.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_class o ON o.oid = f.confrelid
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = f.conkey[1]
			JOIN pg_attribute oa ON oa.attrelid = o.oid AND oa.attnum = f.confkey[1]
			WHERE n.nspname = current_schema() AND f.contype = 'f' AND array_upper(f.conkey, 1) = 1
			ORDER BY f.conname`,
		quote: [2]string{`"`, `"`},
	},
	// The names of DuckDB, that also has the ones of the other databases of the account.
	MotherDuck: {
		tables: `SELECT table_name, table_type = 'VIEW', NULL FROM information_schema.tables
			WHERE table_catalog = current_database() AND table_schema = current_schema() ORDER BY table_name`,
		columns: `SELECT table_name, column_name, data_type, is_nullable = 'YES' FROM information_schema.columns
			WHERE table_catalog = current_database() AND table_schema = current_schema() ORDER BY table_name, ordinal_position`,
		primary: `SELECT table_name, unnest(constraint_column_names) FROM duckdb_constraints()
			WHERE database_name = current_database() AND schema_name = current_schema() AND constraint_type = 'PRIMARY KEY'`,
		foreign: `SELECT table_name, unnest(constraint_column_names), referenced_table, unnest(referenced_column_names) FROM duckdb_constraints()
			WHERE database_name = current_database() AND schema_name = current_schema() AND constraint_type = 'FOREIGN KEY'`,
		rows: `SELECT table_name, estimated_size FROM duckdb_tables()
			WHERE database_name = current_database() AND schema_name = current_schema()`,
		quote:   [2]string{`"`, `"`},
		counted: true,
	},
	MySQL: {
		tables: `SELECT table_name, table_type LIKE '%VIEW%', table_rows
			FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY table_name`,
		columns: `SELECT table_name, column_name, column_type, is_nullable = 'YES'
			FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position`,
		primary: `SELECT table_name, column_name
			FROM information_schema.columns WHERE table_schema = DATABASE() AND column_key = 'PRI'`,
		foreign: `SELECT table_name, column_name, referenced_table_name, referenced_column_name
			FROM information_schema.key_column_usage
			WHERE table_schema = DATABASE() AND referenced_table_name IS NOT NULL ORDER BY constraint_name, ordinal_position`,
		indexes: `SELECT table_name, index_name, non_unique = 0, column_name
			FROM information_schema.statistics
			WHERE table_schema = DATABASE() AND column_name IS NOT NULL ORDER BY table_name, index_name, seq_in_index`,
		quote: [2]string{"`", "`"},
	},
	SQLite: {
		tables: `SELECT name, type = 'view', NULL FROM sqlite_master
			WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`,
		columns: `SELECT m.name, c.name, c.type, c."notnull" = 0
			FROM sqlite_master m JOIN pragma_table_xinfo(m.name) c
			WHERE m.type IN ('table', 'view') AND c.hidden <> 1 ORDER BY m.name, c.cid`,
		primary: `SELECT m.name, c.name
			FROM sqlite_master m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND c.pk > 0`,
		foreign: `SELECT m.name, f."from", f."table", coalesce(f."to", 'id')
			FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f WHERE m.type = 'table' ORDER BY m.name, f.id DESC, f.seq`,
		indexes: `SELECT m.name, i.name, i."unique", c.name
			FROM sqlite_master m JOIN pragma_index_list(m.name) i JOIN pragma_index_info(i.name) c
			WHERE m.type = 'table' AND c.name IS NOT NULL ORDER BY m.name, i.seq, c.seqno`,
		quote: [2]string{`"`, `"`},
	},
	SQLServer: {
		tables: `SELECT o.name, CASE o.type WHEN 'V' THEN 1 ELSE 0 END,
				(SELECT SUM(p.rows) FROM sys.partitions p WHERE p.object_id = o.object_id AND p.index_id IN (0, 1))
			FROM sys.objects o WHERE o.schema_id = SCHEMA_ID() AND o.type IN ('U', 'V') AND o.is_ms_shipped = 0 ORDER BY o.name`,
		// A text with other letters than the ones of the database says so: they get lost in a parameter.
		columns: `SELECT table_name, column_name, data_type + CASE
				WHEN data_type IN ('decimal', 'numeric') THEN CONCAT('(', numeric_precision, ',', numeric_scale, ')')
				WHEN data_type IN ('datetime2', 'datetimeoffset', 'time') THEN CONCAT('(', datetime_precision, ')')
				WHEN data_type IN ('char', 'varchar') AND COLLATIONPROPERTY(collation_name, 'CodePage')
					<> COLLATIONPROPERTY(CAST(DATABASEPROPERTYEX(DB_NAME(), 'Collation') AS nvarchar(128)), 'CodePage') THEN ' collate ' + collation_name
				ELSE '' END, CASE is_nullable WHEN 'YES' THEN 1 ELSE 0 END
			FROM information_schema.columns WHERE table_schema = SCHEMA_NAME() ORDER BY table_name, ordinal_position`,
		primary: `SELECT t.name, c.name
			FROM sys.indexes i JOIN sys.tables t ON t.object_id = i.object_id
			JOIN sys.index_columns k ON k.object_id = i.object_id AND k.index_id = i.index_id
			JOIN sys.columns c ON c.object_id = k.object_id AND c.column_id = k.column_id
			WHERE t.schema_id = SCHEMA_ID() AND i.is_primary_key = 1`,
		foreign: `SELECT t.name, c.name, o.name, oc.name
			FROM sys.foreign_key_columns k JOIN sys.tables t ON t.object_id = k.parent_object_id
			JOIN sys.columns c ON c.object_id = k.parent_object_id AND c.column_id = k.parent_column_id
			JOIN sys.tables o ON o.object_id = k.referenced_object_id
			JOIN sys.columns oc ON oc.object_id = k.referenced_object_id AND oc.column_id = k.referenced_column_id
			WHERE t.schema_id = SCHEMA_ID() ORDER BY k.constraint_object_id, k.constraint_column_id`,
		indexes: `SELECT t.name, i.name, i.is_unique, c.name
			FROM sys.indexes i JOIN sys.tables t ON t.object_id = i.object_id
			JOIN sys.index_columns k ON k.object_id = i.object_id AND k.index_id = i.index_id
			JOIN sys.columns c ON c.object_id = k.object_id AND c.column_id = k.column_id
			WHERE t.schema_id = SCHEMA_ID() AND i.name IS NOT NULL AND k.is_included_column = 0
			ORDER BY i.name, k.key_ordinal`,
		quote: [2]string{"[", "]"},
	},
	// Names that nobody wrote in quotes are in upper case in these two, and are shown so.
	Oracle: {
		tables: `SELECT o.object_name, CASE o.object_type WHEN 'TABLE' THEN 0 ELSE 1 END, t.num_rows
			FROM all_objects o LEFT JOIN all_tables t ON t.owner = o.owner AND t.table_name = o.object_name
			WHERE o.owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') AND o.object_type IN ('TABLE', 'VIEW', 'MATERIALIZED VIEW')
				AND o.object_name NOT LIKE 'BIN$%'
				AND NOT (o.object_type = 'TABLE' AND EXISTS (SELECT 1 FROM all_mviews m WHERE m.owner = o.owner AND m.mview_name = o.object_name))
			ORDER BY o.object_name`,
		columns: `SELECT table_name, column_name, data_type, CASE nullable WHEN 'Y' THEN 1 ELSE 0 END
			FROM all_tab_columns WHERE owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') ORDER BY table_name, column_id`,
		primary: `SELECT c.table_name, c.column_name
			FROM all_constraints k JOIN all_cons_columns c ON c.owner = k.owner AND c.constraint_name = k.constraint_name
			WHERE k.owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') AND k.constraint_type = 'P'`,
		foreign: `SELECT c.table_name, c.column_name, o.table_name, o.column_name
			FROM all_constraints k JOIN all_cons_columns c ON c.owner = k.owner AND c.constraint_name = k.constraint_name
			JOIN all_cons_columns o ON o.owner = k.r_owner AND o.constraint_name = k.r_constraint_name AND o.position = c.position
			WHERE k.owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') AND k.constraint_type = 'R'
			ORDER BY k.constraint_name, c.position`,
		indexes: `SELECT i.table_name, i.index_name, CASE i.uniqueness WHEN 'UNIQUE' THEN 1 ELSE 0 END, c.column_name
			FROM all_indexes i JOIN all_ind_columns c ON c.index_owner = i.owner AND c.index_name = i.index_name
			WHERE i.table_owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')
			ORDER BY i.table_name, i.index_name, c.column_position`,
		quote: [2]string{`"`, `"`},
	},
	Firebird: {
		tables: `SELECT TRIM(rdb$relation_name), CASE WHEN rdb$view_blr IS NULL THEN 0 ELSE 1 END, NULL
			FROM rdb$relations WHERE COALESCE(rdb$system_flag, 0) = 0 ORDER BY 1`,
		// 14 is CHAR, 37 VARCHAR, 261 BLOB, and the numbers with decimals are integers inside.
		columns: `SELECT TRIM(r.rdb$relation_name), TRIM(r.rdb$field_name), CASE
				WHEN f.rdb$field_type IN (7, 8, 16, 26) AND f.rdb$field_scale < 0 THEN 'NUMERIC'
				ELSE CASE f.rdb$field_type WHEN 7 THEN 'SMALLINT' WHEN 8 THEN 'INTEGER' WHEN 10 THEN 'FLOAT' WHEN 12 THEN 'DATE'
					WHEN 13 THEN 'TIME' WHEN 14 THEN 'CHAR' WHEN 16 THEN 'BIGINT' WHEN 23 THEN 'BOOLEAN' WHEN 24 THEN 'DECFLOAT'
					WHEN 25 THEN 'DECFLOAT' WHEN 26 THEN 'INT128' WHEN 27 THEN 'DOUBLE PRECISION' WHEN 28 THEN 'TIME WITH TIME ZONE'
					WHEN 29 THEN 'TIMESTAMP WITH TIME ZONE' WHEN 35 THEN 'TIMESTAMP' WHEN 37 THEN 'VARCHAR'
					WHEN 261 THEN CASE f.rdb$field_sub_type WHEN 1 THEN 'BLOB SUB_TYPE TEXT' ELSE 'BLOB' END ELSE 'OTHER' END END,
				CASE WHEN COALESCE(r.rdb$null_flag, f.rdb$null_flag, 0) = 1 THEN 0 ELSE 1 END
			FROM rdb$relation_fields r JOIN rdb$fields f ON f.rdb$field_name = r.rdb$field_source
			WHERE COALESCE(r.rdb$system_flag, 0) = 0 ORDER BY r.rdb$relation_name, r.rdb$field_position`,
		primary: `SELECT TRIM(c.rdb$relation_name), TRIM(s.rdb$field_name)
			FROM rdb$relation_constraints c JOIN rdb$index_segments s ON s.rdb$index_name = c.rdb$index_name
			WHERE c.rdb$constraint_type = 'PRIMARY KEY'`,
		foreign: `SELECT TRIM(c.rdb$relation_name), TRIM(s.rdb$field_name), TRIM(o.rdb$relation_name), TRIM(os.rdb$field_name)
			FROM rdb$relation_constraints c JOIN rdb$ref_constraints r ON r.rdb$constraint_name = c.rdb$constraint_name
			JOIN rdb$relation_constraints o ON o.rdb$constraint_name = r.rdb$const_name_uq
			JOIN rdb$index_segments s ON s.rdb$index_name = c.rdb$index_name
			JOIN rdb$index_segments os ON os.rdb$index_name = o.rdb$index_name AND os.rdb$field_position = s.rdb$field_position
			WHERE c.rdb$constraint_type = 'FOREIGN KEY' ORDER BY c.rdb$constraint_name, s.rdb$field_position`,
		indexes: `SELECT TRIM(i.rdb$relation_name), TRIM(i.rdb$index_name), CASE i.rdb$unique_flag WHEN 1 THEN 1 ELSE 0 END, TRIM(s.rdb$field_name)
			FROM rdb$indices i JOIN rdb$index_segments s ON s.rdb$index_name = i.rdb$index_name
			WHERE COALESCE(i.rdb$system_flag, 0) = 0 ORDER BY i.rdb$relation_name, i.rdb$index_name, s.rdb$field_position`,
		quote: [2]string{`"`, `"`},
	},
	// The rows of a table are in more than one projection, and the ones with all of them have the most.
	// It only takes current_schema() where something is selected.
	Vertica: {
		tables: `SELECT table_name, false, NULL FROM tables WHERE table_schema = (SELECT current_schema()) AND NOT is_system_table
			UNION ALL SELECT table_name, true, NULL FROM views WHERE table_schema = (SELECT current_schema()) ORDER BY 1`,
		columns: `SELECT table_name, column_name, data_type, is_nullable, ordinal_position FROM columns WHERE table_schema = (SELECT current_schema())
			UNION ALL SELECT table_name, column_name, data_type, true, ordinal_position FROM view_columns WHERE table_schema = (SELECT current_schema())
			ORDER BY 1, 5`,
		primary: `SELECT table_name, column_name FROM primary_keys WHERE table_schema = (SELECT current_schema())`,
		foreign: `SELECT table_name, column_name, reference_table_name, reference_column_name FROM foreign_keys
			WHERE table_schema = (SELECT current_schema()) ORDER BY constraint_name, ordinal_position`,
		quote: [2]string{`"`, `"`},
	},
	// Its catalog is the one that SQL Server had: a name without an owner is of the user, or else of dbo.
	Sybase: {
		tables: `SELECT o.name, CASE o.type WHEN 'V' THEN 1 ELSE 0 END, CASE o.type WHEN 'U' THEN row_count(db_id(), o.id) END
			FROM sysobjects o WHERE o.type IN ('U', 'V') AND o.uid IN (1, user_id()) AND o.name NOT IN ('sysquerymetrics', 'sysquerymetrics_sync')
			ORDER BY o.name`,
		columns: `SELECT o.name, c.name, t.name, CASE WHEN c.status & 8 = 8 THEN 1 ELSE 0 END
			FROM sysobjects o JOIN syscolumns c ON c.id = o.id JOIN systypes t ON t.usertype = c.usertype
			WHERE o.type IN ('U', 'V') AND o.uid IN (1, user_id()) ORDER BY o.name, c.colid`,
		// 2048 is the index of a primary key.
		primary: `SELECT o.name, c.name
			FROM sysobjects o JOIN sysindexes i ON i.id = o.id JOIN syscolumns c ON c.id = o.id
			WHERE o.type = 'U' AND o.uid IN (1, user_id()) AND i.status & 2048 = 2048 AND c.name IN (` + sybaseKeys("index_col(o.name, i.indid, {})", 16) + `)`,
		foreign: `SELECT object_name(r.tableid), CASE n.k ` + sybaseCases("fokey", "r.tableid") + ` END, object_name(r.reftabid), CASE n.k ` + sybaseCases("refkey", "r.reftabid") + ` END
			FROM sysreferences r JOIN (` + sybasePlaces(16) + `) n ON n.k <= r.keycnt
			WHERE r.reftabid <> 0 AND r.pmrydbname IS NULL ORDER BY r.constrid, n.k`,
		// The name of a table comes among the ones of its indexes, and 2 in the status says that one is unique.
		indexes: `SELECT o.name, i.name, CASE WHEN i.status & 2 = 2 THEN 1 ELSE 0 END, index_col(o.name, i.indid, n.k)
			FROM sysobjects o JOIN sysindexes i ON i.id = o.id JOIN (` + sybasePlaces(16) + `) n ON n.k <= i.keycnt
			WHERE o.type = 'U' AND o.uid IN (1, user_id()) AND i.indid BETWEEN 1 AND 254 AND index_col(o.name, i.indid, n.k) IS NOT NULL
			ORDER BY i.name, n.k`,
		quote: [2]string{"[", "]"},
	},
	// These have no keys that they enforce, nor indexes.
	Druid: {
		tables: `SELECT TABLE_NAME, CASE WHEN TABLE_TYPE = 'VIEW' THEN 1 ELSE 0 END, NULL
			FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = 'druid' ORDER BY TABLE_NAME`,
		columns: `SELECT TABLE_NAME, COLUMN_NAME, DATA_TYPE, CASE WHEN IS_NULLABLE = 'YES' THEN 1 ELSE 0 END
			FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = 'druid' ORDER BY TABLE_NAME, ORDINAL_POSITION`,
		rows:    `SELECT datasource, SUM(num_rows) FROM sys.segments WHERE is_active = 1 GROUP BY datasource`,
		counted: true,
	},
	ClickHouse: {
		tables: `SELECT name, engine LIKE '%View%', total_rows, match(engine, 'Replacing|Collapsing|Summing|Aggregating|Coalescing')
			FROM system.tables WHERE database = currentDatabase() ORDER BY name`,
		columns: `SELECT table, name, type, type LIKE '%Nullable(%'
			FROM system.columns WHERE database = currentDatabase() ORDER BY table, position`,
		primary: `SELECT table, name
			FROM system.columns WHERE database = currentDatabase() AND is_in_primary_key`,
		// What the rows are sorted by, up to the first thing that is not a column.
		indexes: `SELECT name, 'ORDER BY', 0, arrayJoin(if(ends = 0, parts, arraySlice(parts, 1, ends - 1)))
			FROM (SELECT name, splitByString(', ', sorting_key) AS parts, arrayFirstIndex(part -> NOT match(part, '^[A-Za-z_][A-Za-z0-9_]*$'), parts) AS ends
				FROM system.tables WHERE database = currentDatabase()) ORDER BY name`,
		counted: true,
	},
	BigQuery: {
		tables: "SELECT table_name, table_type LIKE '%VIEW%', NULL FROM {dataset}.INFORMATION_SCHEMA.TABLES ORDER BY table_name",
		columns: `SELECT table_name, column_name, data_type, is_nullable = 'YES'
			FROM {dataset}.INFORMATION_SCHEMA.COLUMNS ORDER BY table_name, ordinal_position`,
		rows: `SELECT table_name, total_rows
			FROM {region}.INFORMATION_SCHEMA.TABLE_STORAGE WHERE table_schema = {name}`,
		counted: true,
	},
	Trino: {
		tables: `SELECT table_name, table_type = 'VIEW', NULL
			FROM information_schema.tables WHERE table_schema = {name} ORDER BY table_name`,
		columns: `SELECT table_name, column_name, upper(data_type), is_nullable = 'YES'
			FROM information_schema.columns WHERE table_schema = {name} ORDER BY table_name, ordinal_position`,
		counted: true,
	},
	Athena: {
		tables: `SELECT table_name, table_type = 'VIEW', NULL
			FROM information_schema.tables WHERE table_schema = {name} ORDER BY table_name`,
		columns: `SELECT table_name, column_name, upper(data_type), is_nullable = 'YES'
			FROM information_schema.columns WHERE table_schema = {name} ORDER BY table_name, ordinal_position`,
		counted: true,
	},
	Databricks: {
		tables: `SELECT table_name, table_type LIKE '%VIEW%', NULL
			FROM information_schema.tables WHERE table_schema = {name} ORDER BY table_name`,
		columns: `SELECT table_name, column_name, upper(full_data_type), is_nullable = 'YES'
			FROM information_schema.columns WHERE table_schema = {name} ORDER BY table_name, ordinal_position`,
		counted: true,
	},
	Spark: {counted: true}, // it is asked in another way
	Snowflake: {
		tables: `SELECT table_name, table_type LIKE '%VIEW%', row_count
			FROM {database}.INFORMATION_SCHEMA.TABLES WHERE table_schema = {name} ORDER BY table_name`,
		columns: `SELECT table_name, column_name, CASE data_type WHEN 'NUMBER' THEN 'NUMBER(' || numeric_precision || ',' || numeric_scale || ')' ELSE data_type END, is_nullable = 'YES'
			FROM {database}.INFORMATION_SCHEMA.COLUMNS WHERE table_schema = {name} ORDER BY table_name, ordinal_position`,
		counted: true,
	},
}

// The catalog of Sybase has the keys in one row, each in a column of its own.
func sybaseKeys(template string, keys int) string {
	places := make([]string, keys)
	for i := range places {
		places[i] = strings.ReplaceAll(template, "{}", strconv.Itoa(i+1))
	}

	return strings.Join(places, ", ")
}

func sybasePlaces(keys int) string {
	return "SELECT 1 AS k" + strings.ReplaceAll(sybaseKeys(" UNION ALL SELECT {}", keys), ", ", "")[len(" UNION ALL SELECT 1"):]
}

func sybaseCases(column, table string) string {
	cases := strings.ReplaceAll(sybaseKeys("WHEN {} THEN col_name("+table+"; "+column+"{})", 16), ", ", " ")

	return strings.ReplaceAll(cases, ";", ",")
}

// catalog has the questions with the names of the source in them.
func (p *Pools) catalog(ctx context.Context, source Source) (questions catalog, err error) {
	questions, ok := catalogs[source.Engine]
	if !ok {
		return questions, fmt.Errorf("transport: %q is not a known engine", source.Engine)
	}
	names := []string{}
	err = p.use(ctx, source, func(open *pool) error {
		switch engine := open.engine.(type) {
		case *bigQuery:
			// These are only letters, digits, and - _ . and :
			names = []string{
				"{dataset}", "`" + engine.source.Project + "`.`" + source.Database + "`",
				"{region}", "`" + engine.source.Project + "`.`region-" + strings.ToLower(source.Location) + "`",
				"{name}", "'" + source.Database + "'",
			}
			if source.Location == "" {
				questions.rows = ""
			}
		case *trino:
			names = []string{"{name}", trinoText(source.trinoSchema())}
		case *athena:
			names = []string{"{name}", trinoText(strings.ToLower(source.Database))}
		case *databricks:
			names = []string{"{name}", sparkText(source.databricksSchema())}
		case *snowflake:
			names = []string{
				"{database}", `"` + strings.ReplaceAll(engine.context["database"], `"`, `""`) + `"`,
				"{name}", "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(engine.context["schema"]) + "'",
			}
		}

		return nil
	})
	fill := strings.NewReplacer(names...)
	questions.tables, questions.columns, questions.rows = fill.Replace(questions.tables), fill.Replace(questions.columns), fill.Replace(questions.rows)

	return questions, err
}

// countUpTo is where counting the rows one by one gives way to the estimate.
const countUpTo = 1_000_000

// Schema describes the tables and views of the source's own schema. Rows are only counted
// when asked.
func (p *Pools) Schema(ctx context.Context, source Source, counts bool) (*Schema, error) {
	if source.Engine == MongoDB { // it has no catalog
		var schema *Schema
		err := p.use(ctx, source, func(open *pool) (err error) {
			schema, err = open.engine.(*mongoDB).schema(ctx, counts)

			return err
		})

		return schema, err
	}
	questions, err := p.catalog(ctx, source)
	if err != nil {
		return nil, err
	}
	tables, columns, err := p.names(ctx, source, questions)
	if err != nil {
		return nil, err
	}

	schema := &Schema{Engine: source.Engine, Tables: make([]Table, len(tables.Rows))}
	named := map[string]*Table{}
	estimates := make([]*int64, len(tables.Rows))
	for i, row := range tables.Rows {
		table := &schema.Tables[i]
		*table = Table{Name: name(row[0]), Type: "table", Columns: []Field{}, Indexes: []Index{}}
		if yes(row[1]) {
			table.Type = "view"
		}
		if rows, ok := row[2].(int64); ok {
			estimates[i] = &rows
		}
		table.Merges = len(row) > 3 && yes(row[3])
		named[table.Name] = table
	}
	for _, row := range columns.Rows {
		if table := named[name(row[0])]; table != nil {
			kind := cmp.Or(name(row[2]), "TEXT")
			if !questions.counted {
				kind = strings.ToUpper(kind)
			}
			table.Columns = append(table.Columns, Field{Name: name(row[1]), Type: kind, AllowNull: yes(row[3])})
		}
	}
	if err := p.describeKeys(ctx, source, questions, named); err != nil {
		return nil, err
	}
	if counts {
		p.count(ctx, source, questions, schema.Tables, estimates)
	}
	if source.Engine == SQLite {
		p.findDates(ctx, source, questions, schema.Tables)
	}

	return schema, ctx.Err()
}

// findDates looks at the first rows of the tables, because SQLite has no type for dates and keeps them
// as texts. A view is left out: it may read all of its tables before its first row.
func (p *Pools) findDates(ctx context.Context, source Source, questions catalog, tables []Table) {
	const rows = "1000"

	for _, table := range tables {
		var texts []*Field
		var pieces []string
		for i := range table.Columns {
			if column := &table.Columns[i]; table.Type != "view" && meaning.Type(column.Type) == model.String {
				texts = append(texts, column)
				// Longer than any date, and not the whole of a document.
				pieces = append(pieces, "substr("+questions.identifier(column.Name)+", 1, 40)")
			}
		}
		if texts == nil {
			continue
		}
		result, err := p.Run(ctx, source, "SELECT "+strings.Join(pieces, ", ")+" FROM "+questions.identifier(table.Name)+" LIMIT "+rows)
		if err != nil { // they stay texts
			continue
		}
		values := make([]any, len(result.Rows))
		for i, column := range texts {
			for j, row := range result.Rows {
				values[j] = row[i]
			}
			column.ReadAs = meaning.Written(values)
		}
	}
}

// names are the tables and their columns, in the order of the questions of a catalog.
func (p *Pools) names(ctx context.Context, source Source, questions catalog) (tables, columns *Result, err error) {
	if source.Engine == Spark {
		err = p.use(ctx, source, func(open *pool) (err error) {
			tables, columns, err = open.engine.(*spark).names(ctx, source)

			return err
		})

		return tables, columns, err
	}
	if tables, err = p.run(ctx, source, questions.tables, nil, 0); err == nil {
		columns, err = p.run(ctx, source, questions.columns, nil, 0)
	}

	return tables, columns, err
}

// describeKeys leaves out what the user of the source is not allowed to ask: the tables
// are useful without it.
func (p *Pools) describeKeys(ctx context.Context, source Source, questions catalog, named map[string]*Table) error {
	ask := func(question string, take func(table *Table, row []any)) {
		if question == "" {
			return
		}
		result, err := p.run(ctx, source, question, nil, 0)
		if err != nil {
			return
		}
		for _, row := range result.Rows {
			if table := named[name(row[0])]; table != nil {
				take(table, row)
			}
		}
	}
	ask(questions.primary, func(table *Table, row []any) {
		if field := table.field(name(row[1])); field != nil {
			field.IsPrimary = true
		}
	})
	ask(questions.foreign, func(table *Table, row []any) {
		if field := table.field(name(row[1])); field != nil && field.References == nil {
			field.IsForeign, field.References = true, &Reference{name(row[2]), name(row[3])}
		}
	})
	ask(questions.indexes, func(table *Table, row []any) {
		index, column := name(row[1]), name(row[3])
		if last := len(table.Indexes) - 1; last >= 0 && table.Indexes[last].Name == index {
			table.Indexes[last].Columns = append(table.Indexes[last].Columns, column)
		} else {
			table.Indexes = append(table.Indexes, Index{Name: index, Columns: []string{column}, Unique: yes(row[2])})
		}
	})

	return ctx.Err()
}

func (p *Pools) count(ctx context.Context, source Source, questions catalog, tables []Table, estimates []*int64) {
	if questions.counted {
		p.takeCounts(ctx, source, questions, tables, estimates)

		return
	}
	var group sync.WaitGroup
	free := make(chan struct{}, p.settings.Open)
	for i := range tables {
		if tables[i].Type == "view" {
			continue
		}
		if estimates[i] != nil && *estimates[i] > countUpTo {
			tables[i].RowCount = estimates[i]
			continue
		}
		free <- struct{}{}
		group.Go(func() {
			defer func() { <-free }()
			result, err := p.Run(ctx, source, "SELECT COUNT(*) FROM "+questions.identifier(tables[i].Name))
			if err != nil {
				tables[i].RowCount = estimates[i]
				return
			}
			if rows, ok := result.Rows[0][0].(int64); ok {
				tables[i].RowCount = &rows
			}
		})
	}
	group.Wait()
}

// takeCounts leaves out the numbers that the user of the source may not see.
func (p *Pools) takeCounts(ctx context.Context, source Source, questions catalog, tables []Table, estimates []*int64) {
	numbers := map[string]*int64{}
	if questions.rows != "" {
		if result, err := p.run(ctx, source, questions.rows, nil, 0); err == nil {
			for _, row := range result.Rows {
				if number, ok := row[1].(int64); ok {
					numbers[name(row[0])] = &number
				}
			}
		}
	}
	for i := range tables {
		if tables[i].Type == "table" {
			tables[i].RowCount = cmp.Or(estimates[i], numbers[tables[i].Name])
		}
	}
}

func (c catalog) identifier(name string) string {
	return c.quote[0] + strings.ReplaceAll(name, c.quote[1], c.quote[1]+c.quote[1]) + c.quote[1]
}

func (t *Table) field(name string) *Field {
	for i := range t.Columns {
		if t.Columns[i].Name == name {
			return &t.Columns[i]
		}
	}

	return nil
}

func name(cell any) string {
	text, _ := cell.(string)

	return text
}

func yes(cell any) bool { return cell == true || cell == int64(1) }
