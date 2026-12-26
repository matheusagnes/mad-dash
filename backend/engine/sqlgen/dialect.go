package sqlgen

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/timezone"
)

const (
	MySQL      = "mysql"
	PostgreSQL = "pgsql"
	SQLite     = "sqlite"
	SQLServer  = "sqlsrv"
	ClickHouse = "clickhouse"
	BigQuery   = "bigquery"
	Snowflake  = "snowflake"
	Oracle     = "oracle"
	Firebird   = "firebird"
	Redshift   = "redshift"
	Trino      = "trino"
	Athena     = "athena"
	Databricks = "databricks"
	Spark      = "spark"
	MongoDB    = "mongodb"
	MotherDuck = "motherduck"
	Druid      = "druid"
	Vertica    = "vertica"
	Sybase     = "sybase"
	Lake       = "lake" // DuckDB, with the copies that the product keeps
)

// Engines lists the databases a query can be written for.
func Engines() []string {
	return []string{MySQL, PostgreSQL, SQLite, SQLServer, ClickHouse, BigQuery, Snowflake, Oracle, Firebird, Redshift, Trino, Athena, Databricks, Spark, MongoDB, MotherDuck, Druid, Vertica, Sybase, Lake}
}

// dialect is how one database spells what the others spell differently. In the templates
// {0}, {1}... are the operands.
type dialect struct {
	name string
	// quotes open and close an identifier. escape makes the closing one, and a
	// backslash where the database reads it, part of the name.
	quotes [2]string
	escape *strings.Replacer

	// buckets start an hour, or a day, week (on Monday), month, quarter or year, always as a
	// date. Units without a template here are extracted.
	buckets map[string]string
	casts   map[string]string
	extract map[string]string // "" for a unit without its own template
	// diffs count the calendar limits between {1} and {0}.
	diffs map[string]string
	// adds move the day {0} by {1} units, a whole number. "" is for a unit {2} without its
	// own. A month after January 31st is the last day of February.
	adds map[string]string
	// position is where {1} begins in {0}, both in lower case, and zero for nowhere.
	position string
	// divide gives null for a zero divisor, and never cuts the decimals of integers.
	divide string
	// ratio is divide for two metrics, where its decimals would be few: a third of the orders
	// is 0.3333 for MySQL. Empty for the same.
	ratio string
	// modulo also gives null for a zero divisor.
	modulo string
	// aggregates replaces the usual functions that put rows together.
	aggregates map[model.Aggregation]string
	// quantile is the value of {0} that a part {1} of the rows is below, between two of them
	// when it falls there. spreads are for what the database has no function: see measure.
	quantile string
	spreads  map[model.Aggregation]string
	concat   string // between the parts, or the function when it ends in (
	// emptyText: a null and an empty text are the same, which in concat is not what makes all
	// of it null.
	emptyText bool
	// joinsNull: concat takes a null for an empty text.
	joinsNull bool
	// functions that are not spelled name(arguments).
	functions map[string]string

	like       string // as the database compares by default
	ignoreCase string // for the search of a filter
	// lowered: there is no comparison without the case, so both sides are written in lower case.
	lowered    bool
	likeEscape string // after the pattern, where a backslash does not escape by itself
	wildcards  *strings.Replacer

	// placeNulls: the query has to say that null is below every value, as it is in the
	// others. Otherwise a "top 10" starts with the groups that have nothing.
	placeNulls bool

	// ordersByNumber: an ORDER BY cannot say where null goes, or is only of what was put together. So
	// the rows get a number in the order, which a window can do.
	ordersByNumber bool

	// noFullJoin: it has none. joinsEquals: it does not join by an inequality alone.
	noFullJoin, joinsEquals bool

	windowOrder string
	// windowsByAlias: the values of marks inside over (...) are lost, so what has marks
	// is named by its alias in the same SELECT.
	windowsByAlias bool
	// strictBranches: a decimal and a float cannot be results of the same case.
	strictBranches bool
	// truth is how true and false are written where a condition is not a value, nor a boolean a
	// condition. Nil where they are the same.
	truth []fragment
	// bareAlias: a table and its other name have no "as" between them.
	bareAlias bool
	// dayText writes a day as a text where a cast would add the time.
	dayText string
	// typedDates: a text next to a date is not read as one.
	typedDates bool
	// float is the type of those results among metrics, where a decimal would cut an average.
	float string
}

const guardedDivision = "case when {1} = 0 then null else ({0} / {1}) end"

// Without the 1.0, 1 / 2 is 0 where a division of integers is an integer.
const guardedIntegerDivision = "case when {1} = 0 then null else ({0} * 1.0 / {1}) end"

// The operands are decimals because PostgreSQL and SQL Server have no % for floats, and
// ClickHouse gives a wrong rest for a decimal and an integer.
const guardedModulo = "case when {1} = 0 then null else (cast({0} as %[1]s) %% cast({1} as %[1]s)) end"

var likeWildcards = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

var (
	doubleQuotes = [2]string{`"`, `"`}
	backticks    = [2]string{"`", "`"}
)

