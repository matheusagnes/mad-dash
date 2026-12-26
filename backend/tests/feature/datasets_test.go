package feature_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
	"app/tests"
)

// sales is a model over the orders of the shop.
func sales() map[string]any {
	return map[string]any{
		"primary": "o",
		"tables":  []any{map[string]any{"alias": "o", "name": "orders"}},
		"fields": []any{
			map[string]any{"name": "region", "type": "string", "table": "o", "column": "region"},
			map[string]any{"name": "total", "type": "number", "table": "o", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	}
}

// modeled creates a model over the source through the API and returns its URL.
func modeled(t *testing.T, client *laraveltest.Client, as tests.Person, source models.DataSource, definition any) (string, models.Dataset) {
	t.Helper()
	client.WithToken(as.Token).PostJSON("/api/v1/datasets", map[string]any{
		"name": "Sales", "dataSourceUlid": source.ULID, "definition": definition,
	}).AssertStatus(http.StatusCreated)
	dataset, err := model.Query[models.Dataset]().OrderByDesc("id").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return "/api/v1/datasets/" + dataset.ULID, dataset
}

func contains(t *testing.T, body, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Errorf("no %s in %s", want, body)
	}
}

func lacks(t *testing.T, body, unwanted string) {
	t.Helper()
	if strings.Contains(body, unwanted) {
		t.Errorf("there is %s in %s", unwanted, body)
	}
}

func TestAModelIsAsHiddenAsWhatItReads(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	url, _ := modeled(t, client, ana, source, sales())
	const missing = "resource.not_found"
	question := map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}}
	hidden := func(from tests.Person) {
		t.Helper()
		person := client.WithToken(from.Token)
		contains(t, person.Get("/api/v1/datasets").AssertOK().Body, `"data":[]`)
		refused(t, person.Get(url), http.StatusNotFound, missing)
		refused(t, person.PatchJSON(url, map[string]any{"name": "Mine"}), http.StatusNotFound, missing)
		refused(t, person.PostJSON(url+"/preview", question), http.StatusNotFound, missing)
		refused(t, person.Get(url+"/field-values?field=region"), http.StatusNotFound, missing)
		refused(t, person.PostJSON("/api/v1/datasets/probe", map[string]any{
			"dataSourceUlid": source.ULID, "sql": "SELECT 1",
		}), http.StatusNotFound, missing)
		refused(t, person.PostJSON("/api/v1/datasets", map[string]any{
			"name": "Mine", "dataSourceUlid": source.ULID, "definition": sales(),
		}), http.StatusNotFound, missing)
	}

	hidden(bia)
	refused(t, client.WithToken(bia.Token).Delete(url), http.StatusNotFound, missing)

	editor := client.WithToken(eva.Token)
	contains(t, editor.PostJSON(url+"/preview", question).AssertOK().Body, `"rows":[[35]]`)
	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	hidden(eva)

	// Deleting the source does not open to everybody what was built over it.
	client.WithToken(ana.Token).Delete("/api/v1/datasources/" + source.ULID).AssertNoContent()
	hidden(eva)
	owner := client.WithToken(ana.Token)
	contains(t, owner.Get(url).AssertOK().Body, `"dataSource":null`)
	refused(t, owner.PostJSON(url+"/preview", question), http.StatusUnprocessableEntity, "datasource.invalid")
	refused(t, owner.PatchJSON(url, map[string]any{"definition": sales()}), http.StatusUnprocessableEntity, "datasource.invalid")
	owner.PatchJSON(url, map[string]any{"name": "Old sales"}).AssertOK()
}

