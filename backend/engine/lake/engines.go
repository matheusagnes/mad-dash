package lake

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/engine/transport"
)

// dialect is what a database has of its own, for the ones that are not as MySQL and PostgreSQL.
type dialect struct {
	// typeOf is TypeOf.
	typeOf func(kind native) (string, bool)
	quote  *strings.Replacer // of what is inside a name
	open   string
	close  string
	// read is how a column is copied, and mark how it comes when it says where a page ended: two
	// different places never have the same text.
	read func(kind native, name string) string
	mark func(kind native, name string) string
	// param is where a mark goes back to be compared with its column, in the order of the column.
	param func(kind native) string
	// copied is the same for a value that comes from the lake, when it is not written as a mark.
	copied func(kind native) string
	// unordered is for what cannot be read in parts by, besides what no database can.
	unordered func(kind native) bool
	// free: no key is enforced, so the one that a person chooses has to be proved.
	free bool
}

func itself(_ native, name string) string { return name }

var dialects = map[string]*dialect{
	transport.SQLServer: {
		typeOf: sqlServerType, quote: strings.NewReplacer("]", "]]"), open: "[", close: "]",
		read: sqlServerCell, mark: sqlServerCell, param: sqlServerParam,
		unordered: func(kind native) bool {
			switch kind.name {
			case "text", "ntext", "xml":
				return true
			case "datetime2", "datetimeoffset":
				// The lake keeps six digits of a second, and two keys may only differ in the seventh.
				return kind.digits > 6 || kind.digits < 0
			}

			return kind.rest != "" // letters that a parameter could lose
		},
	},
	transport.ClickHouse: {
		typeOf: clickHouseType, quote: strings.NewReplacer(`\`, `\\`, "`", "\\`"), open: "`", close: "`",
		read: func(kind native, name string) string {
			switch kind.name {
			case "string":
				return "toValidUTF8(" + name + ")"
			case "fixedstring":
				return "toValidUTF8(toStringCutToZero(" + name + "))"
			}

			return name
		},
		// An hour that the clocks repeat is two hours, and only UTC tells them apart.
		mark: func(kind native, name string) string {
			if strings.HasPrefix(kind.name, "datetime") {
				return "toTimeZone(" + name + ", 'UTC')"
			}

			return name
		},
		param: func(kind native) string {
			switch kind.name {
			case "datetime":
				return "CAST(? AS DateTime('UTC'))"
			case "datetime64":
				return fmt.Sprintf("CAST(? AS DateTime64(%d, 'UTC'))", max(kind.digits, 0))
			}

			return "CAST(? AS " + kind.text + ")"
		},
		copied: castTo, free: true,
	},
	transport.BigQuery: {
		typeOf: bigQueryType, quote: strings.NewReplacer(`\`, `\\`, "`", "\\`"), open: "`", close: "`",
		read: itself, mark: itself, param: castTo, free: true,
	},
	transport.Snowflake: {
		typeOf: snowflakeType, quote: strings.NewReplacer(`"`, `""`), open: `"`, close: `"`,
		read: itself, mark: itself, param: castTo, free: true,
	},
}

// KeyIsFree tells whether a database does not enforce any key. A person says which columns tell one
// row from another, and a copy proves it.
func KeyIsFree(engine string) bool { return dialects[engine] != nil && dialects[engine].free }

// latest is the query for the last change of a table.
func (d *dialect) latest(kind native, column, table string) string {
	query := "SELECT " + d.mark(kind, "MAX("+column+")") + " FROM " + table
	if kind.name == "timestamp" && d == dialects[transport.SQLServer] || kind.name == "rowversion" {
		// What is still being written has a lower number than what was finished after.
		query += " WHERE " + column + " < MIN_ACTIVE_ROWVERSION()"
	}

	return query
}

// mark is a column that says where a page ended.
func (t *Table) mark(name string) string {
	if own := dialects[t.Engine]; own != nil {
		return own.mark(nativeOf(t.Engine, t.column(name).Native), quoted(t.Engine, name))
	}

	return quoted(t.Engine, name)
}

// copied is param for a value that comes from the lake.
func (t *Table) copied(name string) string {
	if own := dialects[t.Engine]; own != nil && own.copied != nil {
		return own.copied(nativeOf(t.Engine, t.column(name).Native))
	}

	return t.param(name)
}

func (t *Table) from() string {
	if t.Final {
		return quoted(t.Engine, t.Name) + " FINAL"
	}

	return quoted(t.Engine, t.Name)
}

// limit is what a query has after SELECT and at its end, to stop at some rows. In ClickHouse a page
// goes on until the last of the rows that are alike, or they would be lost between it and the next.
func (t *Table) limit(rows int, ordered bool) (first, last string) {
	switch number := strconv.Itoa(rows); {
	case rows <= 0:
		return "", ""
	case t.Engine == transport.SQLServer:
		return "TOP (" + number + ") ", ""
	case t.Engine == transport.ClickHouse && ordered:
		return "", " LIMIT " + number + " WITH TIES"
	default:
		return "", " LIMIT " + number
	}
}

// native is a type as a database writes it.
type native struct {
	text   string // without what only says how it is stored
	name   string // in small letters
	digits int    // or -1 when it does not say
	scale  int
	rest   string // after the size
}

var written = regexp.MustCompile(`(?s)^([a-z0-9_ ]+?)\s*(?:\(\s*(\d+)?\s*(?:,\s*(\d+))?(.*)\))?((?:\s+collate .*)?)$`)

func nativeOf(engine, text string) native {
	text = strings.TrimSpace(text)
	if engine == transport.ClickHouse {
		for {
			switch {
			case strings.HasPrefix(text, "Nullable("), strings.HasPrefix(text, "LowCardinality("):
				text = text[strings.Index(text, "(")+1 : len(text)-1]

				continue
			case strings.HasPrefix(text, "SimpleAggregateFunction("):
				if _, kind, ok := strings.Cut(text, ", "); ok {
					text = strings.TrimSuffix(kind, ")")

					continue
				}
			}

			break
		}
	}
	found := native{text: text, name: strings.ToLower(text), digits: -1}
	parts := written.FindStringSubmatch(found.name)
	if parts == nil {
		found.name, _, _ = strings.Cut(found.name, "(")
		found.name, _, _ = strings.Cut(found.name, "<")

		return found
	}
	found.name, found.rest = parts[1], strings.TrimSpace(parts[5])
	if parts[2] != "" {
		found.digits, _ = strconv.Atoi(parts[2])
	}
	found.scale, _ = strconv.Atoi(parts[3])

	return found
}

// decimal is a number that has to be exact, as far as the lake can.
func decimal(kind native, digits, scale int) string {
	if kind.digits >= 0 {
		digits, scale = kind.digits, kind.scale
	}
	if digits > 38 {
		return Double
	}

	return fmt.Sprintf("DECIMAL(%d,%d)", digits, scale)
}

func castTo(kind native) string { return "CAST(? AS " + kind.text + ")" }

func sqlServerType(kind native) (string, bool) {
	switch kind.name {
	case "bit":
		return Boolean, true
	case "tinyint", "smallint", "int":
		return Integer, true
	case "bigint", "timestamp", "rowversion": // the last two count the changes of the database
		return Bigint, true
	case "decimal", "numeric":
		return decimal(kind, 38, 10), true
	case "money":
		return "DECIMAL(19,4)", true
	case "smallmoney":
		return "DECIMAL(10,4)", true
	case "float", "real":
		return Double, true
	case "date":
		return Date, true
	case "datetime", "datetime2", "smalldatetime":
		return Timestamp, true
	case "datetimeoffset":
		return Moment, true
	case "binary", "varbinary", "image", "geography", "geometry", "hierarchyid", "sql_variant", "vector":
		return "", false
	}

	return Text, true
}

func sqlServerCell(kind native, name string) string {
	switch kind.name {
	case "timestamp", "rowversion":
		return "CAST(" + name + " AS bigint)"
	case "xml":
		return "CAST(" + name + " AS nvarchar(max))"
	}

	return name
}

// A date in a text is read as the language of the user says, unless it says its style. And a column
// of varchar has another order when it is compared with nvarchar, which is what a parameter is.
func sqlServerParam(kind native) string {
	switch kind.name {
	case "char", "varchar":
		return "CAST(? AS varchar(8000))"
	case "date":
		return "CONVERT(date, ?, 23)"
	case "datetime", "smalldatetime":
		return "CAST(CONVERT(datetime2, ?, 121) AS " + kind.name + ")"
	case "datetime2", "datetimeoffset":
		return "CONVERT(" + kind.name + ", ?, 121)"
	case "timestamp", "rowversion":
		return "CAST(CAST(? AS bigint) AS binary(8))"
	case "decimal", "numeric", "money", "smallmoney", "uniqueidentifier", "time":
		return castTo(kind)
	}

	return "?"
}

func clickHouseType(kind native) (string, bool) {
	switch kind.name {
	case "bool":
		return Boolean, true
	case "int8", "int16", "int32", "uint8", "uint16":
		return Integer, true
	case "int64", "uint32":
		return Bigint, true
	case "uint64":
		return "DECIMAL(20,0)", true
	case "int128", "int256", "uint128", "uint256", "float32", "float64", "bfloat16":
		return Double, true
	case "decimal":
		return decimal(kind, 10, 0), true
	case "date", "date32":
		return Date, true
	case "datetime", "datetime64":
		return Timestamp, true
	case "aggregatefunction", "point", "ring", "linestring", "multilinestring", "polygon", "multipolygon":
		return "", false
	}

	return Text, true
}

func bigQueryType(kind native) (string, bool) {
	switch kind.name {
	case "bool":
		return Boolean, true
	case "int64":
		return Bigint, true
	case "numeric":
		return decimal(kind, 38, 9), true
	case "bignumeric":
		return decimal(kind, 76, 38), true
	case "float64":
		return Double, true
	case "date":
		return Date, true
	case "datetime":
		return Timestamp, true
	case "timestamp":
		return Moment, true
	case "bytes", "geography":
		return "", false
	}

	return Text, true
}

func snowflakeType(kind native) (string, bool) {
	switch kind.name {
	case "boolean":
		return Boolean, true
	case "number":
		if kind.scale == 0 && kind.digits > 0 && kind.digits <= 18 {
			return Bigint, true
		}

		return decimal(kind, 38, 10), true
	case "float":
		return Double, true
	case "date":
		return Date, true
	case "timestamp_ntz":
		return Timestamp, true
	case "timestamp_ltz", "timestamp_tz":
		return Moment, true
	case "binary", "geography", "geometry", "vector":
		return "", false
	}

	return Text, true
}

// zoned is a moment as the engine reads it, where one without a zone is in UTC.
func zoned(text string) string {
	if len(text) < len(time.DateTime) {
		return text // as infinity
	}
	if at := strings.LastIndexAny(text, "+-"); at > len("2006-01-02") {
		return strings.TrimRight(text[:at], " ") + text[at:]
	}

	return text + "+00:00"
}
