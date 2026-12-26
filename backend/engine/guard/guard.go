// Package guard lets one read through and nothing else. It is the first fence, before
// the read-only session, and the only one on BigQuery and Snowflake, which have no such
// session.
package guard

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/sqltext"
)

// Verbs that change something and can come inside or after a query. They are refused as
// bare words: a column of that name has to be quoted.
var verbs = set("insert update delete drop alter truncate create grant revoke replace attach detach vacuum reindex")

// These are functions too, and no statement has a parenthesis after them.
var verbsAndFunctions = set("insert replace truncate")

var engineVerbs = map[string]map[string]bool{
	// SQL Server takes a second statement without a semicolon. All of these are
	// reserved there, except the last line.
	"sqlsrv": set(`exec execute merge backup restore kill shutdown dbcc reconfigure waitfor
		bulk deny declare set print raiserror begin commit rollback save if while goto return
		checkpoint revert open close deallocate writetext updatetext trigger
		openquery openrowset opendatasource
		receive conversation`),
	"bigquery":  set("merge export unload"),
	"snowflake": set("merge export unload procedure"),
	"redshift":  set("merge unload"),
	"trino":     set("merge call execute prepare deallocate function"),
	"druid":     set("merge extend"),
	"vertica":   set("merge call execute lock"),
	// It takes a second statement without a semicolon too.
	"sybase": set(`exec execute merge kill shutdown dbcc reconfigure waitfor declare set print raiserror begin commit rollback save
		if while goto return checkpoint open close deallocate writetext updatetext readtext trigger use dump load disk online quiesce
		reorg mount unmount setuser lock prepare remove compute`),
	// transform runs a program of the server.
	"spark": set("merge execute transform"),
	// A sequence moves on even in a transaction that only reads.
	"oracle":   set("merge begin declare execute commit rollback lock nextval pragma"),
	"firebird": set("merge execute"),
}

// A verb the message names when it opens the statement.
var statements = set("copy merge lock call pragma do handler shutdown exec execute load set")

// Functions that wait, read files, write, open connections or run SQL given as a string.
var functions = set(`sleep benchmark get_lock load_file sys_exec sys_eval
	master_pos_wait source_pos_wait wait_for_executed_gtid_set
	nextval setval set_config lowrite loread ts_stat ts_rewrite connectby
	query_to_xml query_to_xmlschema query_to_xml_and_xmlschema xpath_table
	load_extension readfile writefile fts3_tokenizer
	external_query`)

var functionFamilies = []string{"dblink", "lo_", "crosstab", "pgr_", "system$"}

// In PostgreSQL pg_ is the prefix of what administers the server. These only describe.
var (
	postgresReads        = set("pg_typeof pg_backend_pid pg_encoding_to_char pg_table_is_visible")
	postgresReadFamilies = []string{"pg_get_", "pg_size_"}
)

// ClickHouse reaches files and other servers with table functions.
var (
	clickHouseFunctions = set(`sleepeachrow file filecluster url urlcluster gcs executable
		mysql postgresql mongodb redis sqlite jdbc odbc hudi paimon ytsaurus arrowflight`)
	clickHouseFamilies = []string{"remote", "cluster", "s3", "hdfs", "azureblobstorage", "deltalake", "iceberg"}
)

// In Trino these send a text of their own to the database behind a catalog.
var trinoFunctions = set("query raw_query procedure")

// In Spark and Databricks these run code of Java, or reach files, secrets and other servers, and
// identifier makes a name of a text. A table such as parquet.`path` is a file too.
var (
	sparkFunctions = set(`java_method reflect try_reflect identifier read_files read_kafka read_kinesis read_pubsub read_pulsar
		read_statestore read_state_metadata cloud_files cloud_files_state http_request remote_query secret try_secret list_secrets
		vector_search`)
	sparkFamilies = []string{"ai_"}
	sparkFiles    = set("parquet csv json orc avro text binaryfile delta iceberg hudi xml excel deltasharing")
)

