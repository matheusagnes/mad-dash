package transport

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTheSchemaOfASource(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		quote := catalogs[source.Engine].identifier
		parent, child, view := "a parent "+suffix, "b_child_"+suffix, "c_view_"+suffix
		statements := []string{
			"CREATE TABLE " + quote(parent) + " (a INTEGER NOT NULL, b INTEGER NOT NULL, label VARCHAR(20), PRIMARY KEY (a, b))",
			"CREATE TABLE " + child + " (id INTEGER PRIMARY KEY, x INTEGER, y INTEGER, price NUMERIC(10,2) NOT NULL, FOREIGN KEY (x, y) REFERENCES " + quote(parent) + " (a, b))",
			"CREATE UNIQUE INDEX i_" + suffix + " ON " + child + " (price, id)",
			"CREATE VIEW " + view + " AS SELECT id, price FROM " + child,
			"INSERT INTO " + quote(parent) + " VALUES (1, 1, 'one'), (1, 2, 'two')",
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
			found[strings.TrimSuffix(table.Name, suffix)] = strings.ReplaceAll(string(text), suffix, "")
		}

		types := map[string][3]string{
			Postgres: {"INTEGER", "CHARACTER VARYING", "NUMERIC"}, MySQL: {"INT", "VARCHAR(20)", "DECIMAL(10,2)"},
			SQLite: {"INTEGER", "VARCHAR(20)", "NUMERIC(10,2)"}, SQLServer: {"INT", "VARCHAR", "NUMERIC"},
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
