package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const questions = "/api/v1/questions"

// joinedTo groups the bosses of the regions, which come from another source, with the revenue.
func joinedTo(source map[string]any, right, field string) map[string]any {
	return map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"joins":      []any{map[string]any{"name": "r", "source": source, "on": []any{map[string]any{"left": "region", "right": right}}}},
		"dimensions": []string{"r__" + field}, "metrics": []string{"revenue"},
	}}
}

// about asks a saved question and keeps everything of its answer.
func about(widget string) map[string]any {
	return map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"source": map[string]any{"widget": widget}, "dimensions": []string{"region", "revenue"},
	}}
}

func regionModel() map[string]any {
	return map[string]any{
		"primary": "g", "tables": []any{map[string]any{"alias": "g", "name": "regions"}},
		"fields": []any{
			map[string]any{"name": "called", "label": "Region", "type": "string", "table": "g", "column": "name"},
			map[string]any{"name": "boss", "label": "Boss", "type": "string", "table": "g", "column": "boss"},
		},
		"metrics": []any{map[string]any{"name": "regions", "agg": "count", "field": "*"}},
	}
}

type reuse struct {
	client              *laraveltest.Client
	ana, eva, leo, bia  tests.Person
	owner               *laraveltest.Client
	source              models.DataSource
	sales, regions      models.Dataset
	ofSales, collection string
}

// reused has two models of one database, and a saved question in a collection.
func reused(t *testing.T, variables map[string]string) *reuse {
	t.Helper()
	client := tests.New(t, variables)
	r := &reuse{client: client, ana: tests.Join(t, client, "ana@example.com", models.Owner, nil)}
	r.eva = tests.Join(t, client, "eva@example.com", models.Editor, &r.ana.Organization)
	r.leo = tests.Join(t, client, "leo@example.com", models.Viewer, &r.ana.Organization)
	r.bia = tests.Join(t, client, "bia@example.com", models.Owner, nil)
	r.owner = client.WithToken(r.ana.Token)
	r.source = connect(t, client, r.ana, nil)
	(&told{t: t, source: r.source}).exec(`CREATE TABLE regions (name TEXT, boss TEXT); INSERT INTO regions VALUES ('south', 'Sofia'), ('south', 'Saul'), ('north', 'Nina')`)
	_, r.sales = modeled(t, client, r.ana, r.source, sales())
	_, r.regions = modeled(t, client, r.ana, r.source, regionModel())
	r.ofSales = drawn(t, client, r.ana, r.sales)
	r.collection = filed(t, client, r.ana, "Finance")
	r.owner.PatchJSON(widgets+"/"+r.ofSales, map[string]any{"collectionUlid": r.collection}).AssertOK()

	return r
}

func (r *reuse) make(t *testing.T, name string, spec map[string]any, more map[string]any) string {
	t.Helper()
	body := map[string]any{"name": name, "kind": "model", "dataSourceUlid": r.source.ULID, "spec": spec}
	for key, value := range more {
		body[key] = value
	}

	return ulidOf(t, r.owner.PostJSON(widgets, body).AssertStatus(http.StatusCreated).Body)
}

func (r *reuse) restrict() {
	r.owner.PutJSON("/api/v1/collections/"+r.collection+"/access", map[string]any{"restricted": true}).AssertOK()
}