func TestFilingAModelTakesTheRightToEditBothPlaces(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	url, _ := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	folder := func(name string) models.Collection {
		t.Helper()
		collection := models.Collection{
			OrganizationID: ana.Organization.ID, Name: name, Slug: name, Restricted: true,
		}
		if err := model.Create(client.Context(), &collection); err != nil {
			t.Fatal(err)
		}

		return collection
	}
	secret, readable := folder("secret"), folder("readable")
	grant := func(level string) {
		t.Helper()
		client.WithToken(ana.Token).PutJSON("/api/v1/collections/"+readable.ULID+"/access", map[string]any{
			"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: level},
		}).AssertOK()
	}
	file := func(in models.Collection) map[string]any {
		return map[string]any{"collectionUlid": in.ULID, "name": "Moved"}
	}

	grant("view")
	editor := client.WithToken(eva.Token)
	refused(t, editor.PatchJSON(url, file(secret)), http.StatusNotFound, "resource.not_found")
	refused(t, editor.PatchJSON(url, file(readable)), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.Get("/api/v1/datasets?collection="+secret.ULID), http.StatusNotFound, "resource.not_found")
	contains(t, editor.Get(url).AssertOK().Body, `"name":"Sales"`) // nothing was half done

	grant("edit")
	contains(t, editor.PatchJSON(url, file(readable)).AssertOK().Body, `"name":"readable"`)
	grant("view")
	contains(t, editor.Get(url).AssertOK().Body, `"canEdit":false`)
	refused(t, editor.PatchJSON(url, map[string]any{"collectionUlid": nil}), http.StatusForbidden, "auth.forbidden")
}

