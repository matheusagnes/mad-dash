package sqlgen

import (
	"cmp"
	"strconv"
	"strings"

	"app/engine/failure"
	"app/engine/model"
)

// reading is how a database reads what its types do not say. What is not written as it should is
// null in every one of them: old systems have a "31/02/2026" or a "N/D" among a million rows.
type reading struct {
	// matches tells whether the whole text {0} is as the regular expression {1} says. The ones that
	// have none compare it with the digits of {1}, and their casts refuse a day that does not exist.
	matches  string
	noRegexp bool
	// numeric and grouped are for them too: whether {0} is a number, and one with thousands.
	numeric, grouped string

	// date reads "2026-12-31", moment "2026-12-31 23:59:59" without a zone, and number the value {0},
	// which is {1} as a text. An empty one is the cast of the dialect.
	date, moment, number string
	// epoch reads seconds since 1970, without a zone, and dayOf is the day of a moment.
	epoch, dayOf string

	// inside gives as text the value {0} at a path of a document, or null. Each database writes a
	// path in its own way.
	inside string
	path   func(keys []string) string
	isJSON func(column fragment) fragment // when a function does not tell
}

const (
	// Not the year 0000, which some databases refuse, and the 29th of February only when there is one.
	aDay = `(([0-9]{3}[1-9]|[0-9]{2}[1-9]0|[0-9][1-9]00|[1-9]000)[-]` +
		`((0[13578]|1[02])[-](0[1-9]|[12][0-9]|3[01])|(0[469]|11)[-](0[1-9]|[12][0-9]|30)|02[-](0[1-9]|1[0-9]|2[0-8]))` +
		`|([0-9]{2}(0[48]|[2468][048]|[13579][26])|(0[48]|[2468][048]|[13579][26])00)[-]02[-]29)`
	aTime = ` ([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9]`
	// No more digits than the narrowest type for numbers has.
	aNumber    = `[-+]{0,1}([0-9]{1,24}([.][0-9]{0,30}){0,1}|[.][0-9]{1,30})`
	aWithComma = `[-+]{0,1}([0-9]{1,24}|[0-9]{1,3}([.][0-9]{3}){1,7})(,[0-9]{0,30}){0,1}`
	// A column of floats may be written with an exponent.
	anEpoch = `[-+]{0,1}[0-9]{1,15}([.][0-9]{0,30}){0,1}([eE][+]{0,1}0{0,2}([0-9]|1[0-2])){0,1}`

	digitsOfADay = "[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]"
	digitsOfTime = " [0-9][0-9]:[0-9][0-9]:[0-9][0-9]"

	firstSecond, lastSecond = "-62135596800", "253402300799" // of the years 1 to 9999

	// A whole document, for a database where any other text is an error: (?1) is one more of its values
	// and (?2) one more of its texts. x7b and x7d are braces, which are places in these templates.
	verticaDocument = `^\s*(?=\x7b)(\x7b\s*(?:("(?:[^"\\\x00-\x1f]++|\\["\\/bfnrt]|\\u[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F])*+")\s*:\s*(?1)` +
		`(?:\s*,\s*(?2)\s*:\s*(?1))*+\s*)?\x7d|\x5b\s*(?:(?1)(?:\s*,\s*(?1))*+\s*)?\x5d|(?2)` +
		`|-?(?:0|[1-9][0-9]*+)(?:\.[0-9]++)?(?:[eE][-+]?[0-9]++)?|true|false|null)\s*$`
)

func quotedKeys(before, open, end, between string) func([]string) string {
	return func(keys []string) string { return before + open + strings.Join(keys, end+between+open) + end }
}

