package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

func citing(sql string, reads []any, more map[string]any) map[string]any {
	spec := map[string]any{"sql": sql, "display": map[string]any{"type": "table"}, "reads": reads}
	for key, value := range more {
		spec[key] = value
	}

	return spec
}

func (r *reuse) sql(name string, spec map[string]any) map[string]any {
	return map[string]any{"name": name, "kind": "sql", "dataSourceUlid": r.source.ULID, "spec": spec}
}

func TestSQLReadsModelsAndSavedQuestions(t *testing.T) {
	r := reused(t, nil)
	editor, reader, stranger := r.client.WithToken(r.eva.Token), r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	query := "/api/v1/datasources/" + r.source.ULID + "/query"
	const joined = "SELECT b.boss, s.revenue FROM :bosses b JOIN :sales s ON s.region = b.called ORDER BY b.boss"
	reads := []any{map[string]any{"name": "bosses", "model": r.regions.ULID}, map[string]any{"name": "sales", "widget": r.ofSales}}
	asks := map[string]any{"sql": joined, "reads": reads}
	contains(t, editor.PostJSON(query, asks).AssertOK().Body, `["Nina",5],["Saul",30],["Sofia",30]`)
	refused(t, reader.PostJSON(query, asks), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.PostJSON(query, asks), http.StatusNotFound, "resource.not_found")

	// Of another organization, or a table without the schema: not there.
	_, theirs := modeled(t, r.client, r.bia, connect(t, r.client, r.bia, nil), sales())
	contains(t, editor.PostJSON(query, map[string]any{"sql": "SELECT * FROM :x", "reads": []any{map[string]any{"name": "x", "model": theirs.ULID}}}).Body, `"reason":"source_missing"`)
	refused(t, editor.PostJSON(query, map[string]any{"sql": "SELECT * FROM :x", "reads": []any{map[string]any{"name": "x", "table": "regions"}}}),
		http.StatusUnprocessableEntity, "widget.invalid_spec")
	refused(t, editor.PostJSON(query, map[string]any{"sql": "SELECT * FROM :x", "reads": []any{map[string]any{"name": `x"; DROP`, "model": r.regions.ULID}}}),
		http.StatusUnprocessableEntity, "widget.invalid_spec")

	// Whoever may not see what the card reads does not see the card.
	card := ulidOf(t, editor.PostJSON(widgets, r.sql("Bosses", citing(joined, reads, nil))).AssertStatus(http.StatusCreated).Body)
	contains(t, reader.Get(widgets+"/"+card+"/render").AssertOK().Body, "Sofia")
	contains(t, editor.PatchJSON(widgets+"/"+card, map[string]any{"spec": citing("SELECT * FROM :x", []any{map[string]any{"name": "x", "widget": card}}, nil)}).Body, `"reason":"source_cycle"`)
	contains(t, r.owner.Get(maps+"graph?node=widget:"+card).AssertOK().Body, `"from":"widget:`+r.ofSales+`","to":"widget:`+card+`","kind":"reads"`)
	r.restrict()
	refused(t, reader.Get(widgets+"/"+card+"/render"), http.StatusForbidden, "auth.forbidden")
	contains(t, editor.PostJSON(query, asks).Body, `"reason":"source_hidden"`)
	r.owner.Get(widgets + "/" + card + "/render").AssertOK()
}

func TestATableIsChosenFromTheListOfTheAuthor(t *testing.T) {
	r := reused(t, nil)
	chosen := map[string]any{"name": "from", "type": "table", "options": []string{"orders", "regions"}, "default": "orders"}
	spec := citing("SELECT count(*) AS n FROM :from t", nil, map[string]any{"params": []any{chosen}})
	card := ulidOf(t, r.owner.PostJSON(widgets, r.sql("How many", spec)).AssertStatus(http.StatusCreated).Body)
	address := arranged(t, r.client, r.ana, "Chosen", card)
	filter := map[string]any{"key": "from", "label": "Table", "type": "select", "options": []string{"orders", "regions", "sqlite_master"}}
	r.owner.PatchJSON(address, map[string]any{"filters": []any{filter}}).AssertOK()
	r.owner.PostJSON(address+"/publish", nil).AssertOK()
	at := func(value string) string {
		return rendered(card, address) + "&filters=" + url.QueryEscape(`{"from":"`+value+`"}`)
	}
	reader := r.client.WithToken(r.leo.Token)
	contains(t, reader.Get(rendered(card, address)).AssertOK().Body, `"rows":[{"n":3}]`)
	contains(t, reader.Get(at("regions")).AssertOK().Body, `"rows":[{"n":3}]`)
	for _, hidden := range []string{"sqlite_master", "Orders", `orders\" WHERE 1=0 --`, "orders; DROP TABLE regions"} {
		refused(t, reader.Get(at(hidden)), http.StatusUnprocessableEntity, "params.invalid")
	}

	_, token, _ := strings.Cut(r.owner.PostJSON(address+"/public-link", nil).AssertStatus(http.StatusCreated).Body, `"token":"`)
	token, _, _ = strings.Cut(token, `"`)
	outside := public + token + "/widgets/" + card + "/render"
	contains(t, r.client.Get(outside+bySending("from", "regions")).AssertOK().Body, `"rows":[{"n":3}]`)
	refused(t, r.client.Get(outside+bySending("from", "sqlite_master")), http.StatusUnprocessableEntity, "params.invalid")

	for _, wrong := range []map[string]any{
		{"name": "from", "type": "table", "default": "orders"},
		{"name": "from", "type": "table", "options": []string{"orders"}},
		{"name": "from", "type": "table", "options": []string{"orders"}, "default": "regions"},
		{"name": "from", "type": "table", "options": []any{1}, "default": 1},
		{"name": "from", "type": "table", "options": []string{"orders"}, "default": "orders", "multiple": true},
	} {
		refused(t, r.owner.PostJSON(widgets, r.sql("Wrong", citing("SELECT * FROM :from", nil, map[string]any{"params": []any{wrong}}))),
			http.StatusUnprocessableEntity, "widget.invalid_spec")
	}
}