// In Oracle, packages and types reach other servers, read files, wait and run SQL that is in a
// string.
var (
	oraclePackages        = set("httpuritype ftpuritype dburitype xdburitype uritype urifactory bfilename xmltype xmlparse ctxsys ordsys mdsys xdb sys")
	oraclePackageFamilies = []string{"utl_", "dbms_", "apex_", "owa", "htp", "htf"}
	oracleReads           = set("dbms_lob")
	firebirdFunctions     = set("gen_id set_context rdb$set_context")
)

// In MotherDuck these reach files and other servers, or run a text. A path in the place of a table
// is a file too.
var (
	duckFunctions        = set("glob getenv query query_table prompt embedding which_secret duckdb_secrets sniff_csv st_read shell")
	duckFunctionFamilies = []string{"read_", "scan_", "parquet_", "http_", "iceberg_", "load_"}
	duckTables           = set("from join table pivot unpivot describe summarize show")
)

// In Druid these are tables made of files and addresses.
var druidFunctions = set("extern http inline localfiles s3 gs google azurestorage azurestoragev2 hdfs iceberg delta druid")

// In Vertica what administers the database, copies tables and writes files is a function.
var (
	verticaReads    = set("add_months set_union")
	verticaFamilies = []string{
		"add_", "advance_", "alter_", "analyze_", "backup", "build_", "cancel_", "change_", "clear_", "close_", "copy_", "create_", "demote_",
		"designer_", "disable_", "disconnect", "do_tm_task", "drop_", "dump_", "enable_", "evaluate_", "export_", "finish_", "flush_", "hadoop_",
		"import_", "infer_", "install_", "interrupt_", "invalidate_", "kerberos_", "lock_", "make_", "mark_", "materialize_", "measure_", "merge",
		"migrate_", "move_", "notify", "partition_table", "promote_", "purge", "read_", "rebalance_", "refresh", "register_", "release_", "reload_",
		"remove_", "rename_", "reorganize", "reset_", "restore_", "retire_", "run_", "s3export", "sandbox_", "save_", "set_", "shutdown", "start_",
		"stop_", "swap_", "sync", "try_", "unsandbox_", "update_", "upgrade_", "verify_", "webhdfs", "kafka", "parquetexport",
	}
)

func set(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}

	return set
}

// Validate accepts one SELECT, or WITH ... SELECT, that a user wrote. With an engine
// that is not known, it must be one for every engine.
func Validate(sql, engine string) error {
	if strings.TrimSpace(sql) == "" {
		return refuse("empty", "", "SQL statement is empty.")
	}

	return inspect(sql, engine)
}

// AssertRead is checked by the transports of BigQuery and Snowflake on every statement,
// generated or not. The words "read-only" make the error be shown as a lack of permission.
func AssertRead(sql, engine string) error {
	label := map[string]string{"bigquery": "BigQuery", "snowflake": "Snowflake"}[engine]
	if label == "" {
		return fmt.Errorf("guard: %q is not a warehouse", engine)
	}
	err := inspect(sql, engine)
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		if reason := warehouseReason(refused.Details); reason != "" {
			return fmt.Errorf("%s connections are read-only: %s.", label, reason)
		}
	}

	return err
}

func warehouseReason(details *ordered.Map) string {
	reason, _ := details.Get("reason")
	word, _ := details.Get("keyword")
	keyword, _ := word.(string)
	switch {
	case reason == "empty":
		return "the statement contains no executable code"
	case reason == "multiple_statements":
		return "only a single statement may be sent (multi-statement scripts are refused)"
	case reason == "not_select", statements[keyword]:
		return "only SELECT (or WITH … SELECT) statements are allowed"
	case keyword != "":
		return fmt.Sprintf("the keyword %q is not allowed", keyword)
	}

	return ""
}

func refuse(reason, keyword, message string, arguments ...any) error {
	return failure.New(failure.SQLForbidden, fmt.Sprintf(message, arguments...),
		failure.Details("reason", reason, "keyword", keyword))
}

func inspect(sql, engine string) error {
	switch engine {
	case "athena":
		engine = "trino"
	case "databricks":
		engine = "spark"
	}
	for _, dialect := range sqltext.Dialects(engine) {
		tokens, err := dialect.Tokens(sql)
		if err != nil {
			return err
		}
		if err := inspectTokens(tokens, engine); err != nil {
			return err
		}
	}

	return nil
}

