// Package lake copies the tables of the customers to files, and asks the engine of ../../lake
// to publish them. It reads a table in small parts, so that no query of it is long, and what is
// personal is hidden before anything is written to the disk.
package lake

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"app/engine/transport"
)

// The types of the lake that a column can have here, besides DECIMAL(p,s).
const (
	Boolean   = "BOOLEAN"
	Integer   = "INTEGER"
	Bigint    = "BIGINT"
	Double    = "DOUBLE"
	Text      = "VARCHAR"
	Date      = "DATE"
	Timestamp = "TIMESTAMP"
	Moment    = "TIMESTAMP WITH TIME ZONE"
)

// Column is one of a table that is copied.
type Column struct {
	Name string `json:"name"`
	// Native is the type in the database of the customer, and Type the one in the lake.
	Native string `json:"native"`
	Type   string `json:"type"`
	// Personal is what it says about a person, or empty, and Treatment what to do with it.
	Personal  Personal  `json:"personal"`
	Treatment Treatment `json:"treatment"`
	// From is what the database of the customer calls it now, when it is not Name any more.
	From string `json:"from,omitzero"`
	// Gone is for one that is not in that database any more, and that somebody chose to keep empty.
	Gone bool `json:"gone,omitzero"`
}

// Source is the name in the database of the customer.
func (c Column) Source() string { return cmp.Or(c.From, c.Name) }

// Stored is the type of what is really written, after the treatment.
func (c Column) Stored() string {
	switch c.Treatment {
	case Mask, Code:
		return Text
	}

	return c.Type
}

// Engines are the databases that can be copied.
var Engines = []string{
	transport.MySQL, transport.Postgres, transport.SQLite, transport.SQLServer, transport.ClickHouse, transport.BigQuery, transport.Snowflake,
}

var sized = regexp.MustCompile(`^([a-z ]+?)\s*(?:\((\d+)(?:\s*,\s*(\d+))?\))?(\s+unsigned)?(?:\s+zerofill)?$`)

// TypeOf is where the values of a type go, or false for what is not copied: files, images and
// shapes.
func TypeOf(engine, native string) (string, bool) {
	if own := dialects[engine]; own != nil {
		return own.typeOf(nativeOf(engine, native))
	}
	found := sized.FindStringSubmatch(strings.ToLower(strings.TrimSpace(native)))
	if found == nil {
		// enum('a','b'), set(…), character varying[] and the types that people make.
		return Text, true
	}
	name, unsigned := found[1], found[4] != ""
	digits, _ := strconv.Atoi(found[2])
	scale, _ := strconv.Atoi(found[3])
	switch name {
	case "boolean", "bool":
		return Boolean, true
	case "tinyint", "smallint", "mediumint", "year", "int2":
		return Integer, true
	case "bit":
		if engine == transport.MySQL {
			return Bigint, true
		}

		return Text, true
	case "int", "integer", "int4":
		// In SQLite an integer has any size.
		if unsigned || engine == transport.SQLite {
			return Bigint, true
		}

		return Integer, true
	case "utinyint", "usmallint":
		return Integer, true
	case "uinteger":
		return Bigint, true
	case "ubigint":
		return "DECIMAL(20,0)", true
	case "hugeint", "uhugeint": // what the lake gives for the sum of integers
		return "DECIMAL(38,0)", true
	case "bigint", "int8", "oid":
		if unsigned {
			return "DECIMAL(20,0)", true
		}

		return Bigint, true
	case "float", "double", "double precision", "real", "float4", "float8":
		return Double, true
	case "decimal", "numeric", "dec":
		switch {
		case digits > 38:
			return Double, true
		case digits == 0 && engine == transport.SQLite:
			return Double, true
		case digits == 0:
			return "DECIMAL(38,10)", true
		}

		return fmt.Sprintf("DECIMAL(%d,%d)", digits, scale), true
	case "date":
		return Date, true
	case "datetime", "timestamp", "timestamp without time zone":
		return Timestamp, true
	case "timestamp with time zone", "timestamptz":
		return Moment, true
	case "binary", "varbinary", "tinyblob", "blob", "mediumblob", "longblob", "bytea",
		"geometry", "point", "linestring", "polygon", "multipoint", "multilinestring", "multipolygon", "geometrycollection", "geomcollection", "vector":
		return "", false
	}

	return Text, true
}

// MySQL orders these by a number that nobody sees, or in another way than the text that comes
// from them.
var unordered = regexp.MustCompile(`^(enum|set|bit|time)\b`)

// CanOrder tells whether the rows can be read in parts by a column: its values have the same order
// in the database and as the text or number that comes from it.
func CanOrder(engine string, c Column) bool {
	if own := dialects[engine]; own != nil && own.unordered != nil && own.unordered(nativeOf(engine, c.Native)) {
		return false
	}
	if engine == transport.MySQL && unordered.MatchString(strings.ToLower(c.Native)) {
		return false
	}

	return c.Type != Double && c.Type != Boolean && c.Type != ""
}