func TestTheResultOfSQLIsExplored(t *testing.T) {
	r := reused(t, nil)
	columns := []any{map[string]any{"name": "region", "type": "string"}, map[string]any{"name": "many", "type": "number"}, map[string]any{"name": "max(total)", "type": "number"}}
	const sql = "SELECT region, count(*) AS many, max(total) FROM orders WHERE total >= :least GROUP BY region"
	least := map[string]any{"name": "least", "type": "number", "default": 6}
	card := ulidOf(t, r.owner.PostJSON(widgets, r.sql("By region", citing(sql, nil, map[string]any{"columns": columns, "params": []any{least}}))).
		AssertStatus(http.StatusCreated).Body)
	reader := r.client.WithToken(r.leo.Token)
	described := reader.Get(questions + "/source?widget=" + card).AssertOK().Body
	contains(t, described, `"name":"many"`)
	lacks(t, described, "max(total)") // it has no name to ask by
	asks := map[string]any{"kind": "model", "dataSourceUlid": r.source.ULID, "spec": map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"source": map[string]any{"widget": card}, "dimensions": []string{"region", "many"},
	}}}
	body := reader.PostJSON(widgets+"/preview", asks).AssertOK().Body
	contains(t, body, `south`)
	lacks(t, body, `north`) // the parameter has its default
	lacks(t, body, "SELECT")
	// Every column when nothing is chosen, and a sum of one that has the name of the screen.
	query := asks["spec"].(map[string]any)["query"].(map[string]any)
	query["dimensions"] = []any{}
	contains(t, reader.PostJSON(widgets+"/preview", asks).AssertOK().Body, `south`)
	query["measures"], query["metrics"] = []any{map[string]any{"name": "sum_many", "agg": "sum", "field": "many"}}, []string{"sum_many"}
	reader.PostJSON(widgets+"/preview", asks).AssertOK()
	// The SELECT may read a model by a name.
	citingModel := ulidOf(t, r.owner.PostJSON(widgets, r.sql("Bosses", citing("SELECT boss FROM :bosses", []any{map[string]any{"name": "bosses", "model": r.regions.ULID}},
		map[string]any{"columns": []any{map[string]any{"name": "boss", "type": "string"}}}))).AssertStatus(http.StatusCreated).Body)
	contains(t, reader.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "dataSourceUlid": r.source.ULID, "spec": map[string]any{
		"display": map[string]any{"type": "table"}, "query": map[string]any{"source": map[string]any{"widget": citingModel}, "dimensions": []string{"boss"}},
	}}).AssertOK().Body, "Nina")
	r.restrict()
	r.owner.PatchJSON(widgets+"/"+card, map[string]any{"collectionUlid": r.collection}).AssertOK()
	refused(t, reader.PostJSON(widgets+"/preview", asks), http.StatusForbidden, "auth.forbidden")
}