func TestAQuestionJoinsOtherSources(t *testing.T) {
	r := reused(t, nil)
	editor, reader, stranger := r.client.WithToken(r.eva.Token), r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	ask := func(spec map[string]any) map[string]any {
		return map[string]any{"kind": "model", "datasetUlid": r.sales.ULID, "spec": spec}
	}
	ofModel := ask(joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"))
	// Two bosses share a region: each one has all of it, and it is not twice in anything.
	body := reader.PostJSON(widgets+"/preview", ofModel).AssertOK().Body
	contains(t, body, `"Boss (r)"`)
	for _, row := range []string{"Sofia", "Saul", "Nina"} {
		contains(t, body, row)
	}
	total := ask(map[string]any{"display": map[string]any{"type": "kpis"}, "query": map[string]any{
		"joins": []any{map[string]any{"name": "r", "type": "inner", "source": map[string]any{"model": r.regions.ULID}, "on": []any{
			map[string]any{"left": "region", "right": "called"},
		}}}, "metrics": []string{"revenue"},
	}})
	contains(t, reader.PostJSON(widgets+"/preview", total).AssertOK().Body, `35`)

	ofTable := ask(joinedTo(map[string]any{"table": "regions"}, "name", "boss"))
	contains(t, editor.PostJSON(widgets+"/preview", ofTable).AssertOK().Body, "Sofia")
	refused(t, reader.PostJSON(widgets+"/preview", ofTable), http.StatusForbidden, "auth.forbidden")
	ofQuestion := ask(joinedTo(map[string]any{"widget": r.ofSales}, "region", "revenue"))
	contains(t, reader.PostJSON(widgets+"/preview", ofQuestion).AssertOK().Body, `30`)

	// What is of another organization is not there, whatever it is called.
	_, theirs := modeled(t, r.client, r.bia, connect(t, r.client, r.bia, nil), sales())
	drawnThere := drawn(t, r.client, r.bia, theirs)
	for _, source := range []map[string]any{{"model": theirs.ULID}, {"widget": drawnThere}, {"model": "01hzzzzzzzzzzzzzzzzzzzzzzz"}} {
		answer := editor.PostJSON(widgets+"/preview", ask(joinedTo(source, "region", "region")))
		refused(t, answer, http.StatusUnprocessableEntity, "widget.invalid_spec")
		contains(t, answer.Body, `"reason":"source_missing"`)
	}
	refused(t, stranger.PostJSON(widgets+"/preview", ofModel), http.StatusNotFound, "resource.not_found")
	mine := map[string]any{"kind": "model", "datasetUlid": theirs.ULID, "spec": joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss")}
	refused(t, stranger.PostJSON(widgets+"/preview", mine), http.StatusUnprocessableEntity, "widget.invalid_spec")

	r.owner.PatchJSON("/api/v1/datasets/"+r.regions.ULID, map[string]any{"collectionUlid": r.collection}).AssertOK()
	r.restrict()
	for _, body := range []map[string]any{ofModel, ofQuestion} {
		answer := reader.PostJSON(widgets+"/preview", body)
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
		contains(t, answer.Body, `"reason":"source_hidden"`)
	}
	contains(t, r.owner.PostJSON(widgets+"/preview", ofModel).AssertOK().Body, "Sofia")
}

func TestWhatAQuestionCanReadIsTold(t *testing.T) {
	r := reused(t, nil)
	reader, stranger := r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	contains(t, reader.Get(questions+"/source?model="+r.regions.ULID).AssertOK().Body, `{"name":"called","label":"Region","type":"string"}`)
	contains(t, reader.Get(questions+"/source?widget="+r.ofSales).AssertOK().Body, `{"name":"revenue"`)
	table := questions + "/source?table=regions&dataSource=" + r.source.ULID
	contains(t, r.owner.Get(table).AssertOK().Body, `"name":"boss"`)
	refused(t, reader.Get(table), http.StatusForbidden, "auth.forbidden")
	refused(t, r.owner.Get(questions+"/source"), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, r.owner.Get(questions+"/source?model="+r.regions.ULID+"&widget="+r.ofSales), http.StatusUnprocessableEntity, "validation.failed")

	// A model that somebody wrote says how two tables go together.
	both := sales()
	both["tables"] = append(both["tables"].([]any), map[string]any{"alias": "g", "name": "regions"})
	both["joins"] = []any{map[string]any{"left": "o", "right": "g", "type": "left", "cardinality": "many", "on": []any{map[string]any{"left": "region", "right": "name"}}}}
	both["fields"] = append(both["fields"].([]any), map[string]any{"name": "boss", "type": "string", "table": "g", "column": "boss"})
	modeled(t, r.client, r.ana, r.source, both)
	joins := questions + "/joins?model=" + r.sales.ULID
	suggested := `{"source":{"model":"` + r.regions.ULID + `"},"name":"Sales","on":[{"left":"region","op":"=","right":"called"}],"repeats":true}`
	contains(t, reader.Get(joins).AssertOK().Body, suggested)
	lacks(t, reader.Get(joins).Body, `"table"`)
	contains(t, r.owner.Get(joins).AssertOK().Body, `{"source":{"table":"regions"},"name":"regions"`)
	contains(t, r.owner.Get(questions+"/joins?widget="+r.ofSales).AssertOK().Body, `"data":[]`)

	for _, path := range []string{"/source", "/joins"} {
		for _, of := range []string{"?model=" + r.regions.ULID, "?widget=" + r.ofSales, "?table=regions&dataSource=" + r.source.ULID} {
			refused(t, stranger.Get(questions+path+of), http.StatusNotFound, "resource.not_found")
		}
	}
	r.owner.PatchJSON("/api/v1/datasets/"+r.regions.ULID, map[string]any{"collectionUlid": r.collection}).AssertOK()
	r.restrict()
	lacks(t, reader.Get(joins).AssertOK().Body, r.regions.ULID)
	refused(t, reader.Get(questions+"/source?widget="+r.ofSales), http.StatusNotFound, "resource.not_found")
}

// Whoever loses the saved question loses the ones that read it: their numbers would tell of it.
func TestAQuestionClosesWithWhatItReads(t *testing.T) {
	r := reused(t, nil)
	reader := r.client.WithToken(r.leo.Token)
	second := r.make(t, "Second", about(r.ofSales), nil)
	third := r.make(t, "Third", about(second), nil)
	board := arranged(t, r.client, r.ana, "Both", second, third)
	r.owner.PostJSON(board+"/publish", nil).AssertOK()
	for _, widget := range []string{second, third} {
		contains(t, reader.Get(widgets+"/"+widget+"/render").AssertOK().Body, `30`)
		contains(t, reader.Get(rendered(widget, board)).AssertOK().Body, `30`)
	}
	contains(t, reader.Get(widgets+"/"+second).AssertOK().Body, `"dataset":null`)

	r.restrict()
	for _, widget := range []string{second, third} {
		for _, url := range []string{widgets + "/" + widget + "/render", rendered(widget, board)} {
			answer := reader.Get(url)
			refused(t, answer, http.StatusForbidden, "auth.forbidden")
			lacks(t, answer.Body, r.ofSales)
			r.owner.Get(url).AssertOK()
		}
	}
	editor := r.client.WithToken(r.eva.Token)
	refused(t, editor.PostJSON(widgets, map[string]any{"name": "Mine", "kind": "model", "dataSourceUlid": r.source.ULID, "spec": about(second)}),
		http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PostJSON(board+"/public-link", nil), http.StatusNotFound, "resource.not_found")
}

func TestAQuestionDoesNotReadItself(t *testing.T) {
	r := reused(t, nil)
	second := r.make(t, "Second", about(r.ofSales), nil)
	third := r.make(t, "Third", about(second), nil)
	answer := r.owner.PatchJSON(widgets+"/"+second, map[string]any{"spec": about(third)})
	refused(t, answer, http.StatusUnprocessableEntity, "widget.invalid_spec")
	contains(t, answer.Body, "Second → Third → Second")
	contains(t, r.owner.PatchJSON(widgets+"/"+second, map[string]any{"spec": about(second)}).Body, `"reason":"source_cycle"`)

	// Only the rows of an answer can be asked again.
	written := ulidOf(t, r.owner.PostJSON(widgets, map[string]any{
		"name": "SQL", "kind": "sql", "dataSourceUlid": r.source.ULID,
		"spec": map[string]any{"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"}},
	}).AssertStatus(http.StatusCreated).Body)
	contains(t, r.owner.PatchJSON(widgets+"/"+third, map[string]any{"spec": about(written)}).Body, `"reason":"source_columns"`)
}

// What is published goes on as it was, and the draft tells what is missing.
func TestAPublishedQuestionKeepsWhatItReads(t *testing.T) {
	r := reused(t, nil)
	reader := r.client.WithToken(r.leo.Token)
	second := r.make(t, "Second", about(r.ofSales), nil)
	board := arranged(t, r.client, r.ana, "Reuse", second)
	r.owner.PostJSON(board+"/publish", nil).AssertOK()
	smaller := bars("bar")
	smaller["query"].(map[string]any)["filters"] = []any{map[string]any{"field": "region", "op": "=", "value": "north"}}
	r.owner.PatchJSON(widgets+"/"+r.ofSales, map[string]any{"spec": smaller}).AssertOK()
	lacks(t, reader.Get(widgets+"/"+second+"/render").AssertOK().Body, `south`)
	contains(t, reader.Get(rendered(second, board)).AssertOK().Body, `south`)

	contains(t, r.owner.Get(maps+"graph?node=widget:"+second).AssertOK().Body, `"from":"widget:`+r.ofSales+`","to":"widget:`+second+`","kind":"reads"`)
	r.owner.Delete(widgets + "/" + r.ofSales).AssertNoContent()
	contains(t, r.owner.Get(bin).AssertOK().Body, `{"key":"widget.sources","count":1}`)
	contains(t, reader.Get(rendered(second, board)).AssertOK().Body, `south`)
	contains(t, reader.Get(widgets+"/"+second+"/render").Body, `"reason":"source_missing"`)
	answer := r.owner.PostJSON(board+"/publish", nil)
	refused(t, answer, http.StatusUnprocessableEntity, "dashboard.invalid_draft")
	contains(t, answer.Body, "widget.missing_question_source")
}

func TestAQuestionSaysNothingOfTheOneThatItReads(t *testing.T) {
	r := reused(t, nil)
	reader := r.client.WithToken(r.leo.Token)
	secret := ulidOf(t, r.owner.PostJSON(widgets, map[string]any{
		"name": "Quiet layoffs", "kind": "sql", "dataSourceUlid": r.source.ULID,
		"spec": map[string]any{"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"}},
	}).AssertStatus(http.StatusCreated).Body)
	r.owner.PatchJSON(widgets+"/"+secret, map[string]any{"collectionUlid": r.collection}).AssertOK()
	ask := func(widget string) map[string]any {
		return map[string]any{"kind": "model", "dataSourceUlid": r.source.ULID, "spec": about(widget)}
	}
	contains(t, reader.PostJSON(widgets+"/preview", ask(secret)).Body, `"reason":"source_columns"`)
	r.restrict()
	answer := reader.PostJSON(widgets+"/preview", ask(secret))
	refused(t, answer, http.StatusForbidden, "auth.forbidden")
	contains(t, answer.Body, `"reason":"source_hidden"`)
	lacks(t, answer.Body, "Quiet")

	// Nor which name it lost.
	ofBosses := r.make(t, "Bosses", map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"dimensions": []string{"called", "boss"},
	}}, map[string]any{"datasetUlid": r.regions.ULID})
	definition := regionModel()
	definition["fields"] = definition["fields"].([]any)[:1]
	r.owner.PatchJSON("/api/v1/datasets/"+r.regions.ULID, map[string]any{"definition": definition}).AssertOK()
	answer = reader.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "dataSourceUlid": r.source.ULID, "spec": map[string]any{
		"display": map[string]any{"type": "table"}, "query": map[string]any{"source": map[string]any{"widget": ofBosses}, "dimensions": []string{"called"}},
	}})
	refused(t, answer, http.StatusUnprocessableEntity, "widget.invalid_spec")
	contains(t, answer.Body, `"reason":"source_broken"`)
	lacks(t, answer.Body, "boss")
}