var dialects = map[string]*dialect{
	MySQL: {
		name: MySQL,

		noFullJoin: true,

		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "``"),
		buckets: map[string]string{
			"day":     "date({0})",
			"week":    "date_sub(date({0}), interval weekday({0}) day)",
			"month":   "date(date_format({0}, '%Y-%m-01'))",
			"quarter": "date_add(makedate(year({0}), 1), interval (quarter({0}) - 1) quarter)",
			"year":    "makedate(year({0}), 1)",
			"hour":    "cast(date_format({0}, '%Y-%m-%d %H:00:00') as datetime)",
			DayOfWeek: "(weekday({0}) + 1)",
		},
		// A decimal without precision has no decimals.
		casts: map[string]string{"number": "cast({0} as decimal(32, 8))", "text": "cast({0} as char)", "date": "cast({0} as date)"},
		// year() is unsigned: 2024 - 2025 would be an error.
		diffs: map[string]string{
			"day":   "datediff({0}, {1})",
			"month": "period_diff(extract(year_month from {0}), extract(year_month from {1}))",
			"year":  "(extract(year from {0}) - extract(year from {1}))",
		},
		extract: map[string]string{"week": "week({0}, 3)", "weekday": "(weekday({0}) + 1)"},
		// MariaDB gives the variance of whole numbers with only four decimals.
		aggregates: map[model.Aggregation]string{model.Variance: "var_samp({0} * 1e0)"},
		adds:       map[string]string{"": "date_add({0}, interval {1} {2})"},
		position:   "locate({1}, {0})",
		divide:     guardedDivision,
		ratio:      "case when {1} = 0 then null else ({0} * 1e0 / {1}) end",
		modulo:     "({0} % {1})",
		concat:     "concat(",
		functions:  map[string]string{"length": "char_length({0})"}, // length counts bytes
		like:       "like",
		ignoreCase: "like",
	},
	PostgreSQL: {
		name:      PostgreSQL,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":       "cast(date_trunc('day', {0}) as date)",
			"week":      "cast(date_trunc('week', {0}) as date)",
			"month":     "cast(date_trunc('month', {0}) as date)",
			"quarter":   "cast(date_trunc('quarter', {0}) as date)",
			"year":      "cast(date_trunc('year', {0}) as date)",
			"hour":      "cast(date_trunc('hour', {0}) as timestamp)",
			DayOfWeek:   "cast(extract(isodow from {0}) as integer)",
			HourOfDay:   "cast(extract(hour from {0}) as integer)",
			MonthOfYear: "cast(extract(month from {0}) as integer)",
		},
		casts: map[string]string{"number": "cast({0} as numeric)", "text": "cast({0} as text)", "date": "cast({0} as date)"},
		extract: map[string]string{
			"second": "floor(extract(second from {0}))", // it has a fraction
			"week":   "extract(week from {0})", "weekday": "extract(isodow from {0})",
		},
		adds: map[string]string{
			"quarter": "cast({0} + cast({1} as integer) * interval '3 months' as date)",
			"":        "cast({0} + cast({1} as integer) * interval '1 {2}' as date)",
		},
		position: "strpos({0}, {1})",
		functions: map[string]string{
			"left": "left({0}, cast({1} as integer))", "right": "right({0}, cast({1} as integer))",
			"log10": "case when {0} > 0 then log({0}) end",
		},
		// The casts let either side be a text such as '2025-01-01'.
		diffs: map[string]string{
			"day": "(cast({0} as date) - cast({1} as date))",
			"month": "((extract(year from cast({0} as date)) - extract(year from cast({1} as date))) * 12" +
				" + (extract(month from cast({0} as date)) - extract(month from cast({1} as date))))",
			"year": "(extract(year from cast({0} as date)) - extract(year from cast({1} as date)))",
		},
		divide:     guardedIntegerDivision,
		modulo:     fmt.Sprintf(guardedModulo, "numeric"),
		concat:     " || ",
		like:       "like",
		ignoreCase: "ilike",
		placeNulls: true,
		quantile:   "percentile_cont({1}) within group (order by {0})",
	},
	SQLite: {
		name:      SQLite,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day": "date({0})",
			// %w is 0 on Sunday; (w + 6) % 7 is 0 on Monday.
			"week":    "date({0}, '-' || ((cast(strftime('%w', {0}) as integer) + 6) % 7) || ' days')",
			"month":   "date({0}, 'start of month')",
			"quarter": "date({0}, 'start of month', '-' || ((cast(strftime('%m', {0}) as integer) - 1) % 3) || ' months')",
			"year":    "date({0}, 'start of year')",
			"hour":    "strftime('%Y-%m-%d %H:00:00', {0})",
			DayOfWeek: "((cast(strftime('%w', {0}) as integer) + 6) % 7 + 1)",
		},
		casts: map[string]string{"number": "cast({0} as numeric)", "text": "cast({0} as text)", "date": "date({0})"},
		extract: map[string]string{
			"year":    "cast(strftime('%Y', {0}) as integer)",
			"quarter": "((cast(strftime('%m', {0}) as integer) + 2) / 3)",
			"month":   "cast(strftime('%m', {0}) as integer)",
			"day":     "cast(strftime('%d', {0}) as integer)",
			"hour":    "cast(strftime('%H', {0}) as integer)",
			"minute":  "cast(strftime('%M', {0}) as integer)",
			"second":  "cast(strftime('%S', {0}) as integer)",
			"week":    "cast(strftime('%V', {0}) as integer)",
			"weekday": "((cast(strftime('%w', {0}) as integer) + 6) % 7 + 1)",
		},
		adds: map[string]string{
			"day":     "date({0}, cast(round({1}) as integer) || ' days')",
			"week":    "date({0}, (cast(round({1}) as integer) * 7) || ' days')",
			"month":   "date({0}, cast(round({1}) as integer) || ' months', 'floor')",
			"quarter": "date({0}, (cast(round({1}) as integer) * 3) || ' months', 'floor')",
			"year":    "date({0}, cast(round({1}) as integer) || ' years', 'floor')",
		},
		position: "instr({0}, {1})",
		diffs: map[string]string{
			"day": "cast(julianday(date({0})) - julianday(date({1})) as integer)",
			"month": "((cast(strftime('%Y', {0}) as integer) - cast(strftime('%Y', {1}) as integer)) * 12" +
				" + (cast(strftime('%m', {0}) as integer) - cast(strftime('%m', {1}) as integer)))",
			"year": "(cast(strftime('%Y', {0}) as integer) - cast(strftime('%Y', {1}) as integer))",
		},
		divide: guardedIntegerDivision,
		// Its % forgets the decimals.
		modulo: "({0} - {1} * cast({0} / {1} as integer))",
		concat: " || ",
		spreads: map[model.Aggregation]string{
			model.StdDev:   "case when count({0}) > 1 then sqrt(sum(({0} - {3}) * ({0} - {3})) / (count({0}) - 1)) end",
			model.Variance: "case when count({0}) > 1 then sum(({0} - {3}) * ({0} - {3})) / (count({0}) - 1) end",
		},
		// The functions of these names are optional when SQLite is built.
		functions: map[string]string{
			"floor": "(cast({0} as integer) - (case when {0} < cast({0} as integer) then 1 else 0 end))",
			"ceil":  "(cast({0} as integer) + (case when {0} > cast({0} as integer) then 1 else 0 end))",
			"left":  "substr({0}, 1, {1})",
			"right": "case when {1} > 0 then substr({0}, -{1}) else '' end",
		},
		like:       "like",
		ignoreCase: "like",
		likeEscape: ` escape '\'`,
	},
	SQLServer: {
		name:   SQLServer,
		quotes: [2]string{"[", "]"},
		escape: strings.NewReplacer("]", "]]"),
		buckets: map[string]string{
			"day": "cast({0} as date)",
			// 1900-01-01 was a Monday; the weekday functions depend on the session.
			"week":    "dateadd(day, -(datediff(day, '19000101', {0}) % 7), cast({0} as date))",
			"month":   "datefromparts(year({0}), month({0}), 1)",
			"quarter": "datefromparts(year({0}), (datepart(quarter, {0}) - 1) * 3 + 1, 1)",
			"year":    "datefromparts(year({0}), 1, 1)",
			"hour":    "dateadd(hour, datepart(hour, {0}), cast(cast({0} as date) as datetime2(0)))",
			DayOfWeek: "((datediff(day, '19000101', {0}) % 7 + 7) % 7 + 1)",
		},
		casts: map[string]string{"number": "cast({0} as decimal(32, 8))", "text": "cast({0} as nvarchar(max))", "date": "cast({0} as date)"},
		extract: map[string]string{
			"": "datepart({1}, {0})", "week": "datepart(iso_week, {0})",
			"weekday": "((datediff(day, '19000101', {0}) % 7 + 7) % 7 + 1)",
		},
		adds:     map[string]string{"": "dateadd({2}, cast(round({1}, 0) as int), {0})"},
		position: "charindex({1}, {0})",
		diffs:    map[string]string{"": "datediff({2}, {1}, {0})"},
		divide:   guardedIntegerDivision,
		ratio:    "case when {1} = 0 then null else (cast({0} as float) / {1}) end",
		// The sum, the average and the count of an int are an int: 1.5 is 1, and more than
		// 2,147,483,647 is an error. Adding zero, unlike multiplying by one, takes no decimals
		// from a decimal(38, x).
		aggregates: map[model.Aggregation]string{
			model.Sum: "sum({0} + cast(0 as bigint))", model.Avg: "avg({0} + 0.0)",
			model.Count: "count_big({0})", model.CountDistinct: "count_big(distinct {0})",
			model.StdDev: "stdev({0})", model.Variance: "var({0})",
		},
		modulo: fmt.Sprintf(guardedModulo, "decimal(32, 8)"),
		concat: " + ", // concat() reads null as an empty text
		functions: map[string]string{
			"ceil":    "ceiling({0})",
			"length":  "len({0})",
			"round":   "round({0}, 0)",
			"substr2": "substring({0}, {1}, len({0}))",
			"substr":  "substring({0}, {1}, {2})",
			// It compares as the database does, which is usually without the case.
			"replace": "replace({0} collate Latin1_General_BIN2, {1}, {2})",
			"ln":      "case when {0} > 0 then log({0}) end",
			"power": "case when {0} > 0 or {0} = 0 and {1} >= 0 or {0} < 0 and {1} = floor({1}) " +
				"then power(cast({0} as float), {1}) end",
		},
		like:       "like",
		ignoreCase: "like",
		likeEscape: ` escape '\'`,
		wildcards:  strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `[`, `\[`),
		// The order is mandatory, and any row of a partition will do.
		windowOrder: " order by (select null)",
		truth:       []fragment{raw("1"), raw("0")},
	},
	ClickHouse: {
		name: ClickHouse,

		joinsEquals: true,

		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "``", `\`, `\\`),
		buckets: map[string]string{
			"day":     "toDate({0})",
			"week":    "toStartOfWeek({0}, 1)", // without the 1 it starts on Sunday
			"month":   "toStartOfMonth({0})",
			"quarter": "toStartOfQuarter({0})",
			"year":    "toStartOfYear({0})",
			"hour":    "toStartOfHour({0})",
			DayOfWeek: "toDayOfWeek({0})",
		},
		aggregates: map[model.Aggregation]string{
			model.StdDev:   "case when count({0}) > 1 then stddevSampStable(toFloat64({0})) end",
			model.Variance: "case when count({0}) > 1 then varSampStable(toFloat64({0})) end",
		},
		quantile: "case when count({0}) > 0 then quantileExactInclusive({1})(toFloat64({0})) end",
		// A type that is not Nullable refuses null.
		casts: map[string]string{
			"number": "cast({0} as Nullable(Decimal(32, 8)))", "text": "cast({0} as Nullable(String))", "date": "cast({0} as Nullable(Date))",
		},
		extract: map[string]string{
			"year": "toYear({0})", "quarter": "toQuarter({0})", "month": "toMonth({0})", "day": "toDayOfMonth({0})",
			"hour": "toHour({0})", "minute": "toMinute({0})", "second": "toSecond({0})",
			"week": "toISOWeek({0})", "weekday": "toDayOfWeek({0})",
		},
		adds: map[string]string{
			"day": "addDays({0}, toInt32(round({1})))", "week": "addWeeks({0}, toInt32(round({1})))",
			"month": "addMonths({0}, toInt32(round({1})))", "quarter": "addQuarters({0}, toInt32(round({1})))",
			"year": "addYears({0}, toInt32(round({1})))",
		},
		position: "positionUTF8({0}, {1})",
		diffs:    map[string]string{"": "dateDiff('{2}', toDate32({1}), toDate32({0}))"}, // it does not read texts
		// A decimal divided is cut to its own number of decimals.
		divide: "case when {1} = 0 then null else (toFloat64({0}) / toFloat64({1})) end",
		modulo: fmt.Sprintf(guardedModulo, "Nullable(Decimal(32, 8))"),
		concat: "concat(",
		functions: map[string]string{
			"length": "char_length({0})", // length counts bytes, and so do the others
			"substr": "substringUTF8({0}, {1}, {2})", "substr2": "substringUTF8({0}, {1})",
			"left": "leftUTF8({0}, {1})", "right": "rightUTF8({0}, {1})", "lower": "lowerUTF8({0})", "upper": "upperUTF8({0})",
			// They do not read decimals.
			"sqrt": "case when {0} >= 0 then sqrt(toFloat64({0})) end", "exp": "exp(toFloat64({0}))",
			"ln": "case when {0} > 0 then log(toFloat64({0})) end", "log10": "case when {0} > 0 then log10(toFloat64({0})) end",
			"power": "case when {0} > 0 or {0} = 0 and {1} >= 0 or {0} < 0 and {1} = floor({1}) " +
				"then pow(toFloat64({0}), toFloat64({1})) end",
		},
		like:           "like",
		ignoreCase:     "ilike",
		placeNulls:     true,
		windowsByAlias: true,
		strictBranches: true,
		float:          "cast({0} as Nullable(Float64))",
	},
	BigQuery: {
		name: BigQuery,

		joinsEquals: true,

		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "\\`", `\`, `\\`),
		buckets: map[string]string{
			"day":     "date({0})",
			"week":    "date_trunc(date({0}), week(monday))", // week alone starts on Sunday
			"month":   "date_trunc(date({0}), month)",
			"quarter": "date_trunc(date({0}), quarter)",
			"year":    "date_trunc(date({0}), year)",
			"hour":    "datetime_trunc(datetime({0}), hour)",
			DayOfWeek: "(mod(extract(dayofweek from {0}) + 5, 7) + 1)",
		},
		casts: map[string]string{"number": "cast({0} as numeric)", "text": "cast({0} as string)", "date": "cast({0} as date)"},
		diffs: map[string]string{"": "date_diff(date({0}), date({1}), {2})"},
		extract: map[string]string{
			"week": "extract(isoweek from {0})", "weekday": "(mod(extract(dayofweek from {0}) + 5, 7) + 1)",
		},
		adds:     map[string]string{"": "date_add({0}, interval cast({1} as int64) {2})"},
		position: "strpos({0}, {1})",
		divide:   "safe_divide({0}, {1})",
		ratio:    "safe_divide(cast({0} as float64), {1})",
		modulo:   "case when {1} = 0 then null else mod(cast({0} as numeric), cast({1} as numeric)) end",
		concat:   "concat(",
		like:     "like",
		// There is no ilike, and lower() on the column would read the whole table where a
		// partition was enough, which costs money.
		ignoreCase: "like",
	},
	Snowflake: {
		name:      Snowflake,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day": "to_date({0})",
			// The first day in date_trunc('week') is a setting of the account.
			"week":    "dateadd(day, -(dayofweekiso(to_date({0})) - 1), to_date({0}))",
			"month":   "to_date(date_trunc('month', to_date({0})))",
			"quarter": "to_date(date_trunc('quarter', to_date({0})))",
			"year":    "to_date(date_trunc('year', to_date({0})))",
			"hour":    "date_trunc('hour', {0})",
			DayOfWeek: "dayofweekiso({0})",
		},
		casts:      map[string]string{"number": "cast({0} as number(38, 8))", "text": "cast({0} as varchar)", "date": "cast({0} as date)"},
		diffs:      map[string]string{"": "datediff('{2}', {1}, {0})"},
		extract:    map[string]string{"week": "weekiso({0})", "weekday": "dayofweekiso({0})"},
		adds:       map[string]string{"": "dateadd('{2}', round({1}), {0})"},
		position:   "charindex({1}, {0})",
		functions:  map[string]string{"log10": "case when {0} > 0 then log(10, {0}) end"},
		divide:     guardedDivision, // div0 answers 0, not null
		ratio:      "case when {1} = 0 then null else (cast({0} as double) / {1}) end",
		modulo:     fmt.Sprintf(guardedModulo, "number(38, 8)"),
		concat:     "concat(",
		like:       "like",
		ignoreCase: "ilike",
		likeEscape: ` escape '\\'`,
		quantile:   "percentile_cont({1}) within group (order by {0})",
		placeNulls: true,
	},
	Lake: {
		name:      Lake,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "cast(date_trunc('day', {0}) as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
			"hour":    "cast(date_trunc('hour', {0}) as timestamp)",
			DayOfWeek: "isodow({0})",
		},
		casts:    map[string]string{"number": "cast({0} as decimal(38, 8))", "text": "cast({0} as varchar)", "date": "cast({0} as date)"},
		extract:  map[string]string{"weekday": "isodow({0})"},
		adds:     map[string]string{"": "cast({0} + to_{2}s(cast({1} as integer)) as date)"},
		diffs:    map[string]string{"": "date_diff('{2}', cast({1} as date), cast({0} as date))"},
		position: "strpos({0}, {1})",
		divide:   guardedDivision,
		modulo:   fmt.Sprintf(guardedModulo, "decimal(38, 8)"),
		concat:   " || ", // concat() reads null as an empty text
		functions: map[string]string{
			"left": "left({0}, cast({1} as integer))", "right": "right({0}, cast({1} as integer))",
			"round2": "round({0}, cast({1} as integer))",
		},
		like:       "like",
		ignoreCase: "ilike",
		likeEscape: ` escape '\'`,
		placeNulls: true,
		// The one of a decimal would have no more decimals than it does.
		quantile: "quantile_cont(cast({0} as double), {1})",
	},
	Oracle: {
		name:      Oracle,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "trunc({0})",
			"week":    "trunc({0}, 'IW')",
			"month":   "trunc({0}, 'MM')",
			"quarter": "trunc({0}, 'Q')",
			"year":    "trunc({0}, 'YYYY')",
			"hour":    "cast(trunc({0}, 'HH24') as timestamp)",
			DayOfWeek: "(trunc({0}) - trunc({0}, 'IW') + 1)",
		},
		casts:   map[string]string{"number": "cast({0} as number)", "text": "to_char({0})", "date": "trunc(cast({0} as date))"},
		dayText: "to_char({0}, 'YYYY-MM-DD')",
		// extract() does not find the hour of a DATE.
		extract: map[string]string{
			"year": "to_number(to_char({0}, 'YYYY'))", "quarter": "to_number(to_char({0}, 'Q'))", "month": "to_number(to_char({0}, 'MM'))",
			"day": "to_number(to_char({0}, 'DD'))", "hour": "to_number(to_char({0}, 'HH24'))", "minute": "to_number(to_char({0}, 'MI'))",
			"second": "to_number(to_char({0}, 'SS'))", "week": "to_number(to_char({0}, 'IW'))", "weekday": "(trunc({0}) - trunc({0}, 'IW') + 1)",
		},
		diffs: map[string]string{
			"day":   "(trunc(cast({0} as date)) - trunc(cast({1} as date)))",
			"month": "months_between(trunc(cast({0} as date), 'MM'), trunc(cast({1} as date), 'MM'))",
			"year":  "(months_between(trunc(cast({0} as date), 'YYYY'), trunc(cast({1} as date), 'YYYY')) / 12)",
		},
		// add_months takes the last day of a month to the last one of another.
		adds: map[string]string{
			"day": "({0} + round({1}))", "week": "({0} + 7 * round({1}))",
			"month":   oracleMonths("round({1})"),
			"quarter": oracleMonths("3 * round({1})"),
			"year":    oracleMonths("12 * round({1})"),
		},
		position:  "instr({0}, {1})",
		divide:    guardedDivision,
		modulo:    "case when {1} = 0 then null else mod({0}, {1}) end",
		concat:    " || ",
		emptyText: true,
		functions: map[string]string{
			"left": "substr({0}, 1, {1})", "right": "substr({0}, greatest(length({0}) - {1}, 0) + 1)",
			"log10": "case when {0} > 0 then log(10, {0}) end",
		},
		like:        "like",
		ignoreCase:  "like",
		lowered:     true,
		likeEscape:  ` escape '\'`,
		quantile:    "percentile_cont({1}) within group (order by {0})",
		placeNulls:  true,
		windowOrder: " order by null",
		truth:       []fragment{raw("1"), raw("0")},
		bareAlias:   true,
	},
	Firebird: {
		name:      Firebird,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day": "cast({0} as date)",
			// The weekday of Sunday is 0.
			"week":    "dateadd(day, -mod(extract(weekday from {0}) + 6, 7), cast({0} as date))",
			"month":   "dateadd(day, 1 - extract(day from {0}), cast({0} as date))",
			"quarter": "dateadd(month, -mod(extract(month from {0}) - 1, 3), dateadd(day, 1 - extract(day from {0}), cast({0} as date)))",
			"year":    "dateadd(month, 1 - extract(month from {0}), dateadd(day, 1 - extract(day from {0}), cast({0} as date)))",
			"hour":    "dateadd(hour, extract(hour from {0}), cast(cast({0} as date) as timestamp))",
			DayOfWeek: "(mod(extract(weekday from {0}) + 6, 7) + 1)",
		},
		// Its decimals had 18 digits until version 4, and a text without a size is a BLOB.
		casts: map[string]string{"number": "cast({0} as double precision)", "text": "cast({0} as varchar(4000))", "date": "cast({0} as date)"},
		extract: map[string]string{
			"quarter": "((extract(month from {0}) + 2) / 3)", "second": "floor(extract(second from {0}))",
			"weekday": "(mod(extract(weekday from {0}) + 6, 7) + 1)",
		},
		diffs: map[string]string{"": "datediff({2}, cast({1} as date), cast({0} as date))"},
		adds: map[string]string{
			"quarter": "dateadd(month, 3 * cast({1} as integer), {0})",
			"":        "dateadd({2}, cast({1} as integer), {0})",
		},
		position: "position({1} in {0})",
		// The decimals of a division are the ones of its two numbers together, and an average has
		// the ones of its column.
		divide:     "case when {1} = 0 then null else (cast({0} as double precision) / {1}) end",
		modulo:     "case when {1} = 0 then null else ({0} - {1} * trunc(cast({0} as double precision) / {1})) end",
		aggregates: map[model.Aggregation]string{model.Avg: "avg(cast({0} as double precision))"},
		concat:     " || ",
		functions: map[string]string{
			"length": "char_length({0})", "substr2": "substring({0} from {1})", "substr": "substring({0} from {1} for {2})",
		},
		like:       "like",
		ignoreCase: "like",
		lowered:    true,
		// Before version 3 a boolean is a number, and the transport sends one.
		truth:      []fragment{value(true), value(false)},
		likeEscape: ` escape '\'`,
	},
	// It came from PostgreSQL 8, and has the functions for dates of SQL Server.
	Redshift: {
		name:      Redshift,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "cast({0} as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
			"hour":    "cast(date_trunc('hour', {0}) as timestamp)",
			DayOfWeek: "(mod(cast(extract(dow from {0}) as integer) + 6, 7) + 1)",
		},
		// A decimal without precision has no decimals, and a text without a size has 256 letters.
		casts: map[string]string{"number": "cast({0} as decimal(38, 8))", "text": "cast({0} as varchar(65535))", "date": "cast({0} as date)"},
		extract: map[string]string{
			"second": "floor(extract(second from {0}))", "week": "extract(week from {0})",
			"weekday": "(mod(cast(extract(dow from {0}) as integer) + 6, 7) + 1)",
		},
		diffs:    map[string]string{"": "datediff('{2}', cast({1} as date), cast({0} as date))"},
		adds:     map[string]string{"": "cast(dateadd('{2}', cast({1} as integer), {0}) as date)"},
		position: "strpos({0}, {1})",
		functions: map[string]string{
			"left": "left({0}, cast({1} as integer))", "right": "right({0}, cast({1} as integer))",
			"log10": "case when {0} > 0 then log({0}) end",
		},
		// The average of whole numbers is one too.
		aggregates: map[model.Aggregation]string{model.Avg: "avg(cast({0} as double precision))"},
		divide:     "case when {1} = 0 then null else (cast({0} as double precision) / {1}) end",
		modulo:     fmt.Sprintf(guardedModulo, "decimal(38, 8)"),
		concat:     " || ",
		like:       "like",
		ignoreCase: "ilike",
		placeNulls: true,
	},
	Spark: {
		name:      Spark,
		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "``"),
		buckets: map[string]string{
			"day":     "cast({0} as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
			"hour":    "date_trunc('hour', {0})",
			DayOfWeek: "(weekday({0}) + 1)",
		},
		// The decimals of a product are the ones of its two numbers, and more than 38 are cut.
		casts: map[string]string{"number": "cast({0} as double)", "text": "cast({0} as string)", "date": "cast({0} as date)"},
		extract: map[string]string{
			"second":  "second({0})", // the other one has the fractions
			"weekday": "(weekday({0}) + 1)",
		},
		// timestampdiff counts whole months, and not the changes of month.
		diffs:    map[string]string{"": "timestampdiff({2}, date_trunc('{2}', cast({1} as date)), date_trunc('{2}', cast({0} as date)))"},
		adds:     map[string]string{"": "cast(timestampadd({2}, cast(round({1}) as int), {0}) as date)"},
		position: "instr({0}, {1})",
		// An average and a division have the decimals of their numbers, and few more.
		aggregates: map[model.Aggregation]string{model.Avg: "avg(cast({0} as double))"},
		quantile:   "percentile({0}, {1})",
		divide:     "case when {1} = 0 then null else (cast({0} as double) / {1}) end",
		modulo:     fmt.Sprintf(guardedModulo, "decimal(38, 8)"),
		concat:     "concat(",
		like:       "like",
		ignoreCase: "ilike",
		typedDates: true,
		// A window without an order is refused, and any will do.
		windowOrder: " order by null",
	},
	Vertica: {
		name:      Vertica,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "cast({0} as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
			"hour":    "cast(date_trunc('hour', {0}) as timestamp)",
			DayOfWeek: "cast(extract(isodow from {0}) as integer)",
		},
		// A text without a size has 80 letters.
		casts: map[string]string{"number": "cast({0} as numeric(38, 8))", "text": "cast({0} as varchar(65000))", "date": "cast({0} as date)"},
		extract: map[string]string{
			"second": "floor(extract(second from {0}))", "week": "extract(isoweek from {0})", "weekday": "extract(isodow from {0})",
		},
		diffs: map[string]string{"": "datediff('{2}', cast({1} as date), cast({0} as date))"},
		// As in Oracle, the last day of a month would go to the last one of another.
		adds: map[string]string{
			"": "cast(timestampadd({2}, cast(round({1}) as integer), {0}) as date)", "month": verticaMonths, "quarter": verticaMonths, "year": verticaMonths,
		},
		position: "strpos({0}, {1})",
		functions: map[string]string{
			"left": "left({0}, cast({1} as integer))", "right": "right({0}, cast({1} as integer))",
			"log10": "case when {0} > 0 then log({0}) end",
		},
		divide: "case when {1} = 0 then null else (cast({0} as float) / {1}) end",
		modulo: fmt.Sprintf(guardedModulo, "numeric(38, 8)"),
		concat: " || ",
		// Of one row they are not a number, and in the others nothing.
		aggregates: map[model.Aggregation]string{
			model.StdDev:   "case when count({0}) > 1 then stddev_samp({0}) end",
			model.Variance: "case when count({0}) > 1 then var_samp({0}) end",
		},
		// It has percentiles only as windows, and one of each row is not one of a group.
		like:           "like",
		ignoreCase:     "ilike",
		likeEscape:     ` escape '\'`,
		placeNulls:     true,
		ordersByNumber: true,
	},
	// Only __time is a date by itself. The others are texts or numbers, that a model reads as one.
	Druid: {
		name:      Druid,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "cast(date_trunc('day', cast({0} as timestamp)) as date)",
			"week":    "cast(date_trunc('week', cast({0} as timestamp)) as date)",
			"month":   "cast(date_trunc('month', cast({0} as timestamp)) as date)",
			"quarter": "cast(date_trunc('quarter', cast({0} as timestamp)) as date)",
			"year":    "cast(date_trunc('year', cast({0} as timestamp)) as date)",
			"hour":    "date_trunc('hour', cast({0} as timestamp))",
			DayOfWeek: "extract(isodow from {0})",
		},
		casts:   map[string]string{"number": "cast({0} as double)", "text": "cast({0} as varchar)", "date": "cast({0} as date)"},
		dayText: "time_format(cast({0} as timestamp), 'yyyy-MM-dd')",
		extract: map[string]string{"weekday": "extract(isodow from {0})"},
		// timestampdiff counts whole months, and not the changes of month.
		diffs: map[string]string{
			"": "timestampdiff({2}, date_trunc('{2}', cast({1} as timestamp)), date_trunc('{2}', cast({0} as timestamp)))",
		},
		adds:     map[string]string{"": "cast(timestampadd({2}, cast(round({1}) as integer), cast({0} as timestamp)) as date)"},
		position: "strpos({0}, {1})",
		functions: map[string]string{
			"length": "char_length({0})",
			"sign":   "case when {0} > 0 then 1 when {0} < 0 then -1 when {0} = 0 then 0 end",
			// A part of a text that is in the question has the length of the whole, with blanks.
			"substr":  "substr(cast({0} as varchar), {1}, {2})",
			"substr2": "substr(cast({0} as varchar), {1})",
		},
		aggregates: map[model.Aggregation]string{
			model.Avg: "avg(cast({0} as double))",
			// Beside a count of what is distinct, it says that a count of no rows is empty.
			model.Count: "coalesce(sum(case when {0} is not null then 1 end), 0)",
		},
		// Its own are guesses, and need an extension.
		spreads: map[model.Aggregation]string{
			model.StdDev:   "case when count({0}) > 1 then sqrt(sum(({0} - {3}) * ({0} - {3})) / (count({0}) - 1)) end",
			model.Variance: "case when count({0}) > 1 then sum(({0} - {3}) * ({0} - {3})) / (count({0}) - 1) end",
		},
		divide:         "case when {1} = 0 then null else (cast({0} as double) / {1}) end",
		modulo:         "case when {1} = 0 then null else mod(cast({0} as double), cast({1} as double)) end",
		concat:         " || ",
		like:           "like",
		ignoreCase:     "like",
		lowered:        true,
		likeEscape:     ` escape '\'`,
		truth:          []fragment{raw("1"), raw("0")},
		placeNulls:     true,
		typedDates:     true,
		ordersByNumber: true,
	},
	// SAP ASE, which SQL Server came from.
	Sybase: {
		name:   Sybase,
		quotes: [2]string{"[", "]"},
		escape: strings.NewReplacer("]", "]]"),

		noFullJoin: true,

		buckets: map[string]string{
			"day": "cast({0} as date)",
			// 1900-01-01 was a Monday.
			"week":    "cast(dateadd(day, -(datediff(day, '19000101', {0}) % 7), cast({0} as date)) as date)",
			"month":   "cast(dateadd(month, datediff(month, '19000101', {0}), '19000101') as date)",
			"quarter": "cast(dateadd(quarter, datediff(quarter, '19000101', {0}), '19000101') as date)",
			"year":    "cast(dateadd(year, datediff(year, '19000101', {0}), '19000101') as date)",
			"hour":    "dateadd(hour, datepart(hour, {0}), cast(cast({0} as date) as datetime))",
			DayOfWeek: "((datediff(day, '19000101', {0}) % 7 + 7) % 7 + 1)",
		},
		// A text without a size has 30 letters, and one that is too long does not fit in a group.
		casts:   map[string]string{"number": "cast({0} as decimal(32, 8))", "text": "cast({0} as varchar(1000))", "date": "cast({0} as date)"},
		dayText: "convert(char(10), {0}, 23)",
		extract: map[string]string{
			"": "datepart({1}, {0})", "week": "datepart(calweekofyear, {0})",
			"weekday": "((datediff(day, '19000101', {0}) % 7 + 7) % 7 + 1)",
		},
		adds:     map[string]string{"": "dateadd({2}, cast(round({1}, 0) as int), {0})"},
		position: "charindex({1}, {0})",
		diffs:    map[string]string{"": "datediff({2}, {1}, {0})"},
		divide:   guardedIntegerDivision,
		ratio:    "case when {1} = 0 then null else (cast({0} as float) / {1}) end",
		// As in SQL Server, what comes out of an int is one.
		aggregates: map[model.Aggregation]string{
			model.Sum: "sum({0} + cast(0 as bigint))", model.Avg: "avg({0} + 0.0)",
			model.Count: "count_big({0})", model.CountDistinct: "count_big(distinct {0})",
		},
		// % is only for whole numbers.
		modulo:    "case when {1} = 0 then null else ({0} - {1} * cast(cast({0} as float) / {1} as bigint)) end",
		concat:    " + ",
		joinsNull: true,
		functions: map[string]string{
			"ceil":    "ceiling({0})",
			"length":  "char_length({0})",
			"round":   "round({0}, 0)",
			"trim":    "ltrim(rtrim({0}))",
			"substr2": "substring({0}, {1}, char_length({0}))",
			"substr":  "substring({0}, {1}, {2})",
			"replace": "str_replace({0}, {1}, {2})",
			"ln":      "case when {0} > 0 then log({0}) end",
			"power": "case when {0} > 0 or {0} = 0 and {1} >= 0 or {0} < 0 and {1} = floor({1}) " +
				"then power(cast({0} as float), {1}) end",
		},
		like:       "like",
		ignoreCase: "like",
		lowered:    true,
		likeEscape: ` escape '\'`,
		wildcards:  strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `[`, `\[`),
		truth:      []fragment{raw("1"), raw("0")},
	},
	Trino: {
		name:      Trino,
		wildcards: likeWildcards,
		quotes:    doubleQuotes,
		escape:    strings.NewReplacer(`"`, `""`),
		buckets: map[string]string{
			"day":     "cast({0} as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
			"hour":    "cast(date_trunc('hour', {0}) as timestamp)",
			DayOfWeek: "day_of_week({0})",
		},
		// The decimals of a product are the ones of its two numbers, and more than 38 are an error.
		casts:   map[string]string{"number": "cast({0} as double)", "text": "cast({0} as varchar)", "date": "cast({0} as date)"},
		extract: map[string]string{"weekday": "day_of_week({0})"},
		// date_diff counts whole months, and not the changes of month.
		diffs:    map[string]string{"": "date_diff('{2}', date_trunc('{2}', cast({1} as date)), date_trunc('{2}', cast({0} as date)))"},
		adds:     map[string]string{"": "cast(date_add('{2}', cast(round({1}) as bigint), {0}) as date)"},
		position: "strpos({0}, {1})",
		functions: map[string]string{
			"left": "substr({0}, 1, {1})", "right": "substr({0}, greatest(length({0}) - {1}, 0) + 1)",
		},
		// An average and a division have the decimals of their numbers, and are rounded to them.
		aggregates: map[model.Aggregation]string{model.Avg: "avg(cast({0} as double))"},
		divide:     "case when {1} = 0 then null else (cast({0} as double) / {1}) end",
		modulo:     fmt.Sprintf(guardedModulo, "decimal(38, 8)"),
		concat:     " || ",
		like:       "like",
		ignoreCase: "like",
		lowered:    true,
		likeEscape: ` escape '\'`,
		placeNulls: true,
		typedDates: true,
	},
}

