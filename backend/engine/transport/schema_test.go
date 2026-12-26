package transport

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTheSchemaOfClickHouse(t *testing.T) {
	source, ok := servers(t)["clickhouse"]
	if !ok {
		t.Skip("needs MD_TEST_CLICKHOUSE")
	}
	settings := quick
	settings.Rows = 1 // is for the queries, not for this
	pools := open(t, settings)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	run(t, pools, source, "CREATE TABLE `a b"+suffix+"` (id Int64, city LowCardinality(Nullable(String))) ENGINE = MergeTree ORDER BY id")
	run(t, pools, source, "CREATE VIEW v"+suffix+" AS SELECT id FROM `a b"+suffix+"`")
	run(t, pools, source, "INSERT INTO `a b"+suffix+"` VALUES (1, 'x'), (2, NULL)")
	t.Cleanup(func() {
		NewPools(quick).Run(context.Background(), source, "DROP VIEW v"+suffix)
		NewPools(quick).Run(context.Background(), source, "DROP TABLE `a b"+suffix+"`")
	})

	source.ReadOnly = true
	schema, err := pools.Schema(t.Context(), source, true)
	if err != nil {
		t.Fatal(err)
	}
	two := int64(2)
	id := Field{Name: "id", Type: "Int64"}
	key := id
	key.IsPrimary = true
	for _, want := range []Table{
		{Name: "a b" + suffix, Type: "table", RowCount: &two, Indexes: []Index{{Name: "ORDER BY", Columns: []string{"id"}}}, Columns: []Field{
			key, {Name: "city", Type: "LowCardinality(Nullable(String))", AllowNull: true},
		}},
		{Name: "v" + suffix, Type: "view", Indexes: []Index{}, Columns: []Field{id}},
	} {
		if !slices.ContainsFunc(schema.Tables, func(table Table) bool { return reflect.DeepEqual(table, want) }) {
			t.Errorf("%+v is not in %+v", want, schema.Tables)
		}
	}
}

func TestTheSchemaOfWhatHasFewKeys(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if !slices.Contains([]string{Redshift, Trino, Spark, Vertica}, source.Engine) {
			t.Skip("the others are in the next test")
		}
		pools := open(t, quick)
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		parent, child, view := "a_"+suffix, "b_"+suffix, "c_"+suffix
		statements := []string{
			"CREATE TABLE " + parent + " (id INTEGER, label VARCHAR(20))",
			"CREATE TABLE " + child + " (id INTEGER, parent_id INTEGER)",
			"CREATE VIEW " + view + " AS SELECT id FROM " + child,
			"INSERT INTO " + parent + " VALUES (1, 'one'), (2, 'two')",
		}
		if source.Engine == Redshift || source.Engine == Vertica {
			statements[0] = "CREATE TABLE " + parent + " (id INTEGER PRIMARY KEY, label VARCHAR(20))"
			statements[1] = "CREATE TABLE " + child + " (id INTEGER, parent_id INTEGER REFERENCES " + parent + " (id))"
		}
		for _, statement := range statements {
			run(t, pools, source, statement)
		}
		t.Cleanup(func() {
			for _, drop := range []string{"VIEW " + view, "TABLE " + child, "TABLE " + parent} {
				NewPools(quick).Run(context.Background(), source, "DROP "+drop)
			}
		})

		source.ReadOnly = true
		schema, err := pools.Schema(t.Context(), source, true)
		if err != nil {
			t.Fatal(err)
		}
		id, label := Field{Name: "id", Type: "INTEGER", AllowNull: true}, Field{Name: "label", Type: "VARCHAR(20)", AllowNull: true}
		key, other := id, Field{Name: "parent_id", Type: "INTEGER", AllowNull: true}
		var two, none *int64
		if source.Engine == Redshift {
			label.Type = "CHARACTER VARYING"
		}
		if source.Engine == Redshift || source.Engine == Vertica {
			two, none = new(int64(2)), new(int64(0))
			key.IsPrimary, key.AllowNull = true, false
			other.IsForeign, other.References = true, &Reference{parent, "id"}
		}
		if source.Engine == Spark || source.Engine == Vertica {
			label.Type, id.Type, key.Type, other.Type = "VARCHAR(20)", "INT", "INT", "INT"
		}
		for _, want := range []Table{
			{Name: parent, Type: "table", RowCount: two, Columns: []Field{key, label}, Indexes: []Index{}},
			{Name: child, Type: "table", RowCount: none, Columns: []Field{id, other}, Indexes: []Index{}},
			{Name: view, Type: "view", Columns: []Field{id}, Indexes: []Index{}},
		} {
			if !slices.ContainsFunc(schema.Tables, func(table Table) bool { return reflect.DeepEqual(table, want) }) {
				t.Errorf("%+v is not in %+v", want, schema.Tables)
			}
		}
	})
}

// lowerNames are the names in a table, and not the types.
var lowerNames = regexp.MustCompile(`"(name|column|table)":"[^"]*"|"columns":\["[^]]*\]`)