// threeInARow publishes a card that reads a question about another question. Neither it nor the one
// in the middle has a model.
func threeInARow(t *testing.T, settings map[string]string) (r *reuse, second, third, board string) {
	t.Helper()
	r = reused(t, settings)
	second = r.make(t, "Second", about(r.ofSales), nil)
	third = r.make(t, "Third", about(second), nil)
	board = arranged(t, r.client, r.ana, "Chain", third)
	r.owner.PostJSON(board+"/publish", nil).AssertOK()

	return r, second, third, board
}

func TestAQuestionAboutAQuestionAboutAnother(t *testing.T) {
	r, second, third, board := threeInARow(t, nil)
	contains(t, r.client.WithToken(r.leo.Token).Get(rendered(third, board)).AssertOK().Body, "south")
	link, _ := (&told{t: t, client: r.client, ana: r.ana, board: board}).link()
	contains(t, r.client.WithToken("").Get(public+link+"/widgets/"+third+"/render").AssertOK().Body, "south")
	token, _ := issued(t, r.client, r.ana, strings.TrimPrefix(board, dashboards+"/"), nil)
	contains(t, r.client.WithToken(token).Get(embed+"/widgets/"+third+"/render").AssertOK().Body, "south")

	graph := r.owner.Get(maps + "graph?node=widget:" + third).AssertOK().Body
	contains(t, graph, `"from":"widget:`+second+`","to":"widget:`+third+`","kind":"reads"`)
	contains(t, graph, `"from":"widget:`+r.ofSales+`","to":"widget:`+second+`","kind":"reads"`)
	// The table is of the model of the first one.
	contains(t, r.owner.Get("/api/v1/organizations/current/data-access-inventory").AssertOK().Body, `"orders"`)
}