// The values of a filter are kept for a while. Nobody gets the ones of somebody else.
func TestKeptAnswersFollowWhatEachOneMayRead(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	url, _ := modeled(t, client, ana, source, sales())
	rules := policy{t, client.WithToken(ana.Token), "/api/v1/datasources/" + source.ULID + "/row-policy"}
	expect := func(person tests.Person, cache, values string) {
		t.Helper()
		body := client.WithToken(person.Token).Get(url + "/field-values?field=region").AssertOK().Body
		contains(t, body, `"values":`+values)
		contains(t, body, `"cache":"`+cache+`"`)
	}

	rules.save(only("region", to("user", vic.User.ULID, "south"), to("user", eva.User.ULID, "north")))
	expect(ana, "miss", `["north","south"]`)
	expect(vic, "miss", `["south"]`)
	expect(eva, "miss", `["north"]`)
	expect(vic, "hit", `["south"]`)

	expect(eva, "hit", `["north"]`)

	// A change in the rules is felt at once, not when the answer expires.
	if _, err := db.Table("data_source_row_grants").WhereEq("user_id", vic.User.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	expect(vic, "miss", `[]`)
	expect(eva, "hit", `["north"]`)
	rules.save([]map[string]any{})
	refused(t, client.WithToken(vic.Token).Get(url+"/field-values?field=region"), http.StatusForbidden, "auth.forbidden")

	// Another definition is another question.
	definition := sales()
	definition["fields"].([]any)[0].(map[string]any)["column"] = "total"
	client.WithToken(ana.Token).PatchJSON(url, map[string]any{"definition": definition}).AssertOK()
	expect(ana, "miss", `[5,10,20]`)
}

func TestKeptAnswersAreTheSameAsNewOnesAndExpire(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	file, err := sql.Open("sqlite", *source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	change := func(statement string) {
		t.Helper()
		if _, err := file.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	change(`UPDATE orders SET total = 0.1 WHERE id = 1; UPDATE orders SET total = 3 WHERE id = 2;
		UPDATE orders SET region = '["a"]' WHERE id = 1; UPDATE orders SET region = 'é "x" <&>' WHERE id = 2`)
	url, _ := modeled(t, client, ana, source, sales())
	owner := client.WithToken(ana.Token)
	values := func(field string) (string, string) {
		t.Helper()
		body := owner.Get(url + "/field-values?field=" + field).AssertOK().Body
		data, meta, _ := strings.Cut(body, `,"meta":`)

		return data, meta
	}

	for _, field := range []string{"region", "total"} {
		asked, _ := values(field)
		kept, meta := values(field)
		contains(t, meta, `"cache":"hit"`)
		if asked != kept {
			t.Errorf("asked %s\nkept  %s", asked, kept)
		}
	}
	change(`UPDATE orders SET region = 'west'`)
	client.Travel(2 * time.Minute)
	data, meta := values("region")
	contains(t, data, `["west"]`)
	contains(t, meta, `"cache":"miss"`)
}

func TestAFileThatIsSentAgainIsReadAgain(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := uploads(t, client, ana, false)
	imported(t, client, source)
	url, _ := modeled(t, client, ana, source, sales())
	owner := client.WithToken(ana.Token)
	owner.Get(url + "/field-values?field=region").AssertOK()
	contains(t, owner.Get(url+"/field-values?field=region").AssertOK().Body, `"cache":"hit"`)

	file, err := sql.Open("sqlite", *source.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec("UPDATE orders SET region = 'west'"); err != nil {
		t.Fatal(err)
	}
	imported(t, client, source)
	contains(t, owner.Get(url+"/field-values?field=region").AssertOK().Body, `["west"]`)
}

func TestProbingUsesTheDefaultsOfTheParameters(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	probe := func(param map[string]any) map[string]any {
		return map[string]any{
			"dataSourceUlid": source.ULID, "sql": "SELECT region, total FROM orders WHERE total > :least ORDER BY id", "params": []any{param},
		}
	}
	owner := client.WithToken(ana.Token)

	// As a number: as a text, SQLite puts it after every number.
	body := owner.PostJSON("/api/v1/datasets/probe", probe(map[string]any{"name": "least", "type": "number", "default": "9"})).AssertOK().Body
	contains(t, body, `"rows":[["south",10],["south",20]]`)
	refused(t, owner.PostJSON("/api/v1/datasets/probe", probe(map[string]any{"name": "least", "type": "number", "default": "nine"})),
		http.StatusUnprocessableEntity, "params.invalid")
	refused(t, owner.PostJSON("/api/v1/datasets/probe", map[string]any{"dataSourceUlid": source.ULID, "sql": "DELETE FROM orders"}),
		http.StatusUnprocessableEntity, "sql.forbidden")
}

func TestModelsWithTheSameNameHaveDifferentAddresses(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	_, first := modeled(t, client, ana, source, sales())
	url, second := modeled(t, client, ana, source, sales())
	client.WithToken(ana.Token).Delete(url).AssertNoContent()
	_, third := modeled(t, client, ana, source, sales())
	if first.Slug != "sales" || second.Slug != "sales-2" || third.Slug != "sales-3" {
		t.Error(first.Slug, second.Slug, third.Slug)
	}

	long := client.WithToken(ana.Token).PostJSON("/api/v1/datasets", map[string]any{
		"name": strings.Repeat("é", 255), "dataSourceUlid": source.ULID, "definition": sales(),
	}).AssertStatus(http.StatusCreated).Body
	contains(t, long, `"slug":"`+strings.Repeat("e", 240)+`"`)
}

// A copy is made in the background, and may end while somebody edits the model.
func TestRenamingAModelLeavesItsCopyAlone(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, before := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	ctx := tenant.WithMembership(client.Context(), &models.Membership{Organization: &ana.Organization, UserID: ana.User.ID, Role: models.Owner})
	made := `{"mode":"table","status":"ok"}`
	if _, err := db.Table("datasets").WhereEq("organization_id", ana.Organization.ID).Update(ctx, db.Values{"materialization": made}); err != nil {
		t.Fatal(err)
	}

	edited := before
	edited.Name = "Renamed"
	if err := semantic.Save(ctx, &before, &edited); err != nil {
		t.Fatal(err)
	}
	if after := client.Find[models.Dataset](before.ID); after.Name != "Renamed" || after.Materialization == nil || *after.Materialization != made {
		t.Errorf("got %+v", after)
	}
}

// A metric made of others is seen before it is saved, by whoever may save it.
func TestAMetricIsTriedBeforeItIsSaved(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	with := func(expression string) map[string]any {
		definition := sales()
		definition["metrics"] = append(definition["metrics"].([]any),
			map[string]any{"name": "orders", "agg": "count", "field": "*"},
			map[string]any{"name": "ticket", "expression": expression, "semanticType": "currency", "formatOptions": map[string]any{"currency": "EUR"}})

		return map[string]any{"definition": definition, "query": map[string]any{"metrics": []string{"ticket"}}}
	}
	ticket := with("revenue / orders")

	tried := owner.PostJSON(url+"/preview", ticket).AssertOK().Body
	contains(t, tried, `"currency":"EUR"`)
	contains(t, tried, `"noSum":true`)
	refused(t, owner.PostJSON(url+"/preview", with("ticket + 1")), http.StatusUnprocessableEntity, "dataset.invalid_expression")
	refused(t, client.WithToken(leo.Token).PostJSON(url+"/preview", ticket), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PostJSON(url+"/preview", ticket), http.StatusNotFound, "resource.not_found")
	if stored, err := model.Find[models.Dataset](client.Context(), dataset.ID); err != nil || stored.Definition != dataset.Definition {
		t.Error("trying a metric saved it", err)
	}

	// Whoever only reads a folder may ask its models, and not with a definition of their own.
	folder := makes(t, client, ana, "/api/v1/collections", map[string]any{"name": "Sales"}).Data.ULID
	owner.PatchJSON(url, map[string]any{"collectionUlid": folder}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"},
	}).AssertOK()
	editor := client.WithToken(eva.Token)
	editor.PostJSON(url+"/preview", map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}}).AssertOK()
	refused(t, editor.PostJSON(url+"/preview", ticket), http.StatusForbidden, "auth.forbidden")

	owner.PatchJSON(url, map[string]any{"definition": ticket["definition"]}).AssertOK()
	contains(t, owner.Get(maps+"graph?node=metric:"+dataset.ULID+":ticket").AssertOK().Body,
		`"from":"metric:`+dataset.ULID+`:revenue","to":"metric:`+dataset.ULID+`:ticket","kind":"usesMetric"`)
}

// The ticket and the share of a total are not made from the ones of its parts: 35 in 3
// orders is 11.67, and not 15 + 5.
func TestAMetricMadeOfOthersIsRightInEveryTotal(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	definition := sales()
	definition["metrics"] = append(definition["metrics"].([]any),
		map[string]any{"name": "orders", "agg": "count", "field": "*"},
		map[string]any{"name": "ticket", "expression": "revenue / orders"},
		map[string]any{"name": "share", "expression": "revenue / total(revenue)", "semanticType": "percent"})
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), definition)
	metrics := []string{"revenue", "ticket", "share"}
	ask := func(kind string, spec map[string]any) string {
		t.Helper()

		return owner.PostJSON(widgets+"/preview", map[string]any{"kind": kind, "datasetUlid": dataset.ULID, "spec": spec}).AssertOK().Body
	}
	table := func(change func(query, style map[string]any)) string {
		t.Helper()
		spec, style := bars("table"), map[string]any{"totals": metrics, "groupBy": "region"}
		spec["query"].(map[string]any)["metrics"] = metrics
		spec["display"].(map[string]any)["style"] = style
		change(spec["query"].(map[string]any), style)

		return ask("model", spec)
	}

	whole := table(func(_, _ map[string]any) {})
	contains(t, whole, `"totalRow":{"ticket":11.666666666666666,"share":1}`)
	contains(t, whole, `"subtotalRows":[{"group":"north","values":{"ticket":5,"share":0.14285714285714285}},{"group":"south","values":{"ticket":15,"share":0.8571428571428571}}]`)
	for name, change := range map[string]func(query, style map[string]any){
		"rows left out": func(query, _ map[string]any) { query["limit"] = 1 },
		"a condition on a total": func(query, _ map[string]any) {
			query["filters"] = []any{map[string]any{"field": "ticket", "op": ">", "value": 6}}
		},
		"no totals": func(_, style map[string]any) { delete(style, "totals") },
	} {
		if body := table(change); strings.Contains(body, "totalRow") {
			t.Errorf("%s: %s", name, body)
		}
	}

	matrix := map[string]any{"display": map[string]any{"type": "pivot"}, "pivot": map[string]any{
		"rows": []any{map[string]any{"field": "region"}}, "cols": []any{}, "values": []any{map[string]any{"metric": "ticket"}, map[string]any{"metric": "share"}},
	}}
	contains(t, ask("pivot", matrix), `"grandTotal":[11.666666666666666,1]`)
	matrix["pivot"].(map[string]any)["filters"] = []any{map[string]any{"field": "ticket", "op": ">", "value": 6}}
	refused := ask("pivot", matrix)
	contains(t, refused, `"grandTotal":[null,null]`)
	contains(t, refused, `"totals_unavailable"`)

	spec := bars("bar")
	spec["query"].(map[string]any)["metrics"] = []string{"ticket"}
	widget := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Ticket", "kind": "model", "datasetUlid": dataset.ULID, "spec": spec,
	}).AssertStatus(http.StatusCreated).Body)
	alert := func(aggregation string) string {
		return owner.PostJSON(widgets+"/"+widget+"/alerts/preview", map[string]any{
			"metricPath": "value", "operator": "gt", "threshold": 12, "aggregation": aggregation,
		}).AssertOK().Body
	}
	contains(t, alert("max"), `"value":15`)
	contains(t, alert("sum"), `"reason":"sum_unavailable"`)

	said := connected(t, client, ana).must("get_dataset", map[string]any{"datasetUlid": dataset.ULID})
	contains(t, fmt.Sprint(said), "revenue / total(revenue)")
}