func inspectTokens(tokens []sqltext.Token, engine string) error {
	if len(tokens) > 0 && tokens[len(tokens)-1].Is(";") {
		tokens = tokens[:len(tokens)-1]
	}
	if len(tokens) == 0 {
		return refuse("empty", "", "SQL statement contains no executable code.")
	}
	if slices.ContainsFunc(tokens, func(t sqltext.Token) bool { return t.Is(";") }) {
		return refuse("multiple_statements", "", "Only a single SQL statement is allowed.")
	}
	first := tokens[0]
	if first.Kind == sqltext.Word && statements[first.Lower] {
		return refuse("forbidden_keyword", first.Lower, "Statement %q is not allowed.", first.Text)
	}
	if !first.Is("select") && !first.Is("with") {
		return refuse("not_select", "", "Only SELECT (or WITH … SELECT) queries are allowed.")
	}

	depth := 0
	for i := range tokens {
		if err := inspectToken(tokens, i, engine); err != nil {
			return err
		}
		switch {
		case tokens[i].Is("("):
			depth++
		case tokens[i].Is(")"):
			depth--
		}
		// Closing what is not open would end the query this one is put into.
		if depth < 0 || depth > 0 && i == len(tokens)-1 {
			return refuse("unbalanced_parentheses", "", "The parentheses do not match.")
		}
	}

	return nil
}

func inspectToken(tokens []sqltext.Token, i int, engine string) error {
	t := tokens[i]
	at := func(offset int) sqltext.Token {
		if i+offset < 0 || i+offset >= len(tokens) {
			return sqltext.Token{}
		}

		return tokens[i+offset]
	}
	called := at(1).Is("(")

	if engine == "oracle" {
		if t.Is("@") {
			return refuse("forbidden_pattern", "@", "Reading another database through a link is not allowed.")
		}
		// Another user may have a synonym for a package. What has (+) after it is a column.
		used := called && !(at(2).Is("+") && at(3).Is(")")) || at(1).Is(".")
		if used && (t.Kind == sqltext.Word || t.Kind == sqltext.Quoted && t.Text[0] == '"') && oraclePackage(t.Lower) {
			return refuse("forbidden_keyword", t.Lower, "Keyword %q is not allowed.", t.Lower)
		}
		if t.Is("function") || t.Is("procedure") {
			return refuse("forbidden_keyword", t.Lower, "Keyword %q is not allowed.", t.Lower)
		}
	}
	if engine == "spark" && at(1).Is(".") && !at(-1).Is(".") && sparkFile(t.Lower) && isTable(tokens[:i]) {
		return refuse("forbidden_pattern", "path", "Reading a file by its path is not allowed. If %q is a schema, write its catalog before it.", t.Lower)
	}
	if engine == "motherduck" && t.Kind == sqltext.Quoted && !called && duckFile(tokens, i) {
		return refuse("forbidden_pattern", "path", "Reading a file by its path is not allowed.")
	}
	if t.Kind != sqltext.Word {
		if t.Kind == sqltext.Quoted && called && forbiddenFunction(t.Lower, engine) {
			return refuse("forbidden_keyword", t.Lower, "Keyword %q is not allowed.", t.Lower)
		}

		return nil
	}

	switch {
	case at(-1).Is("(") && at(-2).Is("as") && (t.Is("insert") || t.Is("update") || t.Is("delete") || t.Is("merge")):
		return refuse("dml_in_cte", t.Lower, "Data-modifying CTE (%q) is not allowed.", t.Text)
	case verbs[t.Lower] && !(called && verbsAndFunctions[t.Lower]),
		engineVerbs[engine][t.Lower],
		called && forbiddenFunction(t.Lower, engine),
		// Snowflake: SYSTEM$ABORT_SESSION(...)
		t.Is("system") && at(1).Is("$"):
		return refuse("forbidden_keyword", t.Lower, "Keyword %q is not allowed.", t.Lower)
	case t.Is("into") && (at(1).Is("outfile") || at(1).Is("dumpfile")):
		return refuse("forbidden_pattern", "into "+at(1).Lower, "\"INTO %s\" is not allowed.", at(1).Text)
	case t.Is("into") && !(at(-1).Is(".") && at(-2).Kind != sqltext.Number):
		return refuse("forbidden_pattern", "into", "\"INTO\" is not allowed.")
	case t.Is("u") && at(1).Is("&") && at(2).Kind == sqltext.Quoted && at(2).Text[0] == '"' && (engine == "pgsql" || engine == "redshift" || engine == "trino" || engine == "druid" || engine == "vertica" || engine == ""):
		return refuse("forbidden_pattern", "u&", "Names written as U&\"...\" are not allowed.")
	case engine == "firebird" && t.Is("next") && at(1).Is("value") && at(2).Is("for"):
		return refuse("forbidden_pattern", "next value for", "\"NEXT VALUE FOR\" is not allowed.")
	case t.Is("format") && engine == "clickhouse" && (at(1).Kind == sqltext.Word || at(1).Kind == sqltext.Quoted) &&
		(at(2).Kind == 0 || at(2).Is("settings")):
		// The transport reads the format it asked for.
		return refuse("forbidden_pattern", "format",
			"\"FORMAT %s\" is not allowed; the response format is fixed by mad-dash.", at(1).Text)
	}

	return nil
}