var (
	dottedPath  = quotedKeys(`$.`, `"`, `"`, `.`) // $."a"."b"
	listedPath  = quotedKeys(``, `'`, `'`, `, `)  // 'a', 'b'
	bracketPath = quotedKeys(`$`, `["`, `"]`, ``) // $["a"]["b"]
	// SQLite answers about the documents of MongoDB, and reads the text of the ones inside. It
	// makes the 3rd of March of a 31st of February.
	ofSQLite = reading{
		matches: "({0} glob '{1}' and {0} >= '0001')", noRegexp: true,
		numeric: "{0} glob '*[0-9]*' and {0} not glob '*[^-+.0-9]*' and substr({0}, 2) not glob '*[-+]*' and {0} not glob '*.*.*'",
		grouped: "{0} || ',' not glob '*[0-9][0-9][0-9][0-9]*.*' and {0} not glob '*.[0-9][0-9][0-9][0-9]*' and {0} not glob '*,*.*'" +
			" and {0} || ',' not glob '*.[^0-9]*' and {0} || ',' not glob '*.?[^0-9]*' and {0} || ',' not glob '*.??[^0-9]*'",
		date: "case when date({0}) = {0} then {0} end", moment: "case when datetime({0}) = {0} then {0} end",
		epoch:  "datetime(cast({0} as integer), 'unixepoch')",
		inside: "case when json_valid({0}) then json_extract({0}, '{1}') end", path: dottedPath,
	}
	ofPostgres = reading{
		matches: "{0} ~ '^({1})$'", moment: "cast({0} as timestamp)",
		epoch: `(timestamp '1970-01-01' + cast({0} as bigint) * interval '1 second')`,
	}
	readings = map[string]reading{
		MySQL: {
			matches: "{0} regexp '^({1})$'", moment: "cast({0} as datetime)",
			epoch: "timestampadd(second, {0}, cast('1970-01-01' as datetime))",
			inside: "case when not json_valid({0}) or json_type(json_extract({0}, '{1}')) = 'NULL' then null " +
				"else json_unquote(json_extract({0}, '{1}')) end", path: dottedPath,
		},
		PostgreSQL: {
			matches: ofPostgres.matches, moment: ofPostgres.moment, epoch: ofPostgres.epoch,
			inside: "jsonb_extract_path_text(cast({0} as jsonb), {1})", path: listedPath, isJSON: isJSON,
		},
		Redshift: {
			matches: ofPostgres.matches, moment: ofPostgres.moment, epoch: ofPostgres.epoch,
			inside: "nullif(json_extract_path_text({0}, {1}, true), '')", path: listedPath,
		},
		SQLite: ofSQLite, MongoDB: ofSQLite,
		SQLServer: {
			matches: "{0} like '{1}'", noRegexp: true,
			numeric: "{0} like '%[0-9]%'", // it would take a sign alone
			grouped: "{0} + ',' not like '%[0-9][0-9][0-9][0-9]%.%' and {0} not like '%.[0-9][0-9][0-9][0-9]%' and {0} not like '%,%.%'" +
				" and {0} + ',' not like '%.[^0-9]%' and {0} + ',' not like '%._[^0-9]%' and {0} + ',' not like '%.__[^0-9]%'",
			date: "try_cast({0} as date)", moment: "try_cast({0} as datetime2)", number: "try_cast({0} as decimal(32, 8))",
			epoch:  "dateadd(second, cast({0} as bigint) % 86400, dateadd(day, cast({0} as bigint) / 86400, cast('1970-01-01' as datetime2)))",
			inside: "case when isjson({0}) = 1 then json_value({0}, '{1}') end", path: dottedPath,
		},
		ClickHouse: {
			matches: "match({0}, '^({1})$')", number: "toDecimal128OrNull({1}, 8)",
			// It has no days before nor after, and gives the nearest one that it has.
			date:   "case when {0} >= '1900' and {0} < '2300' then toDate32OrNull({0}) end",
			moment: "case when {0} >= '1900' and {0} < '2300' then toDateTime64OrNull({0}, 0, 'UTC') end",
			epoch:  "case when {0} >= -2208988800 and {0} < 10413792000 then toDateTime64(toInt64({0}), 0, 'UTC') end",
			dayOf:  "toDate32({0})",
			inside: "JSONExtract(ifNull({0}, ''), {1}, 'Nullable(String)')", path: listedPath,
		},
		BigQuery: {
			matches: "regexp_contains({0}, '^({1})$')", number: "safe_cast({0} as numeric)",
			date: "safe_cast({0} as date)", moment: "safe_cast({0} as datetime)",
			epoch:  "datetime(timestamp_seconds(cast({0} as int64)))",
			inside: "safe.json_value({0}, '{1}')", path: dottedPath,
		},
		// It may calculate a branch that it does not give, so nothing here can fail.
		Snowflake: {
			matches: "regexp_like({0}, '{1}')", number: "try_to_decimal({1}, 38, 8)",
			date: "try_to_date({0}, 'YYYY-MM-DD')", moment: "try_to_timestamp_ntz({0}, 'YYYY-MM-DD HH24:MI:SS')",
			epoch:  "to_timestamp_ntz(cast({0} as integer))",
			inside: "cast(get_path(try_parse_json(to_varchar({0})), '{1}') as varchar)", path: quotedKeys(``, `"`, `"`, `.`),
		},
		Oracle: {
			matches: "regexp_like({0}, '^({1})$')",
			date:    "to_date({0}, 'YYYY-MM-DD')", moment: "to_timestamp({0}, 'YYYY-MM-DD HH24:MI:SS')",
			epoch:  "cast(date '1970-01-01' + {0} / 86400 as timestamp)",
			inside: "json_value({0}, '{1}')", path: dottedPath,
		},
		Firebird: {
			matches: `{0} similar to '{1}' escape '\'`, moment: "cast({0} as timestamp)",
			epoch: "dateadd(second, cast({0} as bigint), cast('1970-01-01 00:00:00' as timestamp))",
		},
		Vertica: {
			matches: "regexp_like({0}, '^({1})$')", moment: "cast({0} as timestamp)",
			epoch:  "timestampadd(second, cast({0} as integer), timestamp '1970-01-01 00:00:00')",
			inside: "maplookup(mapjsonextractor(case when regexp_like({0}, '" + verticaDocument + "') then {0} end), '{1}')", path: quotedKeys(``, ``, ``, `.`),
		},
		Druid: {
			matches: "regexp_like({0}, '^({1})$')",
			date:    "cast(time_parse({0}, 'yyyy-MM-dd') as date)", moment: "time_parse({0}, 'yyyy-MM-dd HH:mm:ss')",
			epoch: "millis_to_timestamp(cast({0} as bigint) * 1000)",
			// A column with documents has them as they are, and another one as a text.
			inside: "coalesce(json_value({0}, '{1}'), json_value(try_parse_json({0}), '{1}'))", path: quotedKeys(`$`, `[''`, `'']`, ``),
		},
		Sybase: {
			matches: "{0} like '{1}'", noRegexp: true,
			numeric: "{0} like '%[0-9]%' and {0} not like '%[^-+.0-9]%' and {0} not like '_%[-+]%' and {0} not like '%.%.%' and char_length({0}) < 25",
			grouped: "{0} + ',' not like '%[0-9][0-9][0-9][0-9]%.%' and {0} not like '%.[0-9][0-9][0-9][0-9]%' and {0} not like '%,%.%'" +
				" and {0} + ',' not like '%.[^0-9]%' and {0} + ',' not like '%._[^0-9]%' and {0} + ',' not like '%.__[^0-9]%'",
			date: "case when isdate({0}) = 1 then cast({0} as date) end", moment: "case when isdate({0}) = 1 then cast({0} as datetime) end",
			epoch: "dateadd(second, cast(cast({0} as bigint) % 86400 as int), dateadd(day, cast(cast({0} as bigint) / 86400 as int), cast('1970-01-01' as bigdatetime)))",
		},
		Trino: {
			matches: "regexp_like({0}, '^({1})$')", number: "try_cast({0} as decimal(38, 8))",
			date: "try_cast({0} as date)", moment: "try_cast({0} as timestamp)",
			epoch:  "date_add('second', cast({0} as bigint), timestamp '1970-01-01 00:00:00')",
			inside: "json_extract_scalar({0}, '{1}')", path: bracketPath,
		},
		Spark: {
			matches: "{0} rlike '^({1})$'", number: "try_cast({0} as double)",
			date: "try_cast({0} as date)", moment: "try_cast({0} as timestamp)",
			epoch:  "timestamp_seconds(cast({0} as bigint))",
			inside: `get_json_object({0}, "{1}")`, path: quotedKeys(`$`, `['`, `']`, ``),
		},
		Lake: {
			matches: "regexp_full_match({0}, '{1}')", number: "try_cast({0} as double)",
			date: "try_cast({0} as date)", moment: "try_cast({0} as timestamp)",
			epoch:  "(timestamp '1970-01-01' + to_seconds(cast({0} as bigint)))",
			inside: "case when json_valid({0}) then json_extract_string({0}, '{1}') end", path: dottedPath,
		},
	}
)

