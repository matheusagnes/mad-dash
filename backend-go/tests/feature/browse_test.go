package feature_test

import (
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

// explored connects a shop with some more tables, and reads its catalog.
func explored(t *testing.T, client *laraveltest.Client, as tests.Person, statements ...string) models.DataSource {
	t.Helper()
	source := connect(t, client, as, nil)
	file, err := sql.Open("sqlite", *source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, statement := range statements {
		if _, err := file.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	client.WithToken(as.Token).Post("/api/v1/browse/datasources/"+source.ULID+"/sync", nil).AssertOK()

	return source
}

func asked(source models.DataSource, what, table string) string {
	return "/api/v1/browse/tables/" + what + "?datasource=" + source.ULID + "&table=" + table
}

func TestWhoExploresTheTables(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := explored(t, client, ana)
	table := map[string]any{"datasource": source.ULID, "table": "orders"}
	kit := map[string]any{
		"datasource": source.ULID, "table": "orders", "kit": "sales", "name": "Sales", "mapping": map[string]any{"date": "id", "value": "total"},
	}

	missing := func(person tests.Person) {
		t.Helper()
		from := client.WithToken(person.Token)
		contains(t, from.Get("/api/v1/browse/datasources").AssertOK().Body, `"data":[]`)
		contains(t, from.Get("/api/v1/browse/tables").AssertOK().Body, `"data":[]`)
		for _, url := range []string{
			"/api/v1/browse/tables?datasource=" + source.ULID, asked(source, "preview", "orders"), asked(source, "profile", "orders"),
			"/api/v1/browse/business-kits/fields?datasource=" + source.ULID + "&table=orders",
		} {
			refused(t, from.Get(url), http.StatusNotFound, "resource.not_found")
		}
		refused(t, from.Post("/api/v1/browse/datasources/"+source.ULID+"/sync", nil), http.StatusNotFound, "resource.not_found")
		refused(t, from.PostJSON("/api/v1/browse/models", table), http.StatusNotFound, "resource.not_found")
		refused(t, from.PostJSON("/api/v1/browse/business-kits/preview", kit), http.StatusNotFound, "resource.not_found")
	}
	missing(bia)

	viewer := client.WithToken(leo.Token)
	contains(t, viewer.Get(asked(source, "preview", "orders")).AssertOK().Body, `"rowCount":3`)
	contains(t, viewer.Get(asked(source, "profile", "orders")).AssertOK().Body, `"status":"ok"`)
	refused(t, viewer.PostJSON("/api/v1/browse/models", table), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PostJSON("/api/v1/browse/business-kits/preview", kit), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Get("/api/v1/browse/business-kits/fields?datasource="+source.ULID+"&table=orders"), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(eva.Token).PostJSON("/api/v1/browse/models", table).AssertStatus(http.StatusCreated).Body, `"name":"sum_total"`)

	client.Travel(time.Minute)
	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	missing(eva)
	client.WithToken(ana.Token).Get(asked(source, "preview", "orders")).AssertOK()
}

func TestExploringKeepsToTheRowsOpenToEachPerson(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := explored(t, client, ana, "CREATE TABLE regions (code TEXT, title TEXT, region TEXT)",
		"INSERT INTO regions VALUES ('north', 'The North', 'north'), ('south', 'The South', 'south')")
	owner := client.WithToken(ana.Token)
	owner.PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{"table": "orders", "columns": []any{
		map[string]any{"column": "region", "fk": map[string]any{"table": "regions", "keyColumn": "code", "labelColumn": "title"}},
	}}).AssertOK()
	profile := func(person tests.Person) string {
		t.Helper()

		return client.WithToken(person.Token).Get(asked(source, "profile", "orders")).AssertOK().Body
	}
	contains(t, profile(ana), `"sampledRows":3`)

	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}.save(append(
		only("region", to("user", eva.User.ULID, "south"), to("user", leo.User.ULID, "north")),
		map[string]any{"name": "regions", "mode": "filter", "column": "region", "grants": []any{to("user", leo.User.ULID, "north")}},
	))
	// The numbers of one person, still remembered, are not for another.
	north, south := profile(leo), profile(eva)
	contains(t, profile(ana), `"cache":"hit"`)
	contains(t, profile(leo), `"cache":"hit"`)
	contains(t, south, `"cache":"miss"`)
	if strings.Contains(north, `"sampledRows":3`) || strings.Contains(south, `"sampledRows":3`) {
		t.Error("somebody learned of rows that they may not read")
	}

	// A label is read by the rules of its own table, and a key without one stays.
	seen := client.WithToken(leo.Token).Get(asked(source, "preview", "orders")).AssertOK().Body
	contains(t, seen, `"The North"`)
	contains(t, seen, `"rowEstimate":null`)
	seen = client.WithToken(eva.Token).Get(asked(source, "preview", "orders")).AssertOK().Body
	contains(t, seen, `"south"`)
	if strings.Contains(seen, "The South") || strings.Contains(seen, "orth") {
		t.Error("eva read", seen)
	}
	list := client.WithToken(eva.Token).Get("/api/v1/browse/tables").AssertOK().Body
	if strings.Contains(list, `"rowEstimate":2`) || strings.Contains(list, `"rowEstimate":3`) {
		t.Error("the number of rows is told in", list)
	}
	contains(t, owner.Get("/api/v1/browse/tables").AssertOK().Body, `"rowEstimate":3`)
}

func TestSearchingTheTables(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := explored(t, client, ana, "CREATE TABLE a_orders (id INTEGER)", "CREATE TABLE a (order_ref INTEGER, secret_order TEXT)", "CREATE TABLE plain (id INTEGER)")
	owner.PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{"table": "a", "columns": []any{
		map[string]any{"column": "order_ref", "displayName": "Order"}, map[string]any{"column": "secret_order", "hidden": true},
	}}).AssertOK()
	names := func(query string) string {
		t.Helper()
		var list struct {
			Data []struct {
				Name string `json:"name"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(owner.Get("/api/v1/browse/tables?"+query).AssertOK().Body), &list); err != nil {
			t.Fatal(err)
		}
		found := []string{}
		for _, table := range list.Data {
			found = append(found, table.Name)
		}

		return strings.Join(found, " ")
	}
	for query, want := range map[string]string{
		"q=ORDER":         "orders a_orders a", // by the start of the name, inside it, and by a column
		"q=o":             "a a_orders orders plain",
		"q=%25%25":        "", // not wildcards
		"q=ord&perPage=1": "orders",
	} {
		if got := names(query); got != want {
			t.Errorf("%s finds %q, want %q", query, got, want)
		}
	}
	contains(t, owner.Get("/api/v1/browse/tables?q=order").Body, `"matchedColumns":["Order"]`)

	owner.PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{"table": "a_orders", "attributes": map[string]any{"hidden": true}}).AssertOK()
	if got := names("q=order"); got != "orders a" {
		t.Errorf("a hidden table is in %q", got)
	}
	contains(t, owner.Get("/api/v1/browse/datasources").Body, `"tablesCount":3`)
}

func TestAProfileThatFailsIsNotTriedOnEveryVisit(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := explored(t, client, ana, "CREATE TABLE gone (id INTEGER)")
	file, err := sql.Open("sqlite", *source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	runs := func(url string, want int, status string) {
		t.Helper()
		before, err := model.Query[models.QueryRun]().Count(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		contains(t, owner.Get(url).AssertOK().Body, `"status":"`+status+`"`)
		after, err := model.Query[models.QueryRun]().Count(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		if after-before != want {
			t.Errorf("%s ran %d queries, want %d", url, after-before, want)
		}
	}
	url := asked(source, "profile", "gone")
	if _, err := file.Exec("DROP TABLE gone"); err != nil {
		t.Fatal(err)
	}
	runs(url, 1, "unavailable")
	runs(url, 0, "unavailable")
	if _, err := file.Exec("CREATE TABLE gone (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	runs(url+"&refresh=1", 1, "ok")
	runs(url, 1, "ok") // and the failure is forgotten
	runs(url, 0, "ok")
}

func TestAModelFromATable(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_DEFAULT_CURRENCY": "EUR"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	// Two names that are the same once they are cut to the longest a name may be.
	long := strings.Repeat("x", 62)
	source := explored(t, client, ana,
		fmt.Sprintf("CREATE TABLE wide (id INTEGER, %sa INTEGER, %sb INTEGER, total REAL, share REAL, total_rows INTEGER, secret TEXT)", long, long),
		`CREATE TABLE "odd name" (id INTEGER)`, "CREATE TABLE closed (id INTEGER)", `CREATE TABLE strange ("1st" INTEGER)`)
	hide := func(table, column string) {
		t.Helper()
		owner.PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{"table": table, "columns": []any{
			map[string]any{"column": column, "hidden": true},
		}}).AssertOK()
	}
	hide("wide", "secret")
	hide("closed", "id")
	owner.PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{"table": "wide", "columns": []any{
		map[string]any{"column": "share", "semanticType": "percent"},
	}}).AssertOK()
	create := func(table string) *webtest.Response {
		return owner.PostJSON("/api/v1/browse/models", map[string]any{"datasource": source.ULID, "table": table})
	}

	body := create("wide").AssertStatus(http.StatusCreated).Body
	for _, want := range []string{
		`"name":"sum_` + long[:60] + `"`, `"name":"sum_` + long[:58] + `_2"`, `"name":"total_rows_2"`,
		`"formatOptions":{"currency":"EUR"}`, `"name":"avg_share"`,
	} {
		contains(t, body, want)
	}
	if strings.Contains(body, "secret") {
		t.Error("a hidden column is in the model")
	}
	contains(t, create("odd name").AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"table_not_supported"`)
	contains(t, create("closed").AssertStatus(http.StatusCreated).Body, `"column":"id"`)
	contains(t, create("strange").AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"no_usable_columns"`)
	contains(t, owner.Get(asked(source, "preview", "odd%20name")).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"table_not_supported"`)
}

func TestWhereADashboardCameFrom(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := explored(t, client, ana)
	_, dataset := modeled(t, client, ana, source, sales())
	dashboard := board(t, client, ana, "made", nil)
	run := models.XrayRun{
		OrganizationID: ana.Organization.ID, DashboardID: dashboard.ID, DatasetID: &dataset.ID, WidgetULIDs: `["01"]`, SourceTable: new("orders"),
	}
	if err := model.Create(client.Context(), &run); err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/browse/xray/"
	contains(t, client.WithToken(leo.Token).Get(url+dashboard.ULID).AssertOK().Body, `"sourceTable":"orders"`)
	contains(t, client.WithToken(leo.Token).Get(url+board(t, client, ana, "hand", nil).ULID).AssertOK().Body, `"data":null`)
	refused(t, client.WithToken(bia.Token).Get(url+dashboard.ULID), http.StatusNotFound, "resource.not_found")

	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	contains(t, client.WithToken(leo.Token).Get(url+dashboard.ULID).AssertOK().Body, `"dataset":null,"datasetGenerated":false,"sourceTable":null`)
	folder := filed(t, client, ana, "Private")
	restrict(t, client, ana, folder, "view")
	collection, err := model.Query[models.Collection]().WhereEq("ulid", folder).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(leo.Token).Get(url+board(t, client, ana, "closed", &collection.ID).ULID), http.StatusNotFound, "resource.not_found")
}