var tableLists = set("from join table lateral")

// duckFile tells whether a text, or a name with what only a path has, is where a table goes.
func duckFile(tokens []sqltext.Token, i int) bool {
	if tokens[i].Text[0] == '"' && !strings.ContainsAny(tokens[i].Lower, "./:*") || i == 0 {
		return false
	}
	before := tokens[i-1]

	return before.Kind == sqltext.Word && duckTables[before.Lower] || (before.Is(",") || before.Is("(")) && isTable(tokens[:i])
}

// isTable tells whether what comes after the tokens is one of the tables of a statement.
func isTable(before []sqltext.Token) bool {
	depth := 0
	for i, t := range slices.Backward(before) {
		switch {
		case t.Is(")"):
			depth++
		case t.Is("(") && depth > 0:
			depth--
		case t.Is("("):
			// What is around it says, unless these are the values of a function or of a list.
			if i > 0 && before[i-1].Kind != sqltext.Symbol && !tableLists[before[i-1].Lower] {
				return false
			}
		case depth > 0:
		case t.Is("from"), t.Is("join"), t.Is("table"):
			return true
		case t.Is("select"), t.Is("where"), t.Is("on"), t.Is("using"), t.Is("by"), t.Is("having"), t.Is("lateral"), t.Is("limit"), t.Is("qualify"), t.Is("window"):
			return false
		}
	}

	return false
}

// sparkFile tells whether a name, or a class of Java, is of a kind of file.
func sparkFile(name string) bool {
	return sparkFiles[name] || strings.Contains(name, ".")
}

func oraclePackage(name string) bool {
	return !oracleReads[name] && (oraclePackages[name] ||
		slices.ContainsFunc(oraclePackageFamilies, func(prefix string) bool { return strings.HasPrefix(name, prefix) }))
}

func forbiddenFunction(name, engine string) bool {
	hasPrefix := func(prefix string) bool { return strings.HasPrefix(name, prefix) }
	switch {
	case functions[name], slices.ContainsFunc(functionFamilies, hasPrefix):
		return true
	case engine == "spark" && (sparkFunctions[name] || slices.ContainsFunc(sparkFamilies, hasPrefix)):
		return true
	case engine == "clickhouse" && (clickHouseFunctions[name] || slices.ContainsFunc(clickHouseFamilies, hasPrefix)):
		return true
	case engine == "motherduck" && (duckFunctions[name] || strings.HasSuffix(name, "_scan") || slices.ContainsFunc(duckFunctionFamilies, hasPrefix)):
		return true
	case engine == "trino" && trinoFunctions[name]:
		return true
	case engine == "firebird" && firebirdFunctions[name]:
		return true
	case engine == "druid" && druidFunctions[name]:
		return true
	case engine == "vertica" && !verticaReads[name] && slices.ContainsFunc(verticaFamilies, hasPrefix):
		return true
	case hasPrefix("pg_"):
		return !postgresReads[name] && !strings.HasSuffix(name, "_size") && !slices.ContainsFunc(postgresReadFamilies, hasPrefix)
	}

	// An escape in a quoted name can spell any of the above.
	return strings.Contains(name, `\`)
}