// isJSON tells whether PostgreSQL can read a document, which before version 16 has no function for
// it: a jsonb always is one, and of a text the tokens are replaced until only one value is left.
// One with more levels than that is not read.
func isJSON(column fragment) fragment {
	const levels = 8
	rest := format("cast({0} as text)", column)
	for _, token := range [][2]string{
		// It refuses to give \u0000 and half of a pair.
		{`"([^"\\\u0001-\u001f]|\\["\\/bfnrt]|\\u(?!0000|[dD][89a-fA-F])[0-9a-fA-F]{4}` +
			`|\\u[dD][89abAB][0-9a-fA-F]{2}\\u[dD][c-fC-F][0-9a-fA-F]{2})*"`, `"`},
		{`true|false|null|-?(0|[1-9][0-9]*)([.][0-9]+)?([eE][-+]?[0-9]{1,3})?`, `0`},
		{`[ \t\n\r]`, ``},
	} {
		rest = format("regexp_replace({0}, '{1}', '{2}', 'g')", rest, raw(token[0]), raw(token[1]))
	}
	for range levels {
		rest = format("regexp_replace({0}, '{1}', '0', 'g')", rest, raw(`\[(["0](,["0])*)?\]|\{(":["0](,":["0])*)?\}`))
	}

	return format(`case when pg_typeof({0}) = cast('jsonb' as regtype) then true else {1} ~ '^["0]$' end`, column, rest)
}

