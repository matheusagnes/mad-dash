package sqlgen

import (
	"strconv"
	"strings"

	"app/engine/failure"
	"app/engine/model"
)

// reading is how a database reads what its types do not say.
type reading struct {
	// moment reads "2026-12-31 23:59:59", and epoch a whole number of seconds since 1970, both
	// without a zone.
	moment, epoch string
	// inside gives as text the value {0} at a path of a document, or null. Each database writes a
	// path in its own way.
	inside string
	path   func(keys []string) string
}

func quotedKeys(before, open, end, between string) func([]string) string {
	return func(keys []string) string { return before + open + strings.Join(keys, end+between+open) + end }
}

var (
	dottedPath  = quotedKeys(`$.`, `"`, `"`, `.`) // $."a"."b"
	listedPath  = quotedKeys(``, `'`, `'`, `, `)  // 'a', 'b'
	bracketPath = quotedKeys(`$`, `["`, `"]`, ``) // $["a"]["b"]
	intervals   = `(timestamp '1970-01-01' + cast({0} as bigint) * interval '1 second')`
	// SQLite answers about the documents of MongoDB, and reads the text of the ones inside.
	ofSQLite = reading{"datetime({0})", "datetime(cast({0} as integer), 'unixepoch')", "json_extract({0}, '{1}')", dottedPath}
	readings = map[string]reading{
		MySQL: {
			"cast({0} as datetime)", "timestampadd(second, {0}, cast('1970-01-01' as datetime))",
			"case when json_type(json_extract({0}, '{1}')) = 'NULL' then null else json_unquote(json_extract({0}, '{1}')) end", dottedPath,
		},
		PostgreSQL: {"cast({0} as timestamp)", intervals, "jsonb_extract_path_text(cast({0} as jsonb), {1})", listedPath},
		Redshift:   {"cast({0} as timestamp)", intervals, "nullif(json_extract_path_text({0}, {1}, true), '')", listedPath},
		SQLite:     ofSQLite, MongoDB: ofSQLite,
		SQLServer: {
			"cast({0} as datetime2)",
			"dateadd(second, cast({0} as bigint) % 86400, dateadd(day, cast({0} as bigint) / 86400, cast('1970-01-01' as datetime2)))",
			"json_value({0}, '{1}')", dottedPath,
		},
		ClickHouse: {
			"toDateTime({0}, 'UTC')", "toDateTime(toInt64({0}), 'UTC')",
			"JSONExtract(ifNull({0}, ''), {1}, 'Nullable(String)')", listedPath,
		},
		BigQuery: {"cast({0} as datetime)", "datetime(timestamp_seconds(cast({0} as int64)))", "json_value({0}, '{1}')", dottedPath},
		Snowflake: {
			"cast({0} as timestamp_ntz)", "to_timestamp_ntz(cast({0} as integer))",
			"cast(get_path(parse_json(to_varchar({0})), '{1}') as varchar)", quotedKeys(``, `"`, `"`, `.`),
		},
		Oracle:   {"to_date({0}, 'YYYY-MM-DD HH24:MI:SS')", "(date '1970-01-01' + {0} / 86400)", "json_value({0}, '{1}')", dottedPath},
		Firebird: {"cast({0} as timestamp)", "dateadd(second, cast({0} as bigint), cast('1970-01-01 00:00:00' as timestamp))", "", nil},
		Trino: {
			"cast({0} as timestamp)", "date_add('second', cast({0} as bigint), timestamp '1970-01-01 00:00:00')",
			"json_extract_scalar({0}, '{1}')", bracketPath,
		},
		Spark: {
			"cast({0} as timestamp)", "timestamp_seconds(cast({0} as bigint))",
			`get_json_object({0}, "{1}")`, quotedKeys(`$`, `['`, `']`, ``),
		},
		Lake: {"cast({0} as timestamp)", "(timestamp '1970-01-01' + to_seconds(cast({0} as bigint)))", "json_extract_string({0}, '{1}')", dottedPath},
	}
)

func whole(n int) fragment { return raw(strconv.Itoa(n)) }

// reading gives the value of a field from the one of its column.
func (w *writer) reading(field *model.Field, column fragment) (fragment, error) {
	if field.IsColumn() {
		return column, nil
	}
	how, value := readings[w.name], column
	kind := field.Read
	if field.Path != "" {
		if how.inside == "" {
			return fragment{}, failure.New(failure.Invalid, "This database cannot read what is inside of a JSON column.",
				failure.Details("reason", "json_not_supported", "field", field.Name))
		}
		value = format(how.inside, value, raw(how.path(model.Keys(field.Path))))
		if usual := model.Readings(field.Type); kind == "" && len(usual) > 0 {
			kind = usual[0]
		}
	}
	text := format(w.casts["text"], value)

	switch kind {
	case "":
		if field.Type == model.Boolean {
			return format("case when {0} in ('true', '1') then {1} when {0} in ('false', '0') then {2} end", text, w.literal(true), w.literal(false)), nil
		}

		return value, nil
	case model.DecimalComma:
		text = w.call("replace", []fragment{w.call("replace", []fragment{text, raw("'.'"), raw("''")}), raw("','"), raw("'.'")})
		fallthrough
	case model.DecimalPoint:
		return format(w.casts["number"], format("nullif(trim({0}), '')", text)), nil
	case model.Seconds, model.Milliseconds:
		seconds := format(w.casts["number"], value)
		if kind == model.Milliseconds {
			seconds = w.call("floor", []fragment{format("({0} / 1000)", seconds)})
		}
		at := format(how.epoch, seconds)
		if field.Type == model.Date {
			return format(w.buckets["day"], at), nil
		}

		return at, nil
	}

	part := func(from, size int) fragment {
		return w.call("substr", []fragment{text, whole(from), whole(size)})
	}
	year, month, day, rest := part(1, 4), part(6, 2), part(9, 2), 12
	switch kind {
	case model.DayFirst:
		year, month, day = part(7, 4), part(4, 2), part(1, 2)
	case model.MonthFirst:
		year, month, day = part(7, 4), part(1, 2), part(4, 2)
	case model.Compact:
		year, month, day, rest = part(1, 4), part(5, 2), part(7, 2), 0
	}
	dash := raw("'-'")
	date := w.concatenate([]fragment{year, dash, month, dash, day})
	// Old systems write 00/00/0000 for nothing, and spaces.
	isDate := format("{0} > '0000' and {1} between '01' and '12' and {2} between '01' and '31'", year, month, day)
	if field.Type == model.Date {
		return format("case when {0} then {1} end", isDate, format(w.casts["date"], date)), nil
	}
	midnight := format(how.moment, w.concatenate([]fragment{date, raw("' 00:00:00'")}))
	if rest == 0 {
		return format("case when {0} then {1} end", isDate, midnight), nil
	}
	// A time of another zone is nothing, and not another time.
	length, zone := w.call("length", []fragment{text}), w.call("substr", []fragment{text, whole(20), whole(20)})
	moment := format(how.moment, w.concatenate([]fragment{date, raw("' '"), part(rest, 8)}))

	return format("case when not ({0}) then null when {1} < 19 then {2} when {3} like '%+%' or {3} like '%-%' then null else {4} end",
		isDate, length, midnight, zone, moment), nil
}