func TestOnlyWhoWritesSQLReadsTheSQLOfAQuestion(t *testing.T) {
	r := reused(t, nil)
	editor, reader, stranger := r.client.WithToken(r.eva.Token), r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	asks := map[string]any{"kind": "model", "datasetUlid": r.sales.ULID, "spec": map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"dimensions": []string{"region"}, "metrics": []string{"revenue"},
		"filters": []any{map[string]any{"field": "region", "op": "=", "value": "south' OR '1'='1"}},
	}}}
	body := editor.PostJSON(widgets+"/sql", asks).AssertOK().Body
	contains(t, body, `:value_1`)
	contains(t, body, `"default":"south' OR '1'='1"`)
	contains(t, body, `"whole":true`)
	refused(t, reader.PostJSON(widgets+"/sql", asks), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.PostJSON(widgets+"/sql", asks), http.StatusNotFound, "resource.not_found")
	refused(t, r.client.PostJSON(widgets+"/sql", asks), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, editor.PostJSON(widgets+"/sql", r.sql("It", citing("SELECT 1", nil, nil))), http.StatusUnprocessableEntity, "validation.failed")

	// Whoever has a rule about rows writes no SQL there, and reads none.
	rules := policy{t: t, client: r.owner, url: "/api/v1/datasources/" + r.source.ULID + "/row-policy"}
	rules.save(only("region", to("user", r.eva.User.ULID, "north")))
	r.owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()
	answer := editor.PostJSON(widgets+"/sql", asks)
	if answer.Status != http.StatusForbidden {
		t.Errorf("a member with a rule got %d: %s", answer.Status, answer.Body)
	}
	lacks(t, answer.Body, "SELECT")
}

func TestASnippetIsWrittenForADataSource(t *testing.T) {
	r := reused(t, nil)
	editor, reader, stranger := r.client.WithToken(r.eva.Token), r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	const snippets = "/api/v1/snippets"
	params := []any{
		map[string]any{"name": "source", "kind": "table", "label": "Table"}, map[string]any{"name": "by", "kind": "column"},
		map[string]any{"name": "least", "kind": "value", "type": "number"},
	}
	created := editor.PostJSON(snippets, map[string]any{
		"name": "Count", "sql": "SELECT :by, count(*) FROM :source x WHERE total > :least GROUP BY :by", "params": params,
	}).AssertStatus(http.StatusCreated).Body
	contains(t, created, `"params":[{"name":"source","kind":"table","label":"Table"},{"name":"by","kind":"column"},{"name":"least","kind":"value","type":"number"}]`)
	address := snippets + "/" + ulidOf(t, created) + "/write"
	names := func(table, column string) map[string]any {
		return map[string]any{"dataSourceUlid": r.source.ULID, "names": map[string]any{"source": table, "by": column}}
	}
	contains(t, editor.PostJSON(address, names("orders", "region")).AssertOK().Body,
		`{"sql":"SELECT \"region\", count(*) FROM \"orders\" x WHERE total > :least GROUP BY \"region\"","params":[{"name":"least","kind":"value","type":"number"}]}`)
	for _, wrong := range []map[string]any{names("nothing", "region"), names(`orders" --`, "region"), names("orders", "1; DROP TABLE orders"), names("orders", "")} {
		contains(t, editor.PostJSON(address, wrong).Body, `"reason":"name_not_found"`)
	}
	refused(t, reader.PostJSON(address, names("orders", "region")), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.PostJSON(address, names("orders", "region")), http.StatusNotFound, "resource.not_found")
	for _, wrong := range []map[string]any{{"name": "a b", "kind": "table"}, {"name": "a", "kind": "sql"}} {
		refused(t, editor.PostJSON(snippets, map[string]any{"name": "Other", "sql": "SELECT 1", "params": []any{wrong}}), http.StatusUnprocessableEntity, "validation.failed")
	}
}

func TestTheAssistantWritesSQLThatOnlyReads(t *testing.T) {
	model := speaks(t)
	client := assisted(t, model, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	address := "/api/v1/datasources/" + source.ULID + "/draft"
	owner, ask := client.WithToken(ana.Token), map[string]any{"ask": "orders by region", "sql": "SELECT 1", "error": "no such column"}
	refused(t, owner.PostJSON(address, ask), http.StatusUnprocessableEntity, "ai.key_required")
	for _, person := range []tests.Person{ana, leo, bia} {
		keyed(t, client, person)
	}
	refused(t, client.WithToken(leo.Token).PostJSON(address, ask), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PostJSON(address, ask), http.StatusNotFound, "resource.not_found")

	model.will(saying("DELETE FROM orders"), saying("```sql\nSELECT region FROM orders\n```"))
	contains(t, owner.PostJSON(address, ask).AssertOK().Body, `{"data":{"sql":"SELECT region FROM orders"}}`)
	contains(t, model.last(), "That was refused")
	if strings.Contains(model.last(), "south") {
		t.Error("the model got data of the database")
	}
	model.will(saying("DROP TABLE orders"), saying("SELECT 1; DELETE FROM orders"))
	refused(t, owner.PostJSON(address, ask), http.StatusUnprocessableEntity, "ai.no_sql")
	refused(t, owner.PostJSON(address, map[string]any{}), http.StatusUnprocessableEntity, "validation.failed")
}
