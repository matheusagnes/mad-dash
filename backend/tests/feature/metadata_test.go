package feature_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/catalog"
	engine "app/engine/model"
	"app/models"
	"app/tenant"
	"app/tests"
)

// known connects a source and reads its tables, and returns the URL of its metadata.
func known(t *testing.T, client *laraveltest.Client, as tests.Person) (models.DataSource, string) {
	t.Helper()
	source := connect(t, client, as, nil)
	client.WithToken(as.Token).Get("/api/v1/datasources/" + source.ULID + "/schema").AssertOK()

	return source, "/api/v1/metadata/datasources/" + source.ULID
}

func TestWhoSeesAndChangesTheNamesOfTheTables(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source, url := known(t, client, ana)
	named := map[string]any{"table": "orders", "attributes": map[string]any{"displayName": "Sales"}}
	client.WithToken(ana.Token).PutJSON(url, named).AssertOK()

	others := func(person tests.Person, status int, code string) {
		t.Helper()
		from := client.WithToken(person.Token)
		refused(t, from.Get(url+"/tables"), status, code)
		refused(t, from.Get(url+"/columns?table=orders"), status, code)
		refused(t, from.Get(url+"/orphans"), status, code)
		refused(t, from.PutJSON(url, named), status, code)
		refused(t, from.Delete(url+"?table=orders"), status, code)
		refused(t, from.Delete(url+"/orphans"), status, code)
	}
	for _, person := range []tests.Person{eva, leo} {
		contains(t, client.WithToken(person.Token).Get(url).AssertOK().Body, `"displayName":"Sales"`)
		others(person, http.StatusForbidden, "auth.forbidden")
	}
	refused(t, client.WithToken(bia.Token).Get(url), http.StatusNotFound, "resource.not_found")
	others(bia, http.StatusNotFound, "resource.not_found")

	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, client.WithToken(eva.Token).Get(url), http.StatusNotFound, "resource.not_found")
	client.WithToken(ana.Token).Get(url).AssertOK()
}

