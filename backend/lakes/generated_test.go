package lakes_test

import (
	"cmp"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/tests"
	"app/transforms"
)

// query answers with SQLite, which reads the same SQL that these tests have.
func (e *engine) query(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var asked struct {
		SQL    string             `json:"sql"`
		Params []any              `json:"params"`
		Limit  int                `json:"limit"`
		Hide   []transport.Hidden `json:"hide"`
	}
	err := json.UnmarshalRead(r.Body, &asked)
	var lines []any
	e.questions++
	if err == nil && e.broken != "" && strings.Contains(asked.SQL, e.broken) {
		err = errors.New("it is broken")
	}
	if err == nil {
		lines, err = e.answer(r.PathValue("lake"), inSQLite(asked.SQL), asked.Params, asked.Hide)
	}
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		lines = []any{lake.Failure{Code: "failed", Message: err.Error()}}
	}
	for _, line := range lines {
		json.MarshalWrite(w, line)
		fmt.Fprintln(w)
	}
}

func (e *engine) answer(home, query string, params []any, hide []transport.Hidden) ([]any, error) {
	file, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	file.SetMaxOpenConns(1)
	types := map[string]string{}
	for at, rows := range e.tables {
		table, mine := strings.CutPrefix(at, home+"/")
		if !mine {
			continue
		}
		var names, places []string
		for _, field := range e.columns[at] {
			if slices.Contains(hide, transport.Hidden{Table: table, Column: field.Name}) {
				continue
			}
			names, types[field.Name] = append(names, field.Name), field.Type
			place := `"` + field.Name + `"`
			if strings.HasPrefix(field.Type, "DECIMAL") {
				place += " NUMERIC" // it comes as text, which is more than any number
			}
			places = append(places, place)
		}
		if len(names) == 0 {
			continue // all of it is hidden
		}
		if _, err := file.Exec(fmt.Sprintf(`CREATE TABLE "%s" (%s)`, table, strings.Join(places, ", "))); err != nil {
			return nil, err
		}
		for _, row := range rows {
			values := make([]any, len(names))
			for i, name := range names {
				values[i] = row[name]
			}
			if _, err := file.Exec(fmt.Sprintf(`INSERT INTO "%s" VALUES (?%s)`, table, strings.Repeat(", ?", len(names)-1)), values...); err != nil {
				return nil, err
			}
		}
	}
	rows, err := file.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	columns := make([]map[string]string, len(names))
	for i, name := range names {
		columns[i] = map[string]string{"name": name, "type": cmp.Or(types[name], "VARCHAR")}
	}
	lines := []any{columns}
	for rows.Next() {
		cells, into := make([]any, len(names)), make([]any, len(names))
		for i := range cells {
			into[i] = &cells[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		for i, cell := range cells {
			if cell != nil && strings.HasPrefix(types[names[i]], "DECIMAL") {
				cells[i] = fmt.Sprint(cell)
			}
			switch cell.(type) {
			case int64:
				if types[names[i]] == "" {
					columns[i]["type"] = "BIGINT"
				}
			case float64:
				if types[names[i]] == "" {
					columns[i]["type"] = "DOUBLE"
				}
			}
		}
		lines = append(lines, cells)
	}

	return append(lines, map[string]any{}), rows.Err()
}

const made = "/api/v1/transforms"

func refusedWith(t *testing.T, response *webtest.Response, status int, words ...string) {
	t.Helper()
	for _, word := range words {
		if response.Status != status || !strings.Contains(response.Body, word) {
			t.Errorf("got %d %s, and not %d with %s", response.Status, response.Body, status, word)
		}
	}
}

// home is the data source of the lake, which comes with the first table.
func (s *shop) home() models.DataSource {
	s.t.Helper()
	found, err := model.Query[models.DataSource]().WhereEq("organization_id", s.ana.Organization.ID).WhereEq("engine", models.LakeEngine).First(s.client.Context())
	if err != nil {
		s.t.Fatal(err)
	}

	return found
}

// recipe is a table with what each customer bought.
func (s *shop) recipe(change map[string]any) map[string]any {
	wish := map[string]any{
		"dataSourceUlid": s.home().ULID, "name": "sales", "label": "Sales", "mode": "whole", "key": []string{},
		"sql": `SELECT id, customer, total, updated_at FROM orders WHERE total IS NOT NULL`,
	}
	maps.Copy(wish, change)

	return wish
}

func (s *shop) generate(change map[string]any) models.TransformSummary {
	s.t.Helper()

	return data[models.TransformSummary](s.t, s.as(s.ana).PostJSON(made, s.recipe(change)).AssertStatus(http.StatusCreated))
}

func (s *shop) again(one models.TransformSummary, body map[string]any) models.TransformSummary {
	s.t.Helper()
	s.client.Travel(time.Minute)
	s.as(s.ana).PostJSON(made+"/"+one.ULID+"/runs", body).AssertOK()

	return s.generated(one)
}

func (s *shop) generated(one models.TransformSummary) models.TransformSummary {
	s.t.Helper()

	return data[models.TransformSummary](s.t, s.as(s.ana).Get(made+"/"+one.ULID).AssertOK())
}

func ended(one models.TransformSummary) string {
	if one.LastRun == nil {
		return "none"
	}
	if one.LastRun.Error != nil {
		return one.LastRun.Status + " " + *one.LastRun.Error
	}

	return one.LastRun.Status
}

func (s *shop) holds(table, column, want string) {
	s.t.Helper()
	if got := s.engine.has(s.ana.Organization.ULID, table, column); got != want {
		s.t.Errorf("%s has %s %q, and not %q", table, column, got, want)
	}
}

func (s *shop) row(name string) models.LakeTable {
	s.t.Helper()
	found, err := model.Query[models.LakeTable]().WhereEq("organization_id", s.ana.Organization.ID).WhereEq("name", name).First(s.client.Context())
	if err != nil {
		s.t.Fatal(err)
	}

	return found
}

// lend gives an editor the permission to make tables.
func (s *shop) lend(person tests.Person) {
	s.t.Helper()
	s.as(s.ana).PostJSON("/api/v1/organizations/current/groups", map[string]any{
		"name": "Makers", "userIds": []string{person.User.ULID}, "abilities": []string{"transforms"},
	}).AssertStatus(http.StatusCreated)
}

func TestATableIsMadeOfAnother(t *testing.T) {
	s := open(t, nil)
	orders := s.make(nil)
	sales := s.generated(s.generate(nil))
	if ended(sales) != "published" || *sales.Rows != 2 || !slices.Equal(sales.Reads, []string{"orders"}) || sales.PublishedAt == nil || len(sales.From) != 0 {
		t.Fatalf("%s: %+v", ended(sales), sales)
	}
	s.holds("sales", "customer", "Ana Bia")

	// It is a table of the lake as any other, but nobody copies it, changes its columns or takes it away there.
	if body := s.as(s.ana).Get(tables).AssertOK().Body; strings.Contains(body, `"sales"`) {
		t.Errorf("it is among the copies: %s", body)
	}
	if body := s.as(s.ana).PostJSON("/api/v1/datasources/"+s.home().ULID+"/query", map[string]any{"sql": "SELECT customer FROM sales ORDER BY 1"}).AssertOK().Body; !strings.Contains(body, `[["Ana"],["Bia"]]`) {
		t.Errorf("got %s", body)
	}

	// One made of it reads what the last one left, and nothing is taken from under it.
	top := s.generated(s.generate(map[string]any{"name": "top", "label": "Top", "sql": "SELECT customer FROM sales WHERE total > 15"}))
	if ended(top) != "published" || len(top.From) != 1 || top.From[0].ULID != sales.ULID {
		t.Fatalf("%s: %+v", ended(top), top)
	}
	s.holds("top", "customer", "Bia")
	refusedWith(t, s.as(s.ana).Delete(made+"/"+sales.ULID), http.StatusConflict, "transform.in_use")
	refusedWith(t, s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{"sql": "SELECT customer AS id FROM top"})), http.StatusUnprocessableEntity, "transform.invalid", "cycle")

	s.exec(s.source, `INSERT INTO orders (id, customer, total, updated_at) VALUES (4, 'Caio', 30, '2026-01-04 10:00:00')`)
	s.copy(orders, nil)
	s.again(sales, nil)
	s.again(top, nil)
	s.holds("top", "customer", "Bia Caio")

	s.as(s.ana).Delete(made + "/" + top.ULID).AssertNoContent()
	s.as(s.ana).Delete(made + "/" + sales.ULID).AssertNoContent()
	if !slices.Equal(s.engine.dropped, []string{"top", "sales"}) {
		t.Errorf("dropped %v", s.engine.dropped)
	}
	s.as(s.ana).Get(made + "/" + sales.ULID).AssertNotFound()
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}
}