func TestAChainOfQuestionsInPages(t *testing.T) {
	settings, seen := printer(t)
	r, _, _, board := threeInARow(t, settings)
	made := summaryOf(t, r.owner.PostJSON(board+"/exports", nil).AssertStatus(http.StatusAccepted).Body)
	if made.Status != models.ExportReady {
		t.Errorf("got %+v", made)
	}
	contains(t, seen(), "south")
	_, exports := (&told{t: t, client: r.client, ana: r.ana, board: board}).link()
	r.client.WithToken("").PostJSON(exports, nil).AssertStatus(http.StatusAccepted)
}

func TestACardThatIsOnlyOnItsDashboard(t *testing.T) {
	r := reused(t, nil)
	editor, reader, stranger := r.client.WithToken(r.eva.Token), r.client.WithToken(r.leo.Token), r.client.WithToken(r.bia.Token)
	board := arranged(t, r.client, r.ana, "Mine")
	other := arranged(t, r.client, r.ana, "Other")
	ulid := strings.TrimPrefix(board, dashboards+"/")
	body := map[string]any{"name": "Quiet revenue", "kind": "model", "datasetUlid": r.sales.ULID, "spec": bars("bar"), "dashboardUlid": ulid}
	refused(t, reader.PostJSON(widgets, body), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.PostJSON(widgets, body), http.StatusNotFound, "resource.not_found")
	card := ulidOf(t, editor.PostJSON(widgets, body).AssertStatus(http.StatusCreated).Body)

	contains(t, editor.Get(widgets+"/"+card).AssertOK().Body, `"dashboard":{"ulid":"`+ulid+`","name":"Mine"}`)
	lacks(t, editor.Get(widgets).AssertOK().Body, card)
	contains(t, editor.Get(widgets+"?dashboard="+ulid).AssertOK().Body, card)
	contains(t, editor.Get("/api/v1/search?q=quiet").AssertOK().Body, `"widgets":[]`)
	refused(t, stranger.Get(widgets+"?dashboard="+ulid), http.StatusNotFound, "resource.not_found")
	editor.PatchJSON(board, map[string]any{"layout": showing(card)}).AssertOK()
	refused(t, editor.PatchJSON(other, map[string]any{"layout": showing(card)}), http.StatusUnprocessableEntity, "dashboard.invalid_draft")
	contains(t, r.owner.PostJSON(widgets, map[string]any{
		"name": "Reads it", "kind": "model", "dataSourceUlid": r.source.ULID, "spec": about(card),
	}).Body, `"reason":"source_private"`)

	// It is where its dashboard is: in its collection, and in the trash.
	refused(t, editor.PatchJSON(widgets+"/"+card, map[string]any{"collectionUlid": r.collection}), http.StatusUnprocessableEntity, "validation.failed")
	reader.Get(widgets + "/" + card + "/render").AssertOK()
	r.owner.PatchJSON(board, map[string]any{"collectionUlid": r.collection}).AssertOK()
	r.restrict()
	refused(t, reader.Get(widgets+"/"+card+"/render"), http.StatusNotFound, "resource.not_found")
	r.owner.Delete(board).AssertNoContent()
	refused(t, r.owner.Get(widgets+"/"+card), http.StatusNotFound, "resource.not_found")
	refused(t, r.owner.PostJSON(binned("widget", "/"+card)+"/restore", nil), http.StatusConflict, "trash.restore_blocked")
	r.owner.PostJSON(binned("dashboard", board)+"/restore", nil).AssertOK()
	contains(t, r.owner.Get(rendered(card, board)+"&mode=draft").AssertOK().Body, `30`)

	refused(t, reader.PatchJSON(widgets+"/"+card, map[string]any{"dashboardUlid": nil}), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PatchJSON(widgets+"/"+card, map[string]any{"dashboardUlid": nil}), http.StatusNotFound, "resource.not_found")
	refused(t, r.owner.PatchJSON(widgets+"/"+card, map[string]any{"dashboardUlid": ulid}), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, r.owner.PatchJSON(widgets+"/"+card, map[string]any{"dashboardUlid": nil}).AssertOK().Body, `"dashboard":null`)
	contains(t, r.owner.Get(widgets).AssertOK().Body, card)
	r.owner.PatchJSON(other, map[string]any{"layout": showing(card)}).AssertOK()
	r.owner.Delete(board).AssertNoContent()
	r.owner.Get(widgets + "/" + card).AssertOK()
}