// These serve the SQL of the others: Trino, Spark, and the DuckDB of the lake.
func init() {
	dialects[MotherDuck] = dialects[Lake]
	dialects[Athena], dialects[Databricks] = dialects[Trino], dialects[Spark]
	// SQLite answers about the documents of MongoDB. Its moments are all in UTC, which in a file
	// of SQLite nobody knows.
	documents := *dialects[SQLite]
	documents.name = MongoDB
	dialects[MongoDB] = &documents
}

// oracleMonths moves the first day of the month, and then goes to the same day or to the last
// one that there is.
func oracleMonths(months string) string {
	first := "add_months(trunc({0}, 'MM'), " + months + ")"

	return "least(" + first + " + to_number(to_char({0}, 'DD')) - 1, last_day(" + first + "))"
}

const (
	verticaMonth  = "cast(timestampadd({2}, cast(round({1}) as integer), date_trunc('month', {0})) as date)"
	verticaMonths = "least(" + verticaMonth + " + cast(extract(day from {0}) as integer) - 1, last_day(" + verticaMonth + "))"
)

func dialectOf(engine string) (*dialect, error) {
	d, ok := dialects[engine]
	if !ok {
		return nil, fmt.Errorf("sqlgen: unknown engine %q", engine)
	}

	return d, nil
}