func whole(n int) fragment { return raw(strconv.Itoa(n)) }

// written tells whether a text is as a pattern says. In a class of Firebird a sign needs an escape,
// and version 2.5 finds nothing in a group with a count that has another count in it.
func (r *reading) written(text fragment, pattern string) fragment {
	if strings.Contains(r.matches, "similar to") {
		pattern = strings.NewReplacer("[-+]", `[\-\+]`, "[-]", `\-`, "[+]", `\+`, "{0,1}", "?", "{0,30}", "*", "{1,7}", "+").Replace(pattern)
	}

	return format(r.matches, text, raw(pattern))
}

// number reads a value that is a number written as the pattern says.
func (w *writer) readNumber(value, text fragment, pattern string) fragment {
	how := readings[w.name]
	is := format(how.numeric, text)
	if !how.noRegexp {
		is = how.written(text, pattern)
	}

	return format("case when {0} then {1} end", is, format(cmp.Or(how.number, w.casts["number"]), value, text))
}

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
		value = format(how.inside, column, raw(how.path(model.Keys(field.Path))))
		if how.isJSON != nil {
			value = format("case when {0} then {1} end", how.isJSON(column), value)
		}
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
	}
	text = w.call("trim", []fragment{text})

	switch kind {
	case model.DecimalPoint:
		return w.readNumber(text, text, aNumber), nil
	case model.DecimalComma:
		number := w.call("replace", []fragment{w.call("replace", []fragment{text, raw("'.'"), raw("''")}), raw("','"), raw("'.'")})
		if how.noRegexp {
			return format("case when "+how.grouped+" then {1} end", text, w.readNumber(number, number, "")), nil
		}

		return format("case when {0} then {1} end", how.written(text, aWithComma),
			format(cmp.Or(how.number, w.casts["number"]), number, number)), nil
	case model.Seconds, model.Milliseconds:
		seconds := w.readNumber(value, text, anEpoch)
		if kind == model.Milliseconds {
			// Of whole numbers SQLite only gives the whole part, which before 1970 is a second later.
			seconds = w.call("floor", []fragment{format("({0} / 1000.0)", seconds)})
		}
		at := format("case when {0} between "+firstSecond+" and "+lastSecond+" then {1} end", seconds, format(how.epoch, seconds))
		if field.Type == model.Date {
			return format(cmp.Or(how.dayOf, w.buckets["day"]), at), nil
		}

		return at, nil
	}

	part := func(from, size int) fragment {
		piece := w.call("substr", []fragment{text, whole(from), whole(size)})
		if w.name == Firebird { // a piece is as long as the text for it, and some of them are too long together
			return format("cast({0} as varchar(10))", piece)
		}

		return piece
	}
	dashed := func(year, month, day fragment) fragment {
		dash := raw("'-'")

		return w.concatenate([]fragment{year, dash, month, dash, day})
	}
	var date fragment
	switch kind {
	case model.ISO:
		date = part(1, 10)
	case model.DayFirst:
		date = dashed(part(7, 4), part(4, 2), part(1, 2))
	case model.MonthFirst:
		date = dashed(part(7, 4), part(1, 2), part(4, 2))
	case model.Compact:
		date = dashed(part(1, 4), part(5, 2), part(7, 2))
	}
	aDate, aMoment := aDay, aDay+aTime
	if how.noRegexp {
		aDate, aMoment = digitsOfADay, digitsOfADay+digitsOfTime
	}
	if field.Type == model.Date {
		return format("case when {0} then {1} end", how.written(date, aDate), format(cmp.Or(how.date, w.casts["date"]), date)), nil
	}
	moment := func(clock ...fragment) (is, value fragment) {
		at := w.concatenate(append([]fragment{date, raw("' '")}, clock...))

		return how.written(at, aMoment), format(how.moment, at)
	}
	midnight, itsMidnight := moment(raw("'00:00:00'"))
	if kind == model.Compact {
		return format("case when {0} then {1} end", midnight, itsMidnight), nil
	}
	minute, itsMinute := moment(part(12, 5), raw("':00'"))
	second, itsSecond := moment(part(12, 8))

	// A time of another zone is nothing, and not another time.
	return format("case when {0} = 10 then case when {1} then {2} end when {0} = 16 then case when {3} then {4} end "+
		"when {5} like '%+%' or {5} like '%-%' then null when {0} >= 19 then case when {6} then {7} end end",
		w.call("length", []fragment{text}), midnight, itsMidnight, minute, itsMinute,
		w.call("substr", []fragment{text, whole(20), whole(20)}), second, itsSecond), nil
}