func TestTheSchemaOfASource(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		if source.Engine == ClickHouse {
			t.Skip("it has no keys, and a test of its own")
		}
		if slices.Contains([]string{Redshift, Trino, Spark, MongoDB, Druid, Vertica}, source.Engine) {
			t.Skip("they have fewer keys, and a test of their own")
		}
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		quote := catalogs[source.Engine].identifier
		parent, child, view := "a parent "+suffix, "b_child_"+suffix, "c_view_"+suffix
		statements := []string{
			"CREATE TABLE " + quote(parent) + " (a INTEGER NOT NULL, b INTEGER NOT NULL, label VARCHAR(20), PRIMARY KEY (a, b))",
			"CREATE TABLE " + child + " (id INTEGER PRIMARY KEY, x INTEGER, y INTEGER, price NUMERIC(10,2) NOT NULL, FOREIGN KEY (x, y) REFERENCES " + quote(parent) + " (a, b))",
			"CREATE UNIQUE INDEX i_" + suffix + " ON " + child + " (price, id)",
			"CREATE VIEW " + view + " AS SELECT id, price FROM " + child,
			"INSERT INTO " + quote(parent) + " VALUES (1, 1, 'one')", "INSERT INTO " + quote(parent) + " VALUES (1, 2, 'two')",
		}
		if source.Engine == Sybase { // where a column that says nothing takes no null
			statements[0] = strings.Replace(statements[0], "(20)", "(20) NULL", 1)
			statements[1] = strings.NewReplacer("id INTEGER", "id INTEGER NOT NULL", "x INTEGER, y INTEGER", "x INTEGER NULL, y INTEGER NULL").Replace(statements[1])
		}
		for _, statement := range statements {
			run(t, pools, source, statement)
		}
		t.Cleanup(func() {
			for _, drop := range []string{"VIEW " + view, "TABLE " + child, "TABLE " + quote(parent)} {
				NewPools(quick).Run(context.Background(), source, "DROP "+drop)
			}
		})

		source.ReadOnly = true
		schema, err := pools.Schema(t.Context(), source, true)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, table := range schema.Tables {
			text, err := json.Marshal(table)
			if err != nil {
				t.Fatal(err)
			}
			written := strings.ReplaceAll(strings.ReplaceAll(string(text), suffix, ""), strings.ToUpper(suffix), "")
			if source.Engine == Oracle || source.Engine == Firebird { // they write names in upper case
				written = lowerNames.ReplaceAllStringFunc(written, strings.ToLower)
			}
			found[strings.TrimSuffix(strings.ToLower(table.Name), suffix)] = written
		}

		types := map[string][3]string{
			Postgres: {"INTEGER", "CHARACTER VARYING", "NUMERIC(10,2)"}, MySQL: {"INT", "VARCHAR(20)", "DECIMAL(10,2)"},
			SQLite: {"INTEGER", "VARCHAR(20)", "NUMERIC(10,2)"}, SQLServer: {"INT", "VARCHAR", "NUMERIC(10,2)"},
			Oracle: {"NUMBER", "VARCHAR2", "NUMBER"}, Firebird: {"INTEGER", "VARCHAR", "NUMERIC"},
			Sybase: {"INT", "VARCHAR", "NUMERIC"},
		}[source.Engine]
		if strings.Contains(fmt.Sprint(found), "INT(11)") {
			types[0] = "INT(11)" // MariaDB
		}
		plain := func(name, kind string, primary, null bool) string {
			return fmt.Sprintf(`{"name":"%s","type":"%s","isPrimary":%t,"isForeign":false,"allowNull":%t,"references":null}`, name, kind, primary, null)
		}
		foreign := func(name, other string) string {
			return fmt.Sprintf(`{"name":"%s","type":"%s","isPrimary":false,"isForeign":true,"allowNull":true,"references":{"table":"a parent ","column":"%s"}}`, name, types[0], other)
		}
		// Only SQLite lets null into a primary key like this one.
		for name, want := range map[string]string{
			"a parent ": `{"name":"a parent ","type":"table","rowCount":2,"columns":[` + plain("a", types[0], true, false) + "," +
				plain("b", types[0], true, false) + "," + plain("label", types[1], false, true) + `]`,
			"b_child_": `{"name":"b_child_","type":"table","rowCount":0,"columns":[` + plain("id", types[0], true, source.Engine == SQLite) + "," +
				foreign("x", "a") + "," + foreign("y", "b") + "," + plain("price", types[2], false, false) + `]`,
			"c_view_": `{"name":"c_view_","type":"view","rowCount":null,"columns":[`,
		} {
			if !strings.HasPrefix(found[name], want) {
				t.Errorf("%s is\n%s\nwant\n%s", name, found[name], want)
			}
		}
		if want := `{"name":"i_","columns":["price","id"],"unique":true}`; !strings.Contains(found["b_child_"], want) {
			t.Errorf("the index is missing: %s", found["b_child_"])
		}
	})
}