func TestEditingTheMetadataOfATable(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	_, url := known(t, client, ana)
	put := func(columns ...map[string]any) string {
		t.Helper()

		return owner.PutJSON(url, map[string]any{"table": "orders", "columns": columns}).Body
	}
	stored := func() int {
		t.Helper()
		count, err := model.Query[models.ColumnMetadata]().Count(client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return count
	}
	fingerprint := func() string {
		t.Helper()
		_, after, _ := strings.Cut(owner.Get(url).AssertOK().Body, `"fingerprint":`)

		return after
	}

	// All of it or nothing.
	contains(t, put(map[string]any{"column": "total", "displayName": "Amount"}, map[string]any{"column": "ghost"}), `"reason":"unknown_column"`)
	if stored() != 0 {
		t.Error("half of the edit went in")
	}
	// The same column twice is one edit after the other.
	contains(t, put(map[string]any{"column": "total", "displayName": "Amount"}, map[string]any{"column": "total", "hidden": true}), `"displayName":"Amount","description":null,"hidden":true`)
	before := fingerprint()
	contains(t, put(map[string]any{"column": "total", "displayName": "Value"}), `"displayName":"Value"`)
	if fingerprint() == before {
		t.Error("nobody can tell that it changed")
	}

	money := map[string]any{"currency": "BRL", "decimals": 2}
	contains(t, put(map[string]any{"column": "total", "semanticType": "currency", "formatOptions": money}), `"formatOptions":{"currency":"BRL","decimals":2}`)
	contains(t, put(map[string]any{"column": "total", "semanticType": "currency"}), `"currency":"BRL"`)
	contains(t, put(map[string]any{"column": "total", "semanticType": "percent"}), `"formatOptions":null`) // a percentage has no currency
	contains(t, put(map[string]any{"column": "total", "formatOptions": money}), `"reason":"invalid_format_options"`)
	contains(t, put(map[string]any{"column": "total", "formatOptions": map[string]any{"color": "red"}}), `"message":"formatOptions has unknown keys: color."`)
	contains(t, put(map[string]any{"column": "region", "semanticType": "currency"}), `"reason":"semantic_type_mismatch"`)

	key := func(table, column, label any) string {
		return put(map[string]any{"column": "region", "fk": map[string]any{"table": table, "keyColumn": column, "labelColumn": label}})
	}
	contains(t, key("orders", "id", "region"), `"fk":{"table":"orders","keyColumn":"id","labelColumn":"region"}`)
	contains(t, key("orders", nil, nil), `"reason":"invalid_fk"`)
	contains(t, key("ghosts", "id", nil), `"reason":"unknown_table"`)
	contains(t, key("orders", "id", "ghost"), `"message":"Unknown FK label column."`)

	// What says nothing is not kept.
	contains(t, put(
		map[string]any{"column": "total", "displayName": " ", "hidden": false, "semanticType": nil},
		map[string]any{"column": "region", "fk": nil},
	), `"columns":[]`)
	if stored() != 0 {
		t.Error("an empty row was kept")
	}
}

func TestAColumnIsReadAsWhatItHolds(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source, url := known(t, client, ana)
	put := func(column map[string]any) string {
		t.Helper()

		return owner.PutJSON(url, map[string]any{"table": "orders", "columns": []any{column}}).Body
	}
	read := func(column string, as any) string {
		t.Helper()

		return put(map[string]any{"column": column, "readAs": as})
	}

	contains(t, put(map[string]any{"column": "total", "semanticType": "percent"}), `"semanticType":"percent"`)
	contains(t, read("total", map[string]any{"type": "datetime", "read": "epoch"}), `"semanticType":null,"formatOptions":null,"readAs":{"type":"datetime","read":"epoch"}`)
	contains(t, owner.Get(url+"/columns?table=orders").AssertOK().Body, `"readAs":{"type":"datetime","read":"epoch"}`)

	stored, err := model.Query[models.BrowseTable]().WhereEq("data_source_id", source.ID).WhereEq("table_name", "orders").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithOrganization(client.Context(), &ana.Organization)
	said, err := catalog.Of(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	definition, err := said[source.ID].Define(&stored, nil, catalog.English, "")
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(definition.Fields, func(f engine.Field) bool { return f.Name == "total" })
	if at < 0 || definition.Fields[at].Type != engine.Datetime || definition.Fields[at].Read != engine.Seconds {
		t.Errorf("a model made from the table has %+v", definition.Fields)
	}

	for column, as := range map[string]map[string]any{
		"total":  {"type": "number", "read": "dmy"},
		"region": {"type": "string", "read": "iso"},
		"id":     {"type": "date"},
	} {
		contains(t, read(column, as), `"reason":"invalid_reading"`)
	}
	contains(t, read("total", nil), `"columns":[]`)
}

// SQLite keeps dates as texts, and so does a file that somebody sent.
func TestATextWithDatesIsADateUntilSomebodySaysThatItIsNot(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := explored(t, client, ana,
		"CREATE TABLE visits (id INTEGER, seen_on TEXT, left_at TEXT, order_date TEXT, told TEXT)",
		`INSERT INTO visits VALUES (1, '2026-01-31', '2026-01-31T10:00:00', '31/01/2026', '2026-01-31'),
			(2, '2026-02-01', NULL, '01/02/2026', 'soon'), (3, NULL, '2026-02-03T08:30:00', NULL, NULL)`)
	schema := "/api/v1/datasources/" + source.ULID + "/schema"
	metadata := "/api/v1/metadata/datasources/" + source.ULID
	column := func(name string) string {
		t.Helper()
		_, after, _ := strings.Cut(owner.Get(schema).AssertOK().Body, `{"name":"`+name+`"`)
		of, _, _ := strings.Cut(after, "}")

		return of
	}
	contains(t, column("seen_on"), `"readAs":{"type":"date","read":"iso"`)
	contains(t, column("left_at"), `"readAs":{"type":"datetime","read":"iso"`)
	for _, name := range []string{"id", "order_date", "told"} { // a name that sounds like a date is not one
		if of := column(name); strings.Contains(of, "readAs") {
			t.Errorf("%s is %s", name, of)
		}
	}
	contains(t, owner.Get(metadata+"/columns?table=visits").AssertOK().Body, `"found":{"type":"date","read":"iso"}`)

	ask := func() string {
		t.Helper()

		return owner.PostJSON("/api/v1/widgets/preview", map[string]any{
			"dataSourceUlid": source.ULID, "table": "visits", "kind": "model",
			"spec": map[string]any{
				"kind": "model", "display": map[string]any{"type": "table"}, "map": nil,
				"query": map[string]any{
					"dimensions": []any{map[string]any{"field": "left_at", "bucket": "month"}}, "metrics": []string{"rows"}, "orderBy": []any{map[string]any{"ref": "left_at"}},
					"filters": []any{map[string]any{"field": "left_at", "op": "is_not_null"}},
				},
			},
		}).Body
	}
	if body := ask(); !strings.Contains(body, "2026-02") || strings.Contains(body, `"error"`) {
		t.Error(body)
	}

	owner.PutJSON(metadata, map[string]any{"table": "visits", "columns": []any{
		map[string]any{"column": "left_at", "readAs": map[string]any{"type": "string", "read": ""}},
	}}).AssertOK()
	contains(t, column("left_at"), `"readAs":{"type":"string","read":""`)
	if body := ask(); !strings.Contains(body, `"error"`) { // a text has no months
		t.Error(body)
	}
	owner.PutJSON(metadata, map[string]any{"table": "visits", "columns": []any{map[string]any{"column": "left_at", "readAs": nil}}}).AssertOK()
	contains(t, column("left_at"), `"readAs":{"type":"datetime"`)
}

func TestNamesThatCouldChangeAQueryAreRefused(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source, url := known(t, client, ana)
	for table, column := range map[string]string{`odd" table`: "id", "a.b.c": "id", "fine": "id;--"} {
		odd := models.BrowseTable{
			OrganizationID: ana.Organization.ID, DataSourceID: source.ID, TableTitle: table, TableType: "table", ColumnsJSON: `[{"name":"` + column + `","type":"INT"}]`,
		}
		if err := model.Create(client.Context(), &odd); err != nil {
			t.Fatal(err)
		}
		body := owner.PutJSON(url, map[string]any{"table": "orders", "columns": []any{
			map[string]any{"column": "region", "fk": map[string]any{"table": table, "keyColumn": column}},
		}}).AssertStatus(http.StatusUnprocessableEntity).Body
		contains(t, body, `"reason":"unsupported_identifier"`)
	}
}

func TestForgettingWhatIsGone(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	_, first := known(t, client, ana)
	_, second := known(t, client, ana)
	for _, url := range []string{first, second} {
		owner.PutJSON(url, map[string]any{
			"table": "orders", "attributes": map[string]any{"hidden": true}, "columns": []any{map[string]any{"column": "total", "hidden": true}},
		}).AssertOK()
	}
	for _, statement := range []string{"UPDATE table_metadata SET orphaned_at = created_at", "UPDATE column_metadata SET orphaned_at = created_at"} {
		if _, err := db.Exec(client.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	contains(t, owner.Get(first+"/orphans").AssertOK().Body, `"meta":{"tables":1,"columns":1}`)
	contains(t, owner.Delete(first+"/orphans").AssertOK().Body, `{"data":{"tables":1,"columns":1}}`)
	contains(t, owner.Get(second).AssertOK().Body, `"meta":{"orphanedTables":1,"orphanedColumns":1`)
	contains(t, owner.Get(second+"/tables?hidden=hidden&q=ORD").AssertOK().Body, `"customizedColumns":1,"hiddenColumns":1`)
	contains(t, owner.Get(first+"/tables?hidden=hidden").AssertOK().Body, `"data":[]`)
	owner.Delete(second + "?table=orders").AssertNoContent()
	contains(t, owner.Get(second).AssertOK().Body, `"fingerprint":"none"`)
}