// However many answers a question reads, the database gets one statement, and the limits of time
// and of rows are the ones of any other.
func TestAQuestionOfManyAnswersIsOneStatement(t *testing.T) {
	// The first question is quick, though not when the race detector looks at it.
	r := reused(t, map[string]string{"MD_STATEMENT_TIMEOUT_MS": "4000"})
	(&told{t: t, source: r.source}).exec(tickets)
	_, of := modeled(t, r.client, r.ana, r.source, ticketModel())
	each := r.make(t, "Each", map[string]any{"display": map[string]any{"type": "table"}, "query": map[string]any{
		"dimensions": []string{"id"}, "metrics": []string{"revenue"},
	}}, map[string]any{"datasetUlid": of.ULID})
	ask := func(op string, query map[string]any) string {
		var joins []any
		for _, name := range []string{"a", "b", "c", "d", "e"} {
			joins = append(joins, map[string]any{"name": name, "type": "inner", "source": map[string]any{"widget": each}, "on": []any{
				map[string]any{"left": "id", "op": op, "right": "id"},
			}})
		}
		query["joins"] = joins
		body := r.owner.PostJSON(widgets+"/preview", map[string]any{
			"kind": "model", "datasetUlid": of.ULID, "spec": map[string]any{"display": map[string]any{"type": "table"}, "query": query},
		}).Body
		sent, err := model.Query[models.QueryRun]().WhereEq("source", "preview").Count(r.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		if sent != 1 {
			t.Errorf("%d statements", sent)
		}
		if _, err := model.Query[models.QueryRun]().WhereEq("source", "preview").Delete(r.client.Context()); err != nil {
			t.Fatal(err)
		}

		return body
	}
	whole := ask("=", map[string]any{"dimensions": []string{"id", "e__revenue"}})
	contains(t, whole, `"truncated":true`)
	began := time.Now()
	contains(t, ask("!=", map[string]any{"metrics": []string{"revenue"}}), `"code":"query.timeout"`)
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestAnEmbedTellsWhatItsLocksDoNotReach(t *testing.T) {
	r := reused(t, nil)
	joined := r.make(t, "Bosses", joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"), map[string]any{"datasetUlid": r.sales.ULID})
	board := arranged(t, r.client, r.ana, "Portal", r.ofSales, joined)
	layout := showing(r.ofSales, joined)
	for _, item := range layout["items"].([]any) {
		item.(map[string]any)["bindings"] = map[string]any{"place": map[string]string{"target": "field", "field": "region", "op": "="}}
	}
	r.owner.PatchJSON(board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "place", "label": "Place", "type": "text"},
	}}).AssertOK()
	r.owner.PostJSON(board+"/publish", nil).AssertOK()
	contains(t, r.owner.PostJSON(board+"/embed-token", map[string]any{"params": map[string]string{"place": "north"}}).AssertStatus(http.StatusCreated).Body, `"readsOthers":["Bosses"]`)
	lacks(t, r.owner.PostJSON(board+"/embed-token", nil).AssertStatus(http.StatusCreated).Body, "readsOthers")

	// Wanda is of a region that sold nothing: only the lock keeps her out of a full join.
	(&told{t: t, source: r.source}).exec(`INSERT INTO regions VALUES ('west', 'Wanda')`)
	whole := joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss")
	whole["query"].(map[string]any)["joins"].([]any)[0].(map[string]any)["type"] = "full"
	r.owner.PatchJSON(widgets+"/"+joined, map[string]any{"spec": whole}).AssertOK()
	r.owner.PostJSON(board+"/publish", nil).AssertOK()
	contains(t, r.owner.Get(rendered(joined, board)).AssertOK().Body, "Wanda")
	ulid := strings.TrimPrefix(board, dashboards+"/")
	locked := map[string]any{"params": map[string]string{"place": "north"}, "latest": true}
	token, _ := issued(t, r.client, r.ana, ulid, locked)
	body := r.client.WithToken(token).Get(embed + "/widgets/" + joined + "/render").AssertOK().Body
	contains(t, body, "Nina")
	lacks(t, body, "Wanda")

	layout["items"].([]any)[1].(map[string]any)["bindings"] = map[string]any{"place": map[string]string{"target": "ignore"}}
	r.owner.PatchJSON(board, map[string]any{"layout": layout}).AssertOK()
	r.owner.PostJSON(board+"/publish", nil).AssertOK()
	refusal := r.owner.PostJSON(board+"/embed-token", locked)
	refused(t, refusal, http.StatusUnprocessableEntity, "validation.failed")
	contains(t, refusal.Body, `"cards":["Bosses"]`)
	refused(t, r.client.WithToken(token).Get(embed+"/dashboards/"+ulid), http.StatusUnauthorized, "embed.invalid_token")
}