// Rounded tells whether a column may have numbers with more digits than the lake keeps.
func Rounded(engine, native string) bool {
	if own := dialects[engine]; own != nil {
		kind := nativeOf(engine, native)
		stored, _ := own.typeOf(kind)

		return stored == Double && !strings.Contains(kind.name, "float") && kind.name != "real"
	}
	found := sized.FindStringSubmatch(strings.ToLower(strings.TrimSpace(native)))
	if found == nil || found[1] != "decimal" && found[1] != "numeric" && found[1] != "dec" {
		return false
	}
	digits, _ := strconv.Atoi(found[2])

	return digits > 38 || digits == 0 && engine != transport.MySQL
}

// Fits tells whether a column takes the values of another type without losing any, as the engine
// decides it (wider, in ../../../lake/engine/writer.go).
func Fits(have, comes string) bool {
	switch {
	case have == comes, have == Text, have == Bigint && comes == Integer, have == Timestamp && comes == Date,
		have == Double && (comes == Integer || comes == Bigint || strings.HasPrefix(comes, "DECIMAL")),
		have == Integer && (comes == Bigint || comes == Double), have == Date && comes == Timestamp:
		return true
	}
	var a, b, c, d int
	if _, err := fmt.Sscanf(have, "DECIMAL(%d,%d)", &a, &b); err != nil {
		return false
	}
	switch comes {
	case Integer:
		c = 10
	case Bigint:
		c = 19
	default:
		if _, err := fmt.Sscanf(comes, "DECIMAL(%d,%d)", &c, &d); err != nil {
			return false
		}
	}

	return max(a-b, c-d)+max(b, d) <= 38
}

// CanMark tells whether a column of a type can say what changed since the last time.
func CanMark(kind string) bool {
	switch kind {
	case Integer, Bigint, Date, Timestamp, Moment:
		return true
	}

	return false
}

// value is a cell as the engine reads it. What the type cannot have is empty: MySQL has the
// day 0000-00-00, and PostgreSQL has numbers that are not one.
func value(kind string, cell any) any {
	text, ok := cell.(string)
	if !ok {
		return cell
	}
	switch {
	case kind == Text:
		return strings.ToValidUTF8(text, "�")
	case kind == Date || kind == Timestamp || kind == Moment:
		if day, _, _ := strings.Cut(text, " "); strings.HasPrefix(day, "0000") || strings.HasSuffix(day, "-00") || strings.Contains(day, "-00-") {
			return nil
		}
		if kind == Moment {
			return zoned(text)
		}
	case kind == Double || strings.HasPrefix(kind, "DECIMAL"):
		if strings.Trim(text, "0123456789+-.eE") != "" {
			return nil
		}
	}

	return text
}

// quoted is a name in the SQL of a database.
func quoted(engine, name string) string {
	if own := dialects[engine]; own != nil {
		return own.open + own.quote.Replace(name) + own.close
	}
	mark := `"`
	// SQLite takes a name in double quotes that is of no column as a text, and would copy that.
	if engine == transport.MySQL || engine == transport.SQLite {
		mark = "`"
	}

	return mark + strings.ReplaceAll(name, mark, mark+mark) + mark
}

// read is the expression that gives a column. Most types come as they are.
func read(engine string, c Column) string {
	name := quoted(engine, c.Source())
	if own := dialects[engine]; own != nil {
		return own.read(nativeOf(engine, c.Native), name)
	}
	switch native := strings.ToLower(c.Native); {
	case engine == transport.MySQL && strings.HasPrefix(native, "bit"):
		return name + " + 0"
	case engine == transport.Postgres && c.Type == Text && native != "text" && !strings.HasPrefix(native, "character"):
		return "CAST(" + name + " AS text)"
	}

	return name
}

// TableName is the name in the lake for a table of a customer: small letters without accents,
// digits and _.
func TableName(name string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(name) {
		if plain, ok := accents[r]; ok {
			r = plain
		}
		if r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			r = '_'
		}
		out.WriteRune(r)
	}
	made := strings.Trim(out.String(), "_")
	if made == "" || made[0] >= '0' && made[0] <= '9' {
		made = "t_" + made
	}

	return cmp.Or(strings.TrimRight(made[:min(len(made), 60)], "_"), "t")
}

var accents = func() map[rune]rune {
	made := map[rune]rune{}
	for plain, all := range map[rune]string{'a': "áàâãäå", 'e': "éèêë", 'i': "íìîï", 'o': "óòôõö", 'u': "úùûü", 'c': "ç", 'n': "ñ"} {
		for _, r := range all {
			made[r] = plain
		}
	}

	return made
}()