func TestOnlyWhatChangedIsMadeAgain(t *testing.T) {
	s := open(t, nil)
	orders := s.make(nil)
	wish := map[string]any{"mode": "changed", "changedColumn": "updated_at", "overlap": 23, "key": []string{"id"}}
	sales := s.generate(wish)
	s.exec(s.source, `UPDATE orders SET customer = 'Beatriz' WHERE id = 2; UPDATE orders SET customer = 'far away' WHERE id = 1;
		INSERT INTO orders (id, customer, total, updated_at) VALUES (4, 'Caio', 30, '2026-01-04 10:00:00')`)
	s.copy(orders, map[string]any{"whole": true})
	s.engine.got = nil
	sales = s.again(sales, nil)
	// The one from more than a day before the last change stays as it was.
	s.holds("sales", "customer", "Ana Beatriz Caio")
	if got := s.engine.got; len(got) != 1 || got[0].Mode != lake.ModeUpdate || sales.LastRun.Kind != models.TransformChanged || sales.LastRun.RowsRead != 2 {
		t.Fatalf("%s: %+v", ended(sales), got)
	}
	s.again(sales, map[string]any{"whole": true})
	s.holds("sales", "customer", "Beatriz Caio far away")

	// When what is asked changes, the rows of before are of another question.
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(merged(wish, map[string]any{"sql": "SELECT id, customer, updated_at FROM orders"}))).AssertOK()
	if sales = s.generated(sales); sales.LastRun.Kind != models.TransformWhole || *sales.Rows != 4 {
		t.Errorf("%s: %+v", ended(sales), sales.LastRun)
	}
	// A new name is not another question.
	runs := s.as(s.ana).Get(made + "/" + sales.ULID + "/runs").AssertOK().Body
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(merged(wish, map[string]any{"sql": "SELECT id, customer, updated_at FROM orders", "label": "Everything", "overlap": 48}))).AssertOK()
	if after := s.as(s.ana).Get(made + "/" + sales.ULID + "/runs").AssertOK().Body; after != runs {
		t.Errorf("it was made again: %s", after)
	}

	// The engine finds that the columns are others, and all of it is made again without anybody asking.
	s.engine.refuse = []lake.Failure{{Code: lake.Changed, Message: "total is a DOUBLE"}}
	if sales = s.again(sales, nil); ended(sales) != "published" || sales.LastRun.Kind != models.TransformWhole {
		t.Errorf("%s: %+v", ended(sales), sales.LastRun)
	}
}