// quote writes a name, or a path of names such as alias and column.
func (d *dialect) quote(path ...string) string {
	quoted := make([]string, len(path))
	for i, name := range path {
		quoted[i] = d.quotes[0] + d.escape.Replace(name) + d.quotes[1]
	}

	return strings.Join(quoted, ".")
}

func (d *dialect) extractUnit(unit string, operand fragment) fragment {
	if template, ok := d.extract[unit]; ok {
		return format(template, operand)
	}
	if template, ok := d.extract[""]; ok {
		return format(template, operand, raw(unit))
	}

	return format("extract({1} from {0})", operand, raw(unit))
}

func (d *dialect) diff(unit string, end, start fragment) fragment {
	if template, ok := d.diffs[unit]; ok {
		return format(template, end, start)
	}

	return format(d.diffs[""], end, start, raw(unit))
}

func (d *dialect) add(unit string, count, day fragment) fragment {
	template, ok := d.adds[unit]
	if !ok {
		template = d.adds[""]
	}

	return format(template, day, count, raw(unit))
}

func (d *dialect) concatenate(parts []fragment) fragment {
	if strings.HasSuffix(d.concat, "(") {
		return format("{0}{1})", raw(d.concat), joinAll(parts, ", "))
	}

	if d.name == Trino { // it only joins texts
		for i, part := range parts {
			parts[i] = format(d.casts["text"], part)
		}
	}
	whole := format("({0})", joinAll(parts, d.concat))
	if !d.emptyText && !d.joinsNull {
		return whole
	}
	missing := make([]fragment, len(parts))
	for i, part := range parts {
		missing[i] = format("{0} is null", part)
	}

	return format("case when {0} then null else {1} end", joinAll(missing, " or "), whole)
}

