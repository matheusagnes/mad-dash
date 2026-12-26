package transport

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	mongoDeep    = 5   // documents inside documents that have columns of their own
	mongoColumns = 500 // of a collection. One with a key for each day has many more names than fields
)

// mongoFields are the columns that some documents of a collection show it to have. What is
// inside of a document has the names on the way to it, as in address_city.
type mongoFields struct {
	at      time.Time
	columns []mongoColumn
	paths   map[string]int
}

type mongoColumn struct {
	name, kind string
	path       []string
}

func newMongoFields() *mongoFields {
	return &mongoFields{paths: map[string]int{}}
}

func (f *mongoFields) look(document bson.Raw) { f.inside(document, nil) }

func (f *mongoFields) inside(document bson.Raw, way []string) {
	elements, err := document.Elements()
	if err != nil {
		return
	}
	for _, element := range elements {
		key := element.Key()
		if key == "" || strings.Contains(key, ".") || strings.HasPrefix(key, "$") {
			continue // nobody can ask for a field of this name
		}
		path := append(slices.Clone(way), key)
		value := element.Value()
		if inner, ok := value.DocumentOK(); ok && len(path) < mongoDeep {
			f.inside(inner, path)
			continue
		}
		whole := strings.Join(path, ".")
		i, known := f.paths[whole]
		if !known {
			if len(f.columns) == mongoColumns {
				continue
			}
			i = len(f.columns)
			f.paths[whole] = i
			f.columns = append(f.columns, mongoColumn{path: path})
		}
		f.columns[i].kind = mongoBoth(f.columns[i].kind, mongoKind(value))
	}
}

// settle gives the names when all of the fields are known.
func (f *mongoFields) settle() {
	if _, known := f.paths["_id"]; !known && !slices.ContainsFunc(f.columns, func(c mongoColumn) bool { return c.path[0] == "_id" }) {
		f.columns = append([]mongoColumn{{path: []string{"_id"}}}, f.columns...)
	}
	// Two fields can have the same name as columns. Which one has a number after it does not
	// change with the order in which the documents come.
	order := make([]int, len(f.columns))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return slices.Compare(f.columns[a].path, f.columns[b].path) })
	taken := map[string]bool{}
	for _, i := range order {
		column := &f.columns[i]
		name := mongoIdentifier(strings.Join(column.path, "_"))
		column.name = name
		for n := 2; taken[strings.ToLower(column.name)]; n++ {
			end := "_" + strconv.Itoa(n)
			column.name = name[:min(len(name), 64-len(end))] + end
		}
		taken[strings.ToLower(column.name)] = true
		if column.kind == "" {
			column.kind = "TEXT"
		}
	}
	f.at = time.Now()
}

// mongoIdentifier is a name as the ones of the models have to be.
func mongoIdentifier(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}

		return '_'
	}, name)
	if name[0] >= '0' && name[0] <= '9' {
		name = "_" + name
	}

	return name[:min(len(name), 64)]
}

func (f *mongoFields) named(names []string) []mongoColumn {
	var columns []mongoColumn
	for _, column := range f.columns {
		if slices.Contains(names, column.name) {
			columns = append(columns, column)
		}
	}

	return columns
}

// mongoTable makes the one for some columns.
func mongoTable(name string, columns []mongoColumn) string {
	quote := catalogs[SQLite].identifier
	written := make([]string, len(columns))
	for i, column := range columns {
		written[i] = quote(column.name) + " " + column.kind
	}

	return "CREATE TABLE " + quote(name) + " (" + strings.Join(written, ", ") + ")"
}

// mongoPaths are what to ask of the documents for these columns. It refuses a field together
// with another that is inside of it.
func mongoPaths(columns []mongoColumn) bson.D {
	paths := bson.D{}
	whole := map[string]bool{}
	for _, column := range columns {
		whole[strings.Join(column.path, ".")] = true
	}
	id := false
	for _, column := range columns {
		id = id || column.path[0] == "_id"
		inOther := false
		for i := 1; i < len(column.path); i++ {
			inOther = inOther || whole[strings.Join(column.path[:i], ".")]
		}
		if !inOther {
			paths = append(paths, bson.E{Key: strings.Join(column.path, "."), Value: 1})
		}
	}
	if !id { // it comes when nobody asks
		paths = append(paths, bson.E{Key: "_id", Value: 0})
	}

	return paths
}