func merged(all ...map[string]any) map[string]any {
	one := map[string]any{}
	for _, some := range all {
		maps.Copy(one, some)
	}

	return one
}

func TestWhatATableCannotBeMadeOf(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_MAX_ROWS": "2"})
	s.exec(s.source, `DELETE FROM orders WHERE id = 3`)
	s.make(map[string]any{"mode": "whole", "columns": []any{map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "customer", "treatment": "keep"}}})
	for name, one := range map[string]struct {
		change map[string]any
		reason string
	}{
		"a name with capitals":     {map[string]any{"name": "Sales"}, "name"},
		"the name of another":      {map[string]any{"name": "orders", "sql": "SELECT 1 AS n"}, "taken"},
		"a value that nobody has":  {map[string]any{"sql": "SELECT id FROM orders WHERE id = :one"}, "params"},
		"two columns with a name":  {map[string]any{"sql": "SELECT id AS n, customer AS N FROM orders"}, "columns"},
		"a key that is not there":  {map[string]any{"sql": "SELECT id FROM orders", "key": []string{"code"}}, "missing"},
		"changes without a key":    {map[string]any{"sql": "SELECT id FROM orders", "mode": "changed", "changedColumn": "id"}, "missing"},
		"a date that is not there": {map[string]any{"sql": "SELECT id FROM orders", "mode": "changed", "changedColumn": "day", "key": []string{"id"}}, "missing"},
	} {
		response := s.as(s.ana).PostJSON(made, s.recipe(one.change))
		if response.Status != http.StatusUnprocessableEntity || !strings.Contains(response.Body, one.reason) {
			t.Errorf("%s: %d %s", name, response.Status, response.Body)
		}
	}
	if body := s.as(s.ana).PostJSON(made, s.recipe(map[string]any{"sql": "DROP TABLE orders"})).Body; !strings.Contains(body, "sql.forbidden") {
		t.Errorf("got %s", body)
	}
	if all := s.as(s.ana).Get(made).AssertOK().Body; !strings.Contains(all, `"data":[]`) {
		t.Errorf("something was left: %s", all)
	}
	refusedWith(t, s.as(s.ana).PostJSON(made, s.recipe(map[string]any{"dataSourceUlid": s.source.ULID})), http.StatusUnprocessableEntity, "transform.invalid", "engine")

	// More rows than one time may have, and never a part of them.
	few := s.generate(map[string]any{"sql": "SELECT a.id AS id, b.id AS other FROM orders AS a, orders AS b WHERE a.id <= b.id"})
	if few = s.generated(few); ended(few) != "failed transform.too_many_rows" || few.PublishedAt != nil {
		t.Errorf("%s: %+v", ended(few), few)
	}
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}
	if body := s.as(s.ana).Get(made + "/limits").AssertOK().Body; !strings.Contains(body, `"rows":2`) {
		t.Errorf("got %s", body)
	}
}