// aliased gives a name to a table or to what is in parentheses.
func (d *dialect) aliased(from fragment, name string) fragment {
	template := "{0} as {1}"
	if d.bareAlias {
		template = "{0} {1}"
	}

	return format(template, from, raw(d.quote(name)))
}

// functions give nothing for a number they are not for, where some databases stop.
var functions = map[string]string{
	"sqrt":  "case when {0} >= 0 then sqrt({0}) end",
	"ln":    "case when {0} > 0 then ln({0}) end",
	"log10": "case when {0} > 0 then log10({0}) end",
	"power": "case when {0} > 0 or {0} = 0 and {1} >= 0 or {0} < 0 and {1} = floor({1}) then power({0}, {1}) end",
}

func (d *dialect) call(function string, args []fragment) fragment {
	name := function
	if function == "substr" && len(args) == 2 {
		name = "substr2"
	}
	if d.name == Sybase && name == "replace" && (args[2].sql == "''" || args[2].sql == "?" && args[2].args[0] == "") {
		args = []fragment{args[0], args[1], raw("null")} // an empty text is one space there
	}
	if template := cmp.Or(d.functions[name], functions[name]); template != "" {
		return format(template, args...)
	}

	return format("{0}({1})", raw(function), joinAll(args, ", "))
}

// literal is a value written in an expression.
func (d *dialect) literal(v any) fragment {
	switch d.name {
	case SQLite, MongoDB:
		if _, text := v.(string); !text {
			return numeric(v)
		}
	case PostgreSQL, Redshift, Vertica:
		// The type of a mark comes from its surroundings, and in "case when … then ? end"
		// there is nothing to tell: it would be a text, which cannot be summed.
		switch n := v.(type) {
		case int64:
			if n >= math.MinInt32 && n <= math.MaxInt32 {
				return format("cast({0} as integer)", value(v))
			}

			return format("cast({0} as bigint)", value(v))
		case float64:
			return format(d.casts["number"], value(v))
		}
	}

	return value(v)
}

