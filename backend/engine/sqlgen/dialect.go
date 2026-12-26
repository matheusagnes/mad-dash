package sqlgen

import (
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
)

// Engines lists the databases a query can be written for.
func Engines() []string {
	return []string{MySQL, PostgreSQL, SQLite, SQLServer, ClickHouse, BigQuery, Snowflake}
}

// dialect is how one database spells what the others spell differently. In the templates
// {0}, {1}... are the operands.
type dialect struct {
	name string
	// quotes open and close an identifier. escape makes the closing one, and a
	// backslash where the database reads it, part of the name.
	quotes [2]string
	escape *strings.Replacer

	// buckets start a day, week (on Monday), month, quarter or year, always as a date.
	buckets map[string]string
	casts   map[string]string
	extract map[string]string // "" for a unit without its own template
	// diffs count the calendar limits between {1} and {0}.
	diffs map[string]string
	// divide gives null for a zero divisor, and never cuts the decimals of integers.
	divide string
	// ratio is divide for two metrics, where its decimals would be few: a third of the orders
	// is 0.3333 for MySQL. Empty for the same.
	ratio string
	// modulo also gives null for a zero divisor.
	modulo string
	// aggregates replaces the usual functions that put rows together.
	aggregates map[model.Aggregation]string
	concat     string // between the parts, or the function when it ends in (
	// functions that are not spelled name(arguments).
	functions map[string]string

	like       string // as the database compares by default
	ignoreCase string // for the search of a filter
	likeEscape string // after the pattern, where a backslash does not escape by itself
	wildcards  *strings.Replacer

	// placeNulls: the query has to say that null is below every value, as it is in the
	// others. Otherwise a "top 10" starts with the groups that have nothing.
	placeNulls bool

	windowOrder string
	// windowsByAlias: the values of marks inside over (...) are lost, so what has marks
	// is named by its alias in the same SELECT.
	windowsByAlias bool
	// strictBranches: a decimal and a float cannot be results of the same case.
	strictBranches bool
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
		name:      MySQL,
		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "``"),
		buckets: map[string]string{
			"day":     "date({0})",
			"week":    "date_sub(date({0}), interval weekday({0}) day)",
			"month":   "date(date_format({0}, '%Y-%m-01'))",
			"quarter": "date_add(makedate(year({0}), 1), interval (quarter({0}) - 1) quarter)",
			"year":    "makedate(year({0}), 1)",
		},
		// A decimal without precision has no decimals.
		casts: map[string]string{"number": "cast({0} as decimal(32, 8))", "text": "cast({0} as char)", "date": "cast({0} as date)"},
		// year() is unsigned: 2024 - 2025 would be an error.
		diffs: map[string]string{
			"day":   "datediff({0}, {1})",
			"month": "period_diff(extract(year_month from {0}), extract(year_month from {1}))",
			"year":  "(extract(year from {0}) - extract(year from {1}))",
		},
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
			"day":     "cast(date_trunc('day', {0}) as date)",
			"week":    "cast(date_trunc('week', {0}) as date)",
			"month":   "cast(date_trunc('month', {0}) as date)",
			"quarter": "cast(date_trunc('quarter', {0}) as date)",
			"year":    "cast(date_trunc('year', {0}) as date)",
		},
		casts:   map[string]string{"number": "cast({0} as numeric)", "text": "cast({0} as text)", "date": "cast({0} as date)"},
		extract: map[string]string{"second": "floor(extract(second from {0}))"}, // it has a fraction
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
		},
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
		// The functions of these names are optional when SQLite is built.
		functions: map[string]string{
			"floor": "(cast({0} as integer) - (case when {0} < cast({0} as integer) then 1 else 0 end))",
			"ceil":  "(cast({0} as integer) + (case when {0} > cast({0} as integer) then 1 else 0 end))",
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
		},
		casts:   map[string]string{"number": "cast({0} as decimal(32, 8))", "text": "cast({0} as nvarchar(max))", "date": "cast({0} as date)"},
		extract: map[string]string{"": "datepart({1}, {0})"},
		diffs:   map[string]string{"": "datediff({2}, {1}, {0})"},
		divide:  guardedIntegerDivision,
		ratio:   "case when {1} = 0 then null else (cast({0} as float) / {1}) end",
		// The sum, the average and the count of an int are an int: 1.5 is 1, and more than
		// 2,147,483,647 is an error. Adding zero, unlike multiplying by one, takes no decimals
		// from a decimal(38, x).
		aggregates: map[model.Aggregation]string{
			model.Sum: "sum({0} + cast(0 as bigint))", model.Avg: "avg({0} + 0.0)",
			model.Count: "count_big({0})", model.CountDistinct: "count_big(distinct {0})",
		},
		modulo: fmt.Sprintf(guardedModulo, "decimal(32, 8)"),
		concat: " + ", // concat() reads null as an empty text
		functions: map[string]string{
			"ceil":    "ceiling({0})",
			"length":  "len({0})",
			"round":   "round({0}, 0)",
			"substr2": "substring({0}, {1}, len({0}))",
			"substr":  "substring({0}, {1}, {2})",
		},
		like:       "like",
		ignoreCase: "like",
		likeEscape: ` escape '\'`,
		wildcards:  strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `[`, `\[`),
		// The order is mandatory, and any row of a partition will do.
		windowOrder: " order by (select null)",
	},
	ClickHouse: {
		name:      ClickHouse,
		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "``", `\`, `\\`),
		buckets: map[string]string{
			"day":     "toDate({0})",
			"week":    "toStartOfWeek({0}, 1)", // without the 1 it starts on Sunday
			"month":   "toStartOfMonth({0})",
			"quarter": "toStartOfQuarter({0})",
			"year":    "toStartOfYear({0})",
		},
		// A type that is not Nullable refuses null.
		casts: map[string]string{
			"number": "cast({0} as Nullable(Decimal(32, 8)))", "text": "cast({0} as Nullable(String))", "date": "cast({0} as Nullable(Date))",
		},
		extract: map[string]string{
			"year": "toYear({0})", "quarter": "toQuarter({0})", "month": "toMonth({0})", "day": "toDayOfMonth({0})",
			"hour": "toHour({0})", "minute": "toMinute({0})", "second": "toSecond({0})",
		},
		diffs: map[string]string{"": "dateDiff('{2}', toDate32({1}), toDate32({0}))"}, // it does not read texts
		// A decimal divided is cut to its own number of decimals.
		divide:         "case when {1} = 0 then null else (toFloat64({0}) / toFloat64({1})) end",
		modulo:         fmt.Sprintf(guardedModulo, "Nullable(Decimal(32, 8))"),
		concat:         "concat(",
		functions:      map[string]string{"length": "char_length({0})"}, // length counts bytes
		like:           "like",
		ignoreCase:     "ilike",
		placeNulls:     true,
		windowsByAlias: true,
		strictBranches: true,
		float:          "cast({0} as Nullable(Float64))",
	},
	BigQuery: {
		name:      BigQuery,
		wildcards: likeWildcards,
		quotes:    backticks,
		escape:    strings.NewReplacer("`", "\\`", `\`, `\\`),
		buckets: map[string]string{
			"day":     "date({0})",
			"week":    "date_trunc(date({0}), week(monday))", // week alone starts on Sunday
			"month":   "date_trunc(date({0}), month)",
			"quarter": "date_trunc(date({0}), quarter)",
			"year":    "date_trunc(date({0}), year)",
		},
		casts:  map[string]string{"number": "cast({0} as numeric)", "text": "cast({0} as string)", "date": "cast({0} as date)"},
		diffs:  map[string]string{"": "date_diff(date({0}), date({1}), {2})"},
		divide: "safe_divide({0}, {1})",
		ratio:  "safe_divide(cast({0} as float64), {1})",
		modulo: "case when {1} = 0 then null else mod(cast({0} as numeric), cast({1} as numeric)) end",
		concat: "concat(",
		like:   "like",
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
		},
		casts:      map[string]string{"number": "cast({0} as number(38, 8))", "text": "cast({0} as varchar)", "date": "cast({0} as date)"},
		diffs:      map[string]string{"": "datediff('{2}', {1}, {0})"},
		divide:     guardedDivision, // div0 answers 0, not null
		ratio:      "case when {1} = 0 then null else (cast({0} as double) / {1}) end",
		modulo:     fmt.Sprintf(guardedModulo, "number(38, 8)"),
		concat:     "concat(",
		like:       "like",
		ignoreCase: "ilike",
		likeEscape: ` escape '\\'`,
		placeNulls: true,
	},
}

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

func (d *dialect) concatenate(parts []fragment) fragment {
	if strings.HasSuffix(d.concat, "(") {
		return format("{0}{1})", raw(d.concat), joinAll(parts, ", "))
	}

	return format("({0})", joinAll(parts, d.concat))
}

func (d *dialect) call(function string, args []fragment) fragment {
	name := function
	if function == "substr" && len(args) == 2 {
		name = "substr2"
	}
	if template, ok := d.functions[name]; ok {
		return format(template, args...)
	}

	return format("{0}({1})", raw(function), joinAll(args, ", "))
}

// literal is a value written in an expression.
func (d *dialect) literal(v any) fragment {
	switch d.name {
	case SQLite:
		if _, text := v.(string); !text {
			return numeric(v)
		}
	case PostgreSQL:
		// The type of a mark comes from its surroundings, and in "case when … then ? end"
		// there is nothing to tell: it would be a text, which cannot be summed.
		switch n := v.(type) {
		case int64:
			if n >= math.MinInt32 && n <= math.MaxInt32 {
				return format("cast({0} as integer)", value(v))
			}

			return format("cast({0} as bigint)", value(v))
		case float64:
			return numeric(v)
		}
	}

	return value(v)
}

// comparable is a value to compare with a number or a boolean.
func (d *dialect) comparable(v any) fragment {
	switch d.name {
	case SQLite:
		// It compares texts with numbers by type, so 9 would come before "10".
		return numeric(v)
	case PostgreSQL:
		// The mark takes the type of the column, and an integer one refuses 10.5.
		switch n := v.(type) {
		case int64:
			if n < math.MinInt32 || n > math.MaxInt32 {
				return format("cast({0} as bigint)", value(v))
			}
		case float64:
			return numeric(v)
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
	}

	// SQLite has no zone database: its 'localtime' is the zone of the server.
	return moment, nil
}