// reads tells whether somebody sees the rows of a table where the data is explored. Whoever does not
// see all of the lake cannot write SQL over it.
func (s *shop) reads(person tests.Person, table string) bool {
	s.t.Helper()

	return s.as(person).Get("/api/v1/browse/tables/preview?datasource="+s.home().ULID+"&table="+table).Status == http.StatusOK
}

// Whoever does not see where the rows came from does not see them in a table that is made of them.
func TestATableIsOnlyForWhoSeesWhatItIsMadeOf(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	open := s.database(s.ana, "Open")
	s.make(map[string]any{"dataSourceUlid": open.ULID, "label": "Open", "sourceTable": "notes", "mode": "whole", "columns": []any{map[string]any{"name": "words", "treatment": "keep"}}})
	sales := s.generate(nil)
	s.generate(map[string]any{"name": "both", "label": "Both", "sql": "SELECT customer, words FROM sales, notes"})
	free := s.generate(map[string]any{"name": "free", "label": "Free", "sql": "SELECT words FROM notes"})
	eva := s.as(s.eva)
	reads := func(table string) bool { return s.reads(s.eva, table) }

	// Without the permission nothing of this is for her, whatever she reads.
	for _, response := range []int{
		eva.Get(made).Status, eva.Get(made + "/" + free.ULID).Status, eva.PostJSON(made, s.recipe(nil)).Status, eva.Delete(made + "/" + free.ULID).Status,
		eva.PutJSON(made+"/"+free.ULID, s.recipe(nil)).Status, eva.PostJSON(made+"/"+free.ULID+"/runs", nil).Status, eva.Get(made + "/" + free.ULID + "/runs").Status,
	} {
		if response != http.StatusForbidden {
			t.Errorf("an editor without the permission got %d", response)
		}
	}
	s.lend(s.eva)
	if !reads("sales") || !reads("both") || !reads("free") {
		t.Fatal("she sees the two data sources")
	}
	eva.Get(made + "/" + sales.ULID).AssertOK()

	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	if reads("orders") || reads("sales") || reads("both") || !reads("free") {
		t.Errorf("orders %v, sales %v, both %v, free %v", reads("orders"), reads("sales"), reads("both"), reads("free"))
	}
	if schema := eva.Get("/api/v1/datasources/" + s.home().ULID + "/schema").AssertOK().Body; strings.Contains(schema, "sales") || strings.Contains(schema, "both") || !strings.Contains(schema, "free") {
		t.Errorf("got %s", schema)
	}
	// And she would read it through a table of her own.
	if status := eva.PostJSON(made, s.recipe(map[string]any{"name": "hers", "sql": "SELECT * FROM free"})).Status; status == http.StatusCreated {
		t.Error("she made a table where there are some that she may not read")
	}
	if body := eva.Get(made).AssertOK().Body; !strings.Contains(body, `"data":[]`) {
		t.Errorf("she reads the queries: %s", body)
	}
	if status := eva.Get(made + "/" + sales.ULID).Status; status == http.StatusOK {
		t.Error("she reads the query of a table that is not for her")
	}

	bia := s.as(s.bia)
	for _, status := range []int{
		bia.Get(made + "/" + sales.ULID).Status, bia.PutJSON(made+"/"+sales.ULID, s.recipe(nil)).Status, bia.Delete(made + "/" + sales.ULID).Status,
		bia.PostJSON(made+"/"+sales.ULID+"/runs", nil).Status, bia.Get(made + "/" + sales.ULID + "/runs").Status, bia.PostJSON(made, s.recipe(nil)).Status,
	} {
		if status != http.StatusNotFound {
			t.Errorf("another organization got %d", status)
		}
	}
	if body := bia.Get(made).AssertOK().Body; !strings.Contains(body, `"data":[]`) {
		t.Errorf("got %s", body)
	}
}