// comparable is a value to compare with a number or a boolean.
func (d *dialect) comparable(v any) fragment {
	switch d.name {
	case SQLite, MongoDB:
		// It compares texts with numbers by type, so 9 would come before "10".
		return numeric(v)
	case PostgreSQL, Redshift, Vertica:
		// The mark takes the type of the column, and an integer one refuses 10.5.
		switch n := v.(type) {
		case int64:
			if n < math.MinInt32 || n > math.MaxInt32 {
				return format("cast({0} as bigint)", value(v))
			}
		case float64:
			return format(d.casts["number"], value(v))
		}
	}

	return value(v)
}

func numeric(v any) fragment { return format("cast({0} as numeric)", value(v)) }

// localTime reads a stored moment, which is in UTC, on the clocks of a zone. Build only
// lets names from the list come here, so none can hold a quote.
func (d *dialect) localTime(moment fragment, zone string, now time.Time) (fragment, error) {
	switch d.name {
	case MySQL:
		// A named zone gives null when the server did not load its zone tables. The offset
		// of today is then right except across a change of clocks.
		offset, err := timezone.Offset(zone, now)
		if err != nil {
			return fragment{}, err
		}

		return format("coalesce(convert_tz({0}, 'UTC', '{1}'), convert_tz({0}, '+00:00', '{2}'))",
			moment, raw(zone), raw(offset)), nil
	case PostgreSQL:
		// Through the epoch, a timestamp counts as UTC whether or not its column has a
		// zone, and whatever the zone of the session is.
		return format("(to_timestamp(extract(epoch from {0})) at time zone '{1}')", moment, raw(zone)), nil
	case SQLServer:
		windows, ok := timezone.Windows(zone)
		if !ok {
			return fragment{}, failure.New(failure.Invalid,
				fmt.Sprintf("SQL Server has no time zone like '%s'. Choose another one for the organization.", zone),
				failure.Details("timezone", zone))
		}

		return format("(cast({0} as datetime2) at time zone 'UTC' at time zone '{1}')", moment, raw(windows)), nil
	case ClickHouse:
		return format("toTimeZone(toDateTime({0}, 'UTC'), '{1}')", moment, raw(zone)), nil
	case BigQuery:
		return format("datetime(timestamp({0}), '{1}')", moment, raw(zone)), nil
	case Snowflake:
		return format("convert_timezone('UTC', '{1}', to_timestamp_ntz({0}))", moment, raw(zone)), nil
	case Redshift:
		return format("convert_timezone('UTC', '{1}', cast({0} as timestamp))", moment, raw(zone)), nil
	case Trino:
		return format("cast(cast({0} as timestamp with time zone) at time zone '{1}' as timestamp)", moment, raw(zone)), nil
	case Spark:
		return format("from_utc_timestamp({0}, '{1}')", moment, raw(zone)), nil
	case Oracle:
		// The session is in UTC, so that is what a moment without a zone is in.
		return changesOfClocks(moment, "(cast(sys_extract_utc(cast({0} as timestamp with time zone)) as date) + ({1}) / 1440)", "timestamp '?'", zone, now)
	case Firebird:
		return changesOfClocks(moment, "dateadd(minute, {1}, cast({0} as timestamp))", "timestamp '?'", zone, now)
	case Vertica:
		// The session is in UTC.
		return format("(cast({0} as timestamptz) at time zone '{1}')", moment, raw(zone)), nil
	case Druid:
		return format("time_parse(time_format({0}, 'yyyy-MM-dd HH:mm:ss', '{1}'), 'yyyy-MM-dd HH:mm:ss')", moment, raw(zone)), nil
	case Sybase:
		return changesOfClocks(moment, "dateadd(minute, {1}, {0})", "'?'", zone, now)
	case MongoDB:
		return changesOfClocks(moment, "datetime({0}, ({1}) || ' minutes')", "'?'", zone, now)
	case Lake:
		// Through the epoch it does not matter whether the column has a zone.
		return format("timezone('{1}', to_timestamp(epoch({0})))", moment, raw(zone)), nil
	}

	// SQLite has no zone database: its 'localtime' is the zone of the server.
	return moment, nil
}