// A model is used by what reads it, and not by whatever has its ULID written somewhere.
func TestOnlyWhatReadsAModelUsesIt(t *testing.T) {
	r := reused(t, nil)
	r.make(t, "Reads it", joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"), map[string]any{"datasetUlid": r.sales.ULID})
	named := bars("bar")
	named["display"].(map[string]any)["style"] = map[string]any{"title": r.regions.ULID}
	r.make(t, "Only names it", named, map[string]any{"datasetUlid": r.sales.ULID})
	smaller := regionModel()
	smaller["fields"] = smaller["fields"].([]any)[:1]
	body := r.owner.PatchJSON("/api/v1/datasets/"+r.regions.ULID, map[string]any{"definition": smaller, "anyway": false}).Body
	contains(t, body, `"name":"boss","change":"removed"`)
	contains(t, body, "Reads it")
	lacks(t, body, "Only names it")
}

// The names of a joined question are not the ones of the model, so a click on its numbers opens
// nothing, however it is asked.
func TestAJoinedQuestionOpensNoPoints(t *testing.T) {
	r := reused(t, nil)
	plain := r.make(t, "Plain", bars("bar"), map[string]any{"datasetUlid": r.sales.ULID})
	contains(t, r.owner.Get(widgets+"/"+plain+"/render?points=1").AssertOK().Body, `"points":{`)
	card := r.make(t, "Joined", joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"), map[string]any{"datasetUlid": r.sales.ULID})
	lacks(t, r.owner.Get(widgets+"/"+card+"/render?points=1").AssertOK().Body, `"points":{`)
	for _, step := range []string{`"records":"revenue"`, `"by":{"field":"r__boss"}`, `"by":{"field":"region"}`} {
		reading := url.QueryEscape(`{"path":[{"at":{"@0":"Sofia"},` + step + `}]}`)
		refused(t, r.owner.Get(widgets+"/"+card+"/render?points=1&reading="+reading), http.StatusUnprocessableEntity, "params.invalid")
	}
}