func TestCalculationsOverTheAnswerOfAQuestion(t *testing.T) {
	s := keep(t, nil)
	run(t, *s.source.Database, `DELETE FROM orders; INSERT INTO orders (region, total, day) VALUES
		('south', 10, '2025-11-05'), ('south', 40, '2026-01-10'), ('north', 5, '2026-01-10'), ('south', 30, '2026-11-20'), ('north', 15, '2026-12-01')`)
	draw := func(kind string, spec map[string]any) string {
		t.Helper()

		return s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": kind, "datasetUlid": s.dataset.ULID, "spec": spec}).AssertOK().Body
	}
	calculations := []any{
		map[string]any{"name": "gone", "label": "Last year", "metric": "revenue", "kind": "previous", "back": 1, "unit": "year"},
		map[string]any{"name": "sofar", "metric": "revenue", "kind": "running_total", "restart": "year"},
		map[string]any{"name": "part", "metric": "revenue", "kind": "share"},
	}
	monthly := func(change func(query, style map[string]any)) map[string]any {
		query := map[string]any{
			"dimensions": []any{map[string]any{"field": "day", "bucket": "month"}}, "metrics": []string{"revenue"},
			"filters":      []any{map[string]any{"field": "day", "op": ">=", "value": "2026-11-01"}},
			"calculations": calculations, "orderBy": []any{map[string]any{"ref": "day"}},
		}
		style := map[string]any{"totals": []string{"revenue", "gone", "sofar", "part"}}
		change(query, style)

		return map[string]any{"query": query, "display": map[string]any{"type": "table", "style": style}}
	}
	table := draw("model", monthly(func(_, _ map[string]any) {}))
	contains(t, table, `{"day":"2026-11-01","revenue":30,"gone":10,"sofar":75,"part":0.6666666666666666},{"day":"2026-12-01","revenue":15,"gone":"","sofar":90,"part":0.3333333333333333}`)
	contains(t, table, `"label":"Last year"`)
	// It is January of 2027: there were no sales yet, and in the one before there were. The
	// accumulated of all the months together is no number.
	contains(t, table, `"totalRow":{"gone":55,"part":1}`)

	// The filter of the first step leaves out what November is compared with, which is not a
	// zero, and what was accumulated in the year before it.
	inSteps := func(filter map[string]any) string {
		return draw("model", map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
			"dimensions": []any{map[string]any{"field": "day", "bucket": "month"}}, "metrics": []string{"revenue"}, "filters": []any{filter},
			"steps": []any{map[string]any{
				"dimensions": []any{map[string]any{"field": "day", "bucket": "month"}}, "metrics": []string{"all"},
				"measures": []any{map[string]any{"name": "all", "agg": "sum", "field": "revenue"}}, "orderBy": []any{map[string]any{"ref": "day"}},
				"calculations": []any{
					map[string]any{"name": "gone", "metric": "all", "kind": "previous"}, map[string]any{"name": "grew", "metric": "all", "kind": "change_percent"},
					map[string]any{"name": "sofar", "metric": "all", "kind": "running_total", "restart": "year"},
				},
			}},
		}})
	}
	cut := inSteps(map[string]any{"field": "day", "op": ">=", "value": "2026-11-01"})
	contains(t, cut, `{"day":"2026-11-01","all":30,"gone":"","grew":"","sofar":30},{"day":"2026-12-01","all":15,"gone":30,"grew":-0.5,"sofar":45}`)
	contains(t, cut, `"cut_before"`)
	lacks(t, inSteps(map[string]any{"field": "region", "op": "=", "value": "south"}), `"cut_before"`)

	number := map[string]any{"display": map[string]any{"type": "kpis"}, "query": map[string]any{
		"dimensions": []any{}, "metrics": []string{"revenue"}, "calculations": []any{
			map[string]any{"name": "change", "label": "Since last year", "metric": "revenue", "kind": "change", "back": 1, "unit": "year"}},
	}}
	nothing := draw("model", number)
	contains(t, nothing, `"comparisons":[{"label":"Since last year","value":""`)
	contains(t, nothing, `"comparison_without_period"`)
	number["query"].(map[string]any)["filters"] = []any{map[string]any{"field": "day", "op": "=", "value": "last-2-months"}}
	contains(t, draw("model", number), `"comparisons":[{"label":"Since last year","value":"35"`)

	matrix := map[string]any{"display": map[string]any{"type": "pivot"}, "pivot": map[string]any{
		"rows": []any{map[string]any{"field": "region"}}, "cols": []any{}, "values": []any{map[string]any{"metric": "revenue"}},
		"calculations": []any{map[string]any{"name": "part", "metric": "revenue", "kind": "share"}, map[string]any{"name": "place", "metric": "revenue", "kind": "rank"}},
	}}
	pivot := draw("pivot", matrix)
	contains(t, pivot, `"cells":[[20,0.2,2],[80,0.8,1]]`)
	contains(t, pivot, `"grandTotal":[100,1,null]`)

	refused := monthly(func(query, _ map[string]any) { query["dimensions"] = []any{map[string]any{"field": "region"}} })
	contains(t, s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": refused}).
		AssertStatus(http.StatusUnprocessableEntity).Body, `"semantic.invalid_calculation"`)

	preview := s.owner.PostJSON(s.url+"/preview", monthly(func(query, _ map[string]any) {
		query["orderBy"], query["limit"] = []any{map[string]any{"ref": "sofar", "dir": "desc"}}, 1
	})).AssertOK().Body
	contains(t, preview, `[["2026-12-01",15,null,90,0.3333333333333333]]`)

	// Of another organization, there is no model to calculate over.
	other := tests.Join(t, s.client, "rui@example.com", models.Owner, nil)
	s.client.WithToken(other.Token).PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": number}).
		AssertStatus(http.StatusNotFound)
}