// Rules about rows are not copied, so a table made of what has them is for administrators only.
func TestATableDoesNotOpenRowsThatHaveRules(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	s.generate(nil)
	query := "/api/v1/datasources/" + s.home().ULID + "/query"
	s.as(s.eva).PostJSON(query, map[string]any{"sql": "SELECT * FROM sales"}).AssertOK()
	if err := model.Update(s.client.Context(), &s.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	if status := s.as(s.eva).PostJSON(query, map[string]any{"sql": "SELECT * FROM sales"}).Status; status == http.StatusOK {
		t.Error("the rules of the source are gone in the table that is made of it")
	}
	s.as(s.ana).PostJSON(query, map[string]any{"sql": "SELECT * FROM sales"}).AssertOK()
}

func TestAGeneratedTableKnowsWhatIsPersonal(t *testing.T) {
	s := open(t, nil)
	s.as(s.ana).PostJSON(tables, s.wish(map[string]any{"columns": []any{
		map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "email", "treatment": "keep", "personal": "email"}, map[string]any{"name": "updated_at", "treatment": "keep"},
	}})).AssertStatus(http.StatusCreated)
	open := func(name string) map[string]lake.Personal {
		found := map[string]lake.Personal{}
		for _, field := range s.row(name).Fields.V {
			found[field.Name] = field.Open
		}

		return found
	}
	s.generate(map[string]any{"name": "same", "label": "Same", "sql": "SELECT id, email FROM orders"})
	s.generate(map[string]any{"name": "renamed", "label": "Renamed", "sql": "SELECT id, substr(email, 1, 3) AS code FROM orders"})
	s.generate(map[string]any{"name": "without", "label": "Without", "sql": "SELECT id, 'a' AS code FROM orders"})
	s.generate(map[string]any{"name": "far", "label": "Far", "sql": "SELECT code AS other FROM renamed"})
	for name, column := range map[string]string{"same": "email", "renamed": "code", "far": "other"} {
		if found := open(name); found[column] != lake.Email || found["id"] != "" {
			t.Errorf("%s says %v", name, found)
		}
	}
	if found := open("without"); found["code"] != "" {
		t.Errorf("nothing of a person is in it, and it says %v", found)
	}
}