func mongoKind(value bson.RawValue) string {
	switch value.Type {
	case bson.TypeNull, bson.TypeUndefined:
		return ""
	case bson.TypeInt32, bson.TypeInt64:
		return "INTEGER"
	case bson.TypeDouble:
		return "REAL"
	case bson.TypeDecimal128:
		return "NUMERIC"
	case bson.TypeBoolean:
		return "BOOLEAN"
	case bson.TypeDateTime:
		// It has no type for a day without a time, which is then its first moment.
		if at := value.Time(); at.Equal(at.Truncate(24 * time.Hour)) {
			return "DATE"
		}

		return "DATETIME"
	case bson.TypeTimestamp:
		return "DATETIME"
	case bson.TypeArray, bson.TypeEmbeddedDocument:
		return "JSON"
	}

	return "TEXT"
}

// mongoBoth is a type for the values of two, as nothing makes the documents agree.
func mongoBoth(a, b string) string {
	switch {
	case a == b || b == "":
		return a
	case a == "":
		return b
	}
	for _, wider := range [][]string{{"INTEGER", "REAL", "NUMERIC"}, {"DATE", "DATETIME"}} {
		if one, other := slices.Index(wider, a), slices.Index(wider, b); one >= 0 && other >= 0 {
			return wider[max(one, other)]
		}
	}

	return "TEXT"
}

func (c mongoColumn) value(document bson.Raw) any {
	found, err := document.LookupErr(c.path...)
	if err != nil {
		return nil
	}

	cell := mongoCell(found)
	if text, ok := cell.(string); ok && c.kind == "DATE" {
		return strings.TrimSuffix(text, " 00:00:00")
	}

	return cell
}

func mongoCell(value bson.RawValue) any {
	switch value.Type {
	case bson.TypeNull, bson.TypeUndefined:
		return nil
	case bson.TypeInt32:
		return int64(value.Int32())
	case bson.TypeInt64:
		return value.Int64()
	case bson.TypeDouble:
		if number := value.Double(); !math.IsNaN(number) && !math.IsInf(number, 0) {
			return number
		}

		return nil
	case bson.TypeDecimal128:
		if text := value.Decimal128().String(); text != "NaN" && !strings.HasSuffix(text, "Infinity") {
			return text
		}

		return nil
	case bson.TypeBoolean:
		if value.Boolean() {
			return int64(1)
		}

		return int64(0)
	case bson.TypeString:
		return value.StringValue()
	case bson.TypeSymbol:
		return value.Symbol()
	case bson.TypeObjectID:
		return value.ObjectID().Hex()
	case bson.TypeDateTime:
		return mongoMoment(value.Time())
	case bson.TypeTimestamp:
		seconds, _ := value.Timestamp()

		return mongoMoment(time.Unix(int64(seconds), 0))
	case bson.TypeBinary:
		kind, bytes := value.Binary()
		text := hex.EncodeToString(bytes)
		if kind == bson.TypeBinaryUUID && len(text) == 32 {
			return text[:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:]
		}

		return text
	case bson.TypeArray, bson.TypeEmbeddedDocument:
		var written strings.Builder
		writeMongo(&written, value)

		return written.String()
	}

	return value.String()
}

// mongoMoment is as SQLite compares them, and has the thousandths only when there are some.
func mongoMoment(at time.Time) any {
	at = at.UTC()
	if at.Year() < 0 || at.Year() > 9999 {
		return nil
	}

	return at.Format("2006-01-02 15:04:05.999")
}

// writeMongo is JSON with the fields in their order.
func writeMongo(to *strings.Builder, value bson.RawValue) {
	list, isList := value.ArrayOK()
	document, isDocument := value.DocumentOK()
	if !isList && !isDocument {
		cell := mongoCell(value)
		if value.Type == bson.TypeBoolean {
			cell = value.Boolean()
		} else if text, ok := cell.(string); ok && value.Type == bson.TypeDecimal128 {
			cell = json.Number(text)
		}
		text, err := json.Marshal(cell)
		if err != nil {
			text = []byte("null")
		}
		to.Write(text)

		return
	}
	marks := "{}"
	if isList {
		marks, document = "[]", bson.Raw(list)
	}
	elements, _ := document.Elements()
	to.WriteByte(marks[0])
	for i, element := range elements {
		if i > 0 {
			to.WriteByte(',')
		}
		if isDocument {
			key, _ := json.Marshal(element.Key())
			to.Write(key)
			to.WriteByte(':')
		}
		writeMongo(to, element.Value())
	}
	to.WriteByte(marks[1])
}