func TestAPersonWhoIsErasedIsNotInTheTablesMadeOfOthers(t *testing.T) {
	s := open(t, nil)
	orders := s.make(map[string]any{"columns": []any{
		map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "email", "treatment": "keep", "personal": "email"}, map[string]any{"name": "customer", "treatment": "keep"},
		map[string]any{"name": "total", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"},
	}})
	sales := s.generate(map[string]any{"mode": "changed", "changedColumn": "updated_at", "key": []string{"id"}})
	s.generate(map[string]any{"name": "top", "label": "Top", "sql": "SELECT customer FROM sales"})
	s.holds("top", "customer", "Ana Bia")
	s.engine.dropped = nil

	s.erase(orders, "email", "ana@example.com")
	for range 5 {
		s.wake()
	}
	// No column of these says who they are, so they were emptied before the engine looked for what is left.
	if !slices.Equal(s.engine.dropped, []string{"sales", "top"}) || s.engine.has(s.ana.Organization.ULID, "top", "customer") != "" {
		t.Errorf("dropped %v", s.engine.dropped)
	}
	s.is(orders, "published")
	if err := transforms.Tick(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	s.holds("sales", "customer", "Bia")
	s.holds("top", "customer", "Bia")
	if sales = s.generated(sales); sales.LastRun.Kind != models.TransformWhole || !sales.LastRun.Scheduled {
		t.Errorf("%s: %+v", ended(sales), sales.LastRun)
	}
}

// A column that is not copied any more is not left in the tables that were made with it.
func TestAColumnThatGoesAwayIsNotInTheTablesMadeOfIt(t *testing.T) {
	s := open(t, nil)
	column := func(name, treatment string) map[string]any {
		return map[string]any{"name": name, "treatment": treatment}
	}
	orders := s.make(map[string]any{"columns": []any{column("id", "keep"), column("customer", "keep"), column("updated_at", "keep")}})
	s.generate(map[string]any{"name": "names", "label": "Names", "sql": "SELECT customer FROM orders"})
	ids := s.generate(map[string]any{"name": "ids", "label": "Ids", "sql": "SELECT id FROM orders"})
	s.as(s.ana).PutJSON(tables+"/"+orders.ULID, s.wish(map[string]any{"columns": []any{column("id", "keep"), column("customer", "leave_out"), column("updated_at", "keep")}})).AssertOK()
	s.copy(orders, nil)
	if err := transforms.Tick(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	if s.engine.has(s.ana.Organization.ULID, "names", "customer") != "" {
		t.Error("the names are still in a table that was made of them")
	}
	s.holds("ids", "id", "1 2 3")
	if ids = s.generated(ids); ended(ids) != "published" {
		t.Errorf("%s", ended(ids))
	}
}

// The codes of the rows that did not change would be the ones of the other key.
func TestATableOfCodesIsMadeAgainWithAnotherKey(t *testing.T) {
	s := open(t, nil)
	orders := s.make(nil)
	sales := s.generate(map[string]any{"mode": "changed", "changedColumn": "updated_at", "key": []string{"id"}, "sql": "SELECT id, cpf, updated_at FROM orders"})
	before := s.engine.has(s.ana.Organization.ULID, "sales", "cpf")
	settings := &services.From(s.client.Context()).Settings
	settings.PreviousKeys, settings.Key = []string{settings.Key}, "another"
	s.copy(orders, nil)
	sales = s.again(sales, nil)
	after := s.engine.has(s.ana.Organization.ULID, "sales", "cpf")
	if sales.LastRun.Kind != models.TransformWhole || after == before || after != s.engine.has(s.ana.Organization.ULID, "orders", "cpf") {
		t.Errorf("%s %s: before %s, after %s", ended(sales), sales.LastRun.Kind, before, after)
	}
}

func TestATableIsMadeOfAQuestion(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	home := s.home()
	dataset := data[struct {
		ULID string `json:"ulid"`
	}](t, s.as(s.ana).PostJSON("/api/v1/datasets", map[string]any{"name": "Orders", "dataSourceUlid": home.ULID, "definition": map[string]any{
		"primary": "o", "tables": []any{map[string]any{"alias": "o", "name": "orders"}},
		"fields": []any{
			map[string]any{"name": "customer", "type": "string", "table": "o", "column": "customer"}, map[string]any{"name": "total", "type": "number", "table": "o", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "bought", "agg": "sum", "field": "total"}},
	}}).AssertStatus(http.StatusCreated))
	wish := s.recipe(map[string]any{"datasetUlid": dataset.ULID, "question": map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "customer"}}, "metrics": []string{"bought"},
			"filters": []any{map[string]any{"field": "total", "op": "<", "value": 15}},
		}, "display": map[string]any{"type": "table"},
	}})
	delete(wish, "sql")
	sales := data[models.TransformSummary](t, s.as(s.ana).PostJSON(made, wish).AssertStatus(http.StatusCreated))
	if sales = s.generated(sales); ended(sales) != "published" || sales.DatasetULID == nil || *sales.DatasetULID != dataset.ULID || sales.Question == nil {
		t.Fatalf("%s: %+v", ended(sales), sales)
	}
	s.holds("sales", "customer", "Ana")
	s.holds("sales", "bought", "10.5")

	// The studio counts the rows of a question with one more step over its answer.
	counting := s.as(s.ana).PostJSON("/api/v1/widgets/preview", map[string]any{"kind": "model", "datasetUlid": dataset.ULID, "reading": map[string]any{"size": 1}, "spec": map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "customer"}}, "metrics": []string{"bought"}, "filters": []any{}, "orderBy": []any{},
			"steps": []any{map[string]any{
				"dimensions": []any{}, "metrics": []string{"n"}, "measures": []any{map[string]any{"name": "n", "label": "n", "agg": "count", "field": "*"}}, "filters": []any{}, "orderBy": []any{},
			}},
		}, "display": map[string]any{"type": "table"},
	}}).AssertOK().Body
	if !strings.Contains(counting, `"rows":[{"n":3}]`) {
		t.Errorf("got %s", counting)
	}
}
