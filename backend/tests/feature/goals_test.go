package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
	"app/tokens"
)

const goals = "/api/v1/goals"

// plain is the address of a card that is in no dashboard.
func plain(widget string) string { return widgets + "/" + widget + "/render" }

func aim(dataset string) map[string]any {
	return map[string]any{"name": "Team goal", "dataset": dataset, "metric": "revenue", "field": "day"}
}

func amounts(values ...any) map[string]any {
	list := []any{}
	for i := 0; i < len(values); i += 3 {
		list = append(list, map[string]any{"unit": values[i], "startsOn": values[i+1], "value": values[i+2]})
	}

	return map[string]any{"values": list}
}

// aimed is a goal of 310 in January and of 100 in December.
func (w *told) aimed(dataset string) string {
	w.t.Helper()
	owner := w.client.WithToken(w.ana.Token)
	ulid := ulidOf(w.t, owner.PostJSON(goals, aim(dataset)).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(goals+"/"+ulid+"/values", amounts("month", "2026-12-01", 100, "month", "2027-01-01", 310)).AssertOK()

	return ulid
}

func (w *told) followed(dataset, goal, unit string) string {
	w.t.Helper()
	card := overDays(dataset)
	spec := card["spec"].(map[string]any)
	spec["goal"] = map[string]any{"set": goal, "unit": unit}
	spec["display"] = map[string]any{"type": "gauge"}

	return w.make(card)
}

func byMonth(dataset, goal, kind string) map[string]any {
	card := overDays(dataset)
	spec := card["spec"].(map[string]any)
	spec["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "day", "bucket": "month"}}
	spec["display"] = map[string]any{"type": kind, "style": map[string]any{"goals": []any{map[string]any{"set": goal, "label": "Wanted"}}}}

	return card
}

// arrive travels and signs in again, because a session ends after a week without use. It gives
// what Ana does from there on.
func (w *told) arrive(when time.Time) *laraveltest.Client {
	w.t.Helper()
	w.client.TravelTo(when)
	for _, person := range []*tests.Person{&w.ana, &w.eva} {
		var err error
		if person.Token, err = tokens.Issue(w.client.Context(), &person.User, tokens.Session{Method: models.ByPassword}); err != nil {
			w.t.Fatal(err)
		}
	}

	return w.client.WithToken(w.ana.Token)
}

func TestAGaugeFollowsAGoal(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)
	card := w.followed(dataset, goal, "month")

	// Until the 13th there are 1 + 2 + … + 13, of all the days of January.
	w.exec("DELETE FROM days WHERE day > '2027-01-13'")
	body := owner.Get(plain(card)).AssertOK().Body
	contains(t, body, `"value":91`)
	contains(t, body, `"max":310`)
	contains(t, body, `"from":"2027-01-01","to":"2027-01-31"`)
	contains(t, body, `"pace":{"state":"behind","expected":130,"projection":217}`)

	// The next month has no goal: the card is only its number, and says so.
	owner = w.arrive(time.Date(2027, 2, 2, 12, 0, 0, 0, time.UTC))
	w.exec("INSERT INTO days VALUES ('2027-02-01', 7)")
	body = owner.Get(plain(card)).AssertOK().Body
	contains(t, body, `"type":"kpis"`)
	contains(t, body, `"reason":"no_goal"`)
	lacks(t, body, `"value":"98"`)

	// The year is not known from two months.
	contains(t, owner.Get(plain(w.followed(dataset, goal, "year"))).AssertOK().Body, `"reason":"no_goal"`)

	owner.Delete(goals + "/" + goal).AssertNoContent()
	refused(t, owner.Get(plain(card)), http.StatusUnprocessableEntity, "widget.invalid_spec")
	contains(t, owner.Get("/api/v1/trash?type=goal").AssertOK().Body, `"key":"goal.cards"`)
	owner.PostJSON("/api/v1/trash/goal/"+goal+"/restore", nil).AssertOK()
	owner.Get(plain(card)).AssertOK()
}

func TestAGoalIsALineAndAColumn(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)
	bar, table := w.make(byMonth(dataset, goal, "bar")), w.make(byMonth(dataset, goal, "table"))
	draw := func(card string) string { return owner.Get(plain(card)).AssertOK().Body }

	contains(t, draw(bar), `"label":"Wanted"`)
	contains(t, draw(bar), `[100,310]`)
	// December has 31,000 of 100, and January 496 of 310.
	body := draw(table)
	contains(t, body, `"% Wanted"`)
	contains(t, body, `"revenue %":310`)
	contains(t, body, `"revenue %":1.6`)
	lacks(t, body, "md_goal_")

	// A goal is for all the rows: it is not the one of a part of them.
	part := byMonth(dataset, goal, "bar")
	part["spec"].(map[string]any)["query"].(map[string]any)["filters"] = []any{map[string]any{"field": "total", "op": "<", "value": 20}}
	contains(t, draw(w.make(part)), `"Wanted"`) // its author asked for that
	board := arranged(t, w.client, w.ana, "Days", bar)
	layout := showing(bar)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"least": map[string]string{"target": "field", "field": "total", "op": ">="}}
	owner.PatchJSON(board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "least", "label": "Least", "type": "number"},
	}}).AssertOK()
	contains(t, owner.Get(rendered(bar, board)).AssertOK().Body, `"Wanted"`)
	filtered := owner.Get(rendered(bar, board) + "&filters=" + url.QueryEscape(`{"least":5}`)).AssertOK().Body
	lacks(t, filtered, `"Wanted"`)
	contains(t, filtered, `"reason":"no_goal"`)

	// By weekday there are no periods.
	weekly := byMonth(dataset, goal, "bar")
	weekly["spec"].(map[string]any)["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "day", "bucket": "day-of-week"}}
	contains(t, draw(w.make(weekly)), `"reason":"no_goal"`)
}

func TestWhoSeesAndWritesGoals(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	other := tests.Join(t, w.client, "other@example.net", models.Owner, nil)

	reader := w.client.WithToken(leo.Token)
	contains(t, reader.Get(goals).AssertOK().Body, `"canEdit":false`)
	contains(t, reader.Get(goals+"/"+goal).AssertOK().Body, `"value":310`)
	for _, as := range []tests.Person{leo, other} {
		client := w.client.WithToken(as.Token)
		status, code := http.StatusForbidden, "auth.forbidden"
		if as.User.ID == other.User.ID {
			status, code = http.StatusNotFound, "resource.not_found"
			contains(t, client.Get(goals).AssertOK().Body, `"data":[]`)
			refused(t, client.Get(goals+"/"+goal), status, code)
		}
		refused(t, client.PatchJSON(goals+"/"+goal, map[string]any{"name": "Mine"}), status, code)
		refused(t, client.PutJSON(goals+"/"+goal+"/values", amounts("month", "2027-01-01", 1)), status, code)
		refused(t, client.Delete(goals+"/"+goal), status, code)
		refused(t, client.PostJSON(goals, aim(dataset)), status, code)
	}

	// A card of another organization does not reach it either.
	theirs := connect(t, w.client, other, nil)
	_, sold := modeled(t, w.client, other, theirs, sales())
	stolen := map[string]any{"name": "Stolen", "kind": "model", "datasetUlid": sold.ULID, "spec": map[string]any{
		"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "gauge"},
		"goal": map[string]any{"set": goal, "unit": "month"},
	}}
	client := w.client.WithToken(other.Token)
	if made := client.PostJSON(widgets, stolen); made.Status == http.StatusCreated {
		refused(t, client.Get(plain(ulidOf(t, made.Body))), http.StatusUnprocessableEntity, "widget.invalid_spec")
	}

	// Next to a part of the rows, a goal for all of them would say something false.
	bar := w.make(byMonth(dataset, goal, "bar"))
	contains(t, reader.Get(plain(bar)).AssertOK().Body, `"Wanted"`)
	owner := w.client.WithToken(w.ana.Token)
	rules := policy{t, owner, "/api/v1/datasources/" + w.source.ULID + "/row-policy"}
	rules.save([]map[string]any{{"name": "days", "mode": "filter", "column": "day", "grants": []map[string]any{to("user", leo.User.ULID, "2027-01-02")}}})
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()
	lacks(t, reader.Get(plain(bar)).AssertOK().Body, `"Wanted"`)
	contains(t, reader.Get(goals).AssertOK().Body, `"data":[]`)
	refused(t, reader.Get(goals+"/"+goal), http.StatusNotFound, "resource.not_found")
	contains(t, owner.Get(plain(bar)).AssertOK().Body, `"Wanted"`)
}

func TestHowAGoalIsDoing(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)
	now := goals + "/" + goal + "/now"
	w.exec("DELETE FROM days WHERE day > '2027-01-13'")
	body := owner.Get(now).AssertOK().Body
	contains(t, body, `"unit":"month"`)
	contains(t, body, `"value":91,"max":310`)
	contains(t, body, `"pace":{"state":"behind","expected":130,"projection":217}`)
	contains(t, fmt.Sprint(connected(t, w.client, w.ana, "get_goal_progress").must("get_goal_progress", map[string]any{"goalUlid": goal})), "behind")

	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	other := tests.Join(t, w.client, "other@example.net", models.Owner, nil)
	reader := w.client.WithToken(leo.Token)
	contains(t, reader.Get(now).AssertOK().Body, `"value":91`)
	refused(t, w.client.WithToken(other.Token).Get(now), http.StatusNotFound, "resource.not_found")

	// A month that begins without a row is not behind, and one without a goal says nothing.
	owner = w.arrive(time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	contains(t, owner.Get(now).AssertOK().Body, `"data":null`)
	owner.PutJSON(goals+"/"+goal+"/values", amounts("month", "2027-02-01", 28)).AssertOK()
	body = owner.Get(now).AssertOK().Body
	contains(t, body, `"value":0,"max":28`)
	contains(t, body, `"pace":{"state":"on_pace","expected":1}`)

	owner.PatchJSON("/api/v1/datasets/"+dataset, map[string]any{"definition": map[string]any{
		"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "days"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "d", "column": "day"},
			map[string]any{"name": "total", "type": "number", "table": "d", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "label": "Total sold", "agg": "sum", "field": "total"}},
	}}).AssertOK()
	contains(t, owner.Get(goals).AssertOK().Body, `"metric":"revenue","metricLabel":"Total sold"`)
}

func TestASumOfBlankNumbersIsNotZero(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	card := w.followed(dataset, w.aimed(dataset), "month")
	w.exec("DELETE FROM days WHERE day > '2026-12-31'")
	contains(t, owner.Get(plain(card)).AssertOK().Body, `"value":0`)
	w.exec("INSERT INTO days VALUES ('2027-01-05', NULL)")
	w.client.Travel(2 * time.Hour)
	owner.Get(plain(card)).AssertStatus(http.StatusUnprocessableEntity)
	w.exec("INSERT INTO days VALUES ('2027-01-06', 4)")
	w.client.Travel(2 * time.Hour)
	contains(t, owner.Get(plain(card)).AssertOK().Body, `"value":4`)
}

func TestTheValuesOfAGoal(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := goals + "/" + w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)

	// Only what is sent changes, and a null erases.
	body := owner.PutJSON(goal+"/values", amounts("month", "2026-12-01", nil, "year", "2027-01-01", 5000.5)).AssertOK().Body
	contains(t, body, `"values":[{"unit":"year","startsOn":"2027-01-01","value":5000.5},{"unit":"month","startsOn":"2027-01-01","value":310}]`)
	for name, values := range map[string]map[string]any{
		"not a first day": amounts("month", "2027-01-02", 1),
		"twice":           amounts("month", "2027-01-01", 1, "month", "2027-01-01", 2),
		"negative":        amounts("month", "2027-01-01", -1),
		"no such unit":    amounts("quarter", "2027-01-01", 1),
		"no such day":     amounts("day", "2027-02-30", 1),
		"too large":       amounts("day", "2027-02-20", 1e15),
	} {
		if answer := owner.PutJSON(goal+"/values", values); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
	for field, wrong := range map[string]string{"metric": "nothing", "field": "total", "kind": "other"} {
		refused(t, owner.PatchJSON(goal, map[string]any{field: wrong}), http.StatusUnprocessableEntity, "validation.failed")
	}
	contains(t, owner.PatchJSON(goal, map[string]any{"kind": "limit"}).AssertOK().Body, `"kind":"limit"`)

	sheet := sent{name: "goals.csv", content: "month;amount\n01/2027;1.234,50\n2027-02;10\nTotal;<img src=x>\n03/2027;abc\n02/2027;11\n", fields: map[string]string{"unit": "month", "locale": "pt-BR"}}
	body = sheet.at(t, w.client, w.ana, goals+"/spreadsheet").AssertOK().Body
	contains(t, body, `"values":[{"unit":"month","startsOn":"2027-01-01","value":1234.5},{"unit":"month","startsOn":"2027-02-01","value":10}]`)
	for _, reason := range []string{"period", "number", "repeated"} {
		contains(t, body, `"reason":"`+reason+`"`)
	}
	lacks(t, owner.Get(goal).AssertOK().Body, "1234.5") // nothing was saved
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	refused(t, sheet.at(t, w.client, leo, goals+"/spreadsheet"), http.StatusForbidden, "auth.forbidden")
}

func TestAnAlertTellsWhenAGoalChanges(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	w.exec("DELETE FROM days WHERE day > '2027-01-13'")
	goal := w.aimed(dataset)
	w.widget = w.followed(dataset, goal, "month")
	preview := w.client.WithToken(w.eva.Token).PostJSON(widgets+"/"+w.widget+"/alerts/preview", map[string]any{
		"metricPath": "goal", "aggregation": "goal", "operator": "eq", "threshold": 0,
	}).AssertOK().Body
	contains(t, preview, `"state":"behind"`)
	alert := w.alert(map[string]any{"aggregation": "goal", "recipients": []string{}, "cooldownMinutes": 0})

	// Nobody could be told, so it is not told yet.
	w.hook.set(http.StatusInternalServerError, nil)
	w.run()
	told := w.hook.count()
	w.hook.set(http.StatusOK, nil)
	w.client.Travel(15 * time.Minute) // what a failure waits
	w.run()
	w.expect(0, told+1)
	contains(t, w.hook.messages[told], `"state":"behind"`)
	w.shows(alert, `"status":"accepted"`)

	w.client.Travel(2 * time.Hour)
	w.run()
	w.expect(0, told+1) // it is still behind
	w.exec("INSERT INTO days VALUES ('2027-01-12', 100)")
	w.client.Travel(2 * time.Hour)
	w.run()
	w.expect(0, told+2)
	contains(t, w.hook.messages[told+1], `"state":"on_pace"`)

	// A month that begins well is no news, and one without a goal cannot be looked at.
	w.client.WithToken(w.ana.Token).PutJSON(goals+"/"+goal+"/values", amounts("month", "2027-02-01", 28)).AssertOK()
	w.exec("INSERT INTO days VALUES ('2027-02-01', 9)")
	w.arrive(time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	w.run()
	w.expect(0, told+2)
	w.shows(alert, `"status":"quiet"`)
	w.arrive(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	w.run()
	w.expect(0, told+2)
	w.shows(alert, `"reason":"goal_unavailable"`)
}

func TestAPackageLeavesTheGoalsBehind(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	board := arranged(t, w.client, w.ana, "Days", w.followed(dataset, goal, "month"), w.make(byMonth(dataset, goal, "bar")))
	file := w.client.WithToken(w.ana.Token).Get(packages + "export?dashboard=" + strings.TrimPrefix(board, dashboards+"/")).AssertOK().Body
	contains(t, file, `"type":"kpis"`)
	if strings.Contains(file, goal) {
		t.Error("the file names a goal of the organization")
	}
}

func TestPeopleOutsideSeeGoalsOnlyWhenTheAuthorSaysSo(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	goal := w.aimed(dataset)
	owner := w.client.WithToken(w.ana.Token)
	bar, gauge := w.make(byMonth(dataset, goal, "bar")), w.followed(dataset, goal, "month")
	board := arranged(t, w.client, w.ana, "Days", bar, gauge)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	visitor := w.client.WithToken("")
	shows := func(who string, visitor *laraveltest.Client, address string, want bool) {
		t.Helper()
		for _, card := range []string{bar, gauge} {
			// Asking for it in the address changes nothing.
			body := visitor.Get(address + "/widgets/" + card + "/render?goals=true").AssertOK().Body
			for _, sign := range []string{"Wanted", "Team goal", "[100,310]", `"max":310`, `"pace"`, "no_goal"} {
				if !want && strings.Contains(body, sign) {
					t.Errorf("%s: %q tells that there is a goal: %s", who, sign, body)
				}
			}
			if want && !strings.Contains(body, "[100,310]") && !strings.Contains(body, `"max":310`) {
				t.Errorf("%s: the goal is missing: %s", who, body)
			}
		}
	}

	made := owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated)
	contains(t, made.Body, `"goals":false`)
	token := linked(t, made).Token
	shows("new link", visitor, public+token, false)
	contains(t, owner.PostJSON(board+"/public-link", map[string]any{"goals": true}).AssertOK().Body, `"goals":true`)
	shows("link with goals", visitor, public+token, true)
	contains(t, owner.PostJSON(board+"/public-link", map[string]any{"ai": false}).AssertOK().Body, `"goals":true`)
	owner.PostJSON(board+"/public-link", map[string]any{"goals": false}).AssertOK()
	shows("link without them again", visitor, public+token, false)

	ulid := strings.TrimPrefix(board, dashboards+"/")
	without, _ := issued(t, w.client, w.ana, ulid, nil)
	with, _ := issued(t, w.client, w.ana, ulid, map[string]any{"goals": true})
	shows("token", w.client.WithToken(without), embed, false)
	shows("token with goals", w.client.WithToken(with), embed, true)
}

func TestAGoalIsTheNumberOfAnotherCard(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	w.exec("DELETE FROM days WHERE day > '2027-01-13'") // 91 in January, and 31,000 before
	wanted := w.make(overDays(dataset, map[string]any{"field": "day", "op": ">=", "value": "2027-01-01"}))
	line := []any{map[string]any{"card": wanted, "label": "Wanted"}}
	aiming := func(kind string) string {
		card := byMonth(dataset, "", kind)
		card["spec"].(map[string]any)["display"].(map[string]any)["style"] = map[string]any{"goals": line}

		return w.make(card)
	}
	bar, table := aiming("bar"), aiming("table")
	const goal = `"goals":[{"label":"Wanted","value":91`
	contains(t, owner.Get(plain(bar)).AssertOK().Body, goal)
	contains(t, owner.Get(plain(table)).AssertOK().Body, `"label":"% Wanted"`)
	typed := w.make(map[string]any{"name": "Typed", "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql": "SELECT day, total FROM days", "display": map[string]any{"type": "bar", "style": map[string]any{"goals": line}},
	}})
	contains(t, owner.Get(plain(typed)).AssertOK().Body, goal)

	// One point of the chart is not compared with the number of all the rows.
	point := into(owner, widgets+"/"+bar, going(map[string]any{"at": map[string]any{"@0": "2027-01-01"}})).AssertOK().Body
	contains(t, point, `"type":"bar"`)
	lacks(t, point, `"goals"`)

	// Two cards that name each other are drawn, each without the other.
	first := owner.Get(widgets + "/" + wanted).AssertOK()
	contains(t, first.Body, `"kpis"`)
	circle := overDays(dataset)
	circle["spec"].(map[string]any)["display"] = map[string]any{"type": "kpis", "style": map[string]any{"goals": []any{map[string]any{"card": bar}}}}
	contains(t, owner.Get(plain(w.make(circle))).AssertOK().Body, `"reason":"no_goal"`)

	// Visitors have only what was published with it.
	visit := func(board string) string {
		owner.PostJSON(board+"/publish", nil).AssertOK()
		token := linked(t, owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated)).Token

		return w.client.WithToken("").Get(public + token + "/widgets/" + bar + "/render").AssertOK().Body
	}
	lacks(t, visit(arranged(t, w.client, w.ana, "Alone", bar)), "Wanted")
	contains(t, visit(arranged(t, w.client, w.ana, "Together", bar, wanted)), goal)

	// Nor does a card of somebody else give its number.
	other := tests.Join(t, w.client, "other@example.net", models.Owner, nil)
	_, sold := modeled(t, w.client, other, connect(t, w.client, other, nil), sales())
	stolen := map[string]any{"name": "Stolen", "kind": "model", "datasetUlid": sold.ULID, "spec": map[string]any{
		"query":   map[string]any{"metrics": []string{"revenue"}, "dimensions": []any{map[string]any{"field": "region"}}},
		"display": map[string]any{"type": "bar", "style": map[string]any{"goals": line}},
	}}
	theirs := w.client.WithToken(other.Token)
	body := theirs.Get(plain(ulidOf(t, theirs.PostJSON(widgets, stolen).AssertStatus(http.StatusCreated).Body))).AssertOK().Body
	lacks(t, body, "Wanted")
	contains(t, body, `"reason":"no_goal"`)

	owner.Delete(widgets + "/" + wanted)
	contains(t, owner.Get(plain(bar)).AssertOK().Body, `"reason":"no_goal"`)
}

// TestALimitIsTheNumberOfAnotherCard is about the end of a gauge, its bands, a rule of color and an
// alert, for who sees the other card and for who does not.
func TestALimitIsTheNumberOfAnotherCard(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	card := func(name, display string, style map[string]any) string {
		return w.make(map[string]any{"name": name, "kind": "model", "datasetUlid": w.dataset.ULID, "spec": map[string]any{
			"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": display, "style": style},
		}})
	}
	wanted := card("Wanted", "kpis", nil) // 35
	goal := map[string]any{"card": wanted, "label": "Wanted"}
	gauge := card("Gauge", "gauge", map[string]any{"goals": []any{goal}, "zones": []any{
		map[string]any{"share": 0.6, "tone": "neg"}, map[string]any{"card": wanted, "tone": "pos"},
	}})
	light := card("Light", "kpis", map[string]any{"goals": []any{goal}, "conditions": []any{
		map[string]any{"col": "revenue", "kind": "rule", "op": ">=", "card": wanted, "tone": "pos", "label": "There"},
		map[string]any{"col": "revenue", "kind": "rule", "op": ">", "value": 0, "tone": "warn", "label": "Not there"},
	}})
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	reader := w.client.WithToken(leo.Token)
	drawn := func(of *laraveltest.Client, card string) string { return of.Get(plain(card)).AssertOK().Body }
	for _, one := range []*laraveltest.Client{owner, reader} {
		contains(t, drawn(one, gauge), `"max":35`)
		contains(t, drawn(one, gauge), `"zones":[{"upTo":21,"tone":"neg"},{"upTo":35,"tone":"pos"}]`)
		contains(t, drawn(one, light), `"There"`)
	}

	of := func(card string, threshold int) string {
		return owner.PostJSON(widgets+"/"+card+"/alerts/preview", map[string]any{
			"metricPath": map[string]string{gauge: "value", light: "Revenue"}[card], "operator": "lt", "threshold": threshold, "aggregation": "of_goal",
		}).AssertOK().Body
	}
	contains(t, of(gauge, 100), `"value":100`)
	contains(t, of(light, 101), `"value":100`)

	private := filed(t, w.client, w.ana, "Private")
	owner.PutJSON("/api/v1/collections/"+private+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(widgets+"/"+wanted, map[string]any{"collectionUlid": private, "confirmAccess": true}).AssertOK()
	for card, gone := range map[string][]string{gauge: {`"zones"`, "Wanted", `"max"`}, light: {"There", "Wanted", `"look"`}} {
		body := drawn(reader, card)
		contains(t, body, `"type":"kpis"`)
		contains(t, body, `"reason":"no_goal"`)
		for _, text := range gone {
			lacks(t, body, text)
		}
		lacks(t, drawn(owner, card), `"reason":"no_goal"`)
	}

	// The copy of a dashboard reads its own cards.
	board := arranged(t, w.client, w.ana, "Both", gauge, wanted)
	owner.PostJSON(board+"/copies", map[string]any{"name": "Copy", "copyCards": true}).AssertStatus(http.StatusCreated)
	found, err := model.Query[models.Widget]().WhereRaw("CAST(spec AS TEXT) LIKE ?", "%"+wanted+"%").Count(w.client.Context())
	if err != nil || found != 2 { // the two that were made here
		t.Error(found, "cards read the first one", err)
	}
}

func TestAGoalOfACardThatTheReaderDoesNotSee(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	wanted := w.make(overDays(dataset))
	card := byMonth(dataset, "", "bar")
	card["spec"].(map[string]any)["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": wanted, "label": "Wanted"}}}
	bar := w.make(card)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	reader := w.client.WithToken(leo.Token)
	contains(t, reader.Get(plain(bar)).AssertOK().Body, `"Wanted"`)

	private := filed(t, w.client, w.ana, "Private")
	owner.PutJSON("/api/v1/collections/"+private+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(widgets+"/"+wanted, map[string]any{"collectionUlid": private, "confirmAccess": true}).AssertOK()
	reader.Get(plain(wanted)).AssertNotFound()
	lacks(t, reader.Get(plain(bar)).AssertOK().Body, `"Wanted"`)
	contains(t, owner.Get(plain(bar)).AssertOK().Body, `"Wanted"`)
}

func TestAGoalOfACardThatReadsWhatTheReaderDoesNotSee(t *testing.T) {
	r := reused(t, nil)
	sales := map[string]any{"datasetUlid": r.sales.ULID}
	wanted := r.make(t, "Total", map[string]any{"display": map[string]any{"type": "kpis"}, "query": map[string]any{
		"joins": []any{map[string]any{"name": "r", "type": "inner", "source": map[string]any{"widget": r.ofSales}, "on": []any{
			map[string]any{"left": "region", "right": "region"},
		}}}, "metrics": []string{"revenue"},
	}}, sales)
	table := bars("table")
	table["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": wanted, "label": "Wanted"}}}
	card := r.make(t, "Revenue", table, sales)
	reader := r.client.WithToken(r.leo.Token)
	var made struct{ Data models.ExportSummary }
	body := reader.PostJSON(widgets+"/"+card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted).Body
	if err := json.Unmarshal([]byte(body), &made, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	file := files + "/" + made.Data.ULID + "/file"
	contains(t, reader.Get(file).AssertOK().Body, "% Wanted")
	theirs := ulidOf(t, r.owner.PostJSON(widgets+"/"+card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted).Body)
	refused(t, r.owner.PostJSON(files+"/"+theirs+"/close", map[string]any{"name": "March"}), http.StatusUnprocessableEntity, "report.borrows")
	contains(t, reader.Get(plain(card)).AssertOK().Body, "% Wanted")

	r.restrict()
	refused(t, reader.Get(plain(wanted)), http.StatusForbidden, "auth.forbidden")
	contains(t, reader.Get(plain(card)).AssertOK().Body, `"reason":"no_goal"`)
	refused(t, reader.Get(file), http.StatusForbidden, "export.outdated")
	contains(t, r.owner.Get(plain(card)).AssertOK().Body, "% Wanted")

	// One that is only for a dashboard has a number there, and none in another place.
	board := arranged(t, r.client, r.ana, "Together", card, wanted)
	other := arranged(t, r.client, r.ana, "Apart", card)
	place, err := model.Query[models.Dashboard]().WhereEq("ulid", strings.TrimPrefix(board, dashboards+"/")).First(r.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Query[models.Widget]().WhereEq("ulid", wanted).Update(r.client.Context(), db.Values{"dashboard_id": place.ID}); err != nil {
		t.Fatal(err)
	}
	on := func(board string) string {
		return r.owner.Get(plain(card) + "?dash=" + strings.TrimPrefix(board, dashboards+"/")).AssertOK().Body
	}
	contains(t, on(board), "% Wanted")
	contains(t, on(other), `"reason":"no_goal"`)
}

func TestABorrowedGoalIsOfTheRowsOfWhoeverReads(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	owner := client.WithToken(ana.Token)
	policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}.
		save(only("region", to("user", eva.User.ULID, "north"), to("user", leo.User.ULID, "south")))
	_, dataset := modeled(t, client, ana, source, sales())
	saved := func(name string, spec map[string]any) string {
		return ulidOf(t, owner.PostJSON(widgets, map[string]any{"name": name, "kind": "model", "datasetUlid": dataset.ULID, "spec": spec}).AssertStatus(http.StatusCreated).Body)
	}
	wanted := saved("Wanted", map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis"}})
	chart := bars("bar")
	chart["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": wanted, "label": "Wanted"}}}
	card := saved("Revenue", chart)
	// Twice each, so that the second time may come from what was kept for somebody.
	for range 2 {
		for _, reader := range []struct {
			token string
			goal  string
		}{{ana.Token, "35"}, {eva.Token, "5"}, {leo.Token, "30"}} {
			contains(t, client.WithToken(reader.token).Get(plain(card)).AssertOK().Body, `"goals":[{"label":"Wanted","value":`+reader.goal)
		}
	}
}

func TestADigestHasTheGoalWhileItsOwnerSeesTheOtherCard(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	card := func(name string, spec map[string]any) string {
		return w.make(map[string]any{"name": name, "kind": "model", "datasetUlid": w.dataset.ULID, "spec": spec})
	}
	wanted := card("Team", map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis"}})
	table := bars("table")
	table["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": wanted, "label": "Wanted"}}}
	w.board = arranged(t, w.client, w.ana, "With a goal", card("Revenue", table))
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	url := w.subscription(map[string]any{"channels": []string{}})
	send := func() string {
		owner.PostJSON(url+"/send", nil).AssertStatus(http.StatusAccepted)
		emails := w.sent.Emails()

		return emails[len(emails)-1].HTML
	}
	contains(t, send(), "% Wanted")

	// Eva, who made it, does not see the other card any more. Ana, who sends it now, still does.
	private := filed(t, w.client, w.ana, "Private")
	owner.PutJSON("/api/v1/collections/"+private+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(widgets+"/"+wanted, map[string]any{"collectionUlid": private, "confirmAccess": true}).AssertOK()
	left := send()
	contains(t, left, "south")
	lacks(t, left, "Wanted")
	w.expect(2, 0)
}

// branched is a model with the days of two branches, 10 each in the north and 5 in the south, and a
// goal by branch: 400 and 100 in January, and 450 for everybody.
func (w *told) branched() (dataset, goal string) {
	w.t.Helper()
	w.exec("CREATE TABLE takings (day TEXT, branch TEXT, amount REAL)")
	for day := 1; day <= 13; day++ {
		w.exec(fmt.Sprintf("INSERT INTO takings VALUES ('2027-01-%02d', 'north', 10), ('2027-01-%02d', 'south', 5)", day, day))
	}
	owner := w.client.WithToken(w.ana.Token)
	dataset = ulidOf(w.t, owner.PostJSON("/api/v1/datasets", map[string]any{"name": "Takings", "dataSourceUlid": w.source.ULID, "definition": map[string]any{
		"primary": "t", "tables": []any{map[string]any{"alias": "t", "name": "takings"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "t", "column": "day"},
			map[string]any{"name": "branch", "type": "string", "table": "t", "column": "branch"},
			map[string]any{"name": "amount", "type": "number", "table": "t", "column": "amount"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "amount"}},
	}}).AssertStatus(http.StatusCreated).Body)
	wanted := aim(dataset)
	wanted["by"] = "branch"
	goal = ulidOf(w.t, owner.PostJSON(goals, wanted).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(goals+"/"+goal+"/values", map[string]any{"values": []any{
		map[string]any{"unit": "month", "startsOn": "2027-01-01", "value": 450},
		map[string]any{"part": "north", "unit": "month", "startsOn": "2027-01-01", "value": 400},
		map[string]any{"part": "south", "unit": "month", "startsOn": "2027-01-01", "value": 100},
	}}).AssertOK()

	return dataset, goal
}

// limit leaves to Eva the rows of one branch.
func (w *told) limit(branch string) {
	w.t.Helper()
	rules := only("branch", to("user", w.eva.User.ULID, branch))
	rules[0]["name"] = "takings"
	policies := policy{w.t, w.client.WithToken(w.ana.Token), "/api/v1/datasources/" + w.source.ULID + "/row-policy"}
	policies.save(rules)
	policies.client.PutJSON(policies.url+"/protection", map[string]any{"mode": "rules", "baseline": policies.baseline(), "open": []any{}}).AssertOK()
}

func TestAGoalForEachPartOfTheRows(t *testing.T) {
	w := tell(t, nil)
	dataset, goal := w.branched()
	owner := w.client.WithToken(w.ana.Token)
	gauge := w.followed(dataset, goal, "month")
	contains(t, owner.Get(plain(gauge)).AssertOK().Body, `"max":450`)

	// A chart by branch has the goal of each one.
	table := overDays(dataset)
	spec := table["spec"].(map[string]any)
	spec["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "branch"}}
	spec["query"].(map[string]any)["filters"] = []any{
		map[string]any{"field": "day", "op": ">=", "value": "2027-01-01"}, map[string]any{"field": "day", "op": "<=", "value": "2027-01-31"},
	}
	spec["display"] = map[string]any{"type": "table", "style": map[string]any{"goals": []any{map[string]any{"set": goal, "label": "Wanted"}}}}
	body := owner.Get(plain(w.make(table))).AssertOK().Body
	contains(t, body, "% Wanted")
	contains(t, body, `{"branch":"north","revenue":130,"revenue %":0.325}`)
	contains(t, body, `{"branch":"south","revenue":65,"revenue %":0.65}`)

	// A filter of the dashboard leaves the goal of what it keeps, and of nothing else.
	board := arranged(t, w.client, w.ana, "Branches", gauge)
	layout := showing(gauge)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"where": map[string]string{"target": "field", "field": "branch"}}
	owner.PatchJSON(board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "where", "label": "Where", "type": "select", "multiple": true, "options": []string{"north", "south", "west"}},
	}}).AssertOK()
	owner.PostJSON(board+"/publish", nil).AssertOK()
	filtered := func(values ...string) string {
		return owner.Get(rendered(gauge, board) + "&filters=" + url.QueryEscape(`{"where":"`+strings.Join(values, ",")+`"}`)).AssertOK().Body
	}
	contains(t, filtered("north"), `"max":400`)
	contains(t, filtered("north", "south"), `"max":500`)
	contains(t, filtered("north", "west"), `"reason":"no_goal"`)

	// The page of the goal has each one.
	now := owner.Get(goals + "/" + goal + "/now").AssertOK().Body
	contains(t, now, `{"part":"north","value":130,"target":400,"state":"behind"`)
	contains(t, now, `"part":"south","value":65,"target":100,"state":"on_pace"`)
}

// TestWhoReadsAPartHasTheGoalOfThatPart, and hears of no other.
func TestWhoReadsAPartHasTheGoalOfThatPart(t *testing.T) {
	w := tell(t, nil)
	dataset, goal := w.branched()
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	gauge := w.followed(dataset, goal, "month")
	plainGoal := ulidOf(t, owner.PostJSON(goals, aim(dataset)).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(goals+"/"+plainGoal+"/values", amounts("month", "2027-01-01", 777)).AssertOK()
	ofAll := w.followed(dataset, plainGoal, "month")
	w.limit("south")

	contains(t, eva.Get(plain(gauge)).AssertOK().Body, `"max":100`)
	contains(t, owner.Get(plain(gauge)).AssertStatus(http.StatusOK).Body, `"max":450`)
	for _, card := range []string{gauge, ofAll} {
		body := eva.Get(plain(card)).AssertOK().Body
		for _, number := range []string{"450", "400", "777"} {
			lacks(t, body, number)
		}
	}
	contains(t, eva.Get(plain(ofAll)).AssertOK().Body, `"reason":"no_goal"`)
	lacks(t, eva.Get(goals).AssertOK().Body, goal)
	eva.Get(goals + "/" + goal).AssertNotFound()
	eva.Get(goals + "/" + goal + "/now").AssertNotFound()

	w.limit("nowhere")
	lacks(t, eva.Get(plain(gauge)).AssertOK().Body, `"max"`)
}

func TestTheValuesOfThePartsOfAGoal(t *testing.T) {
	w := tell(t, nil)
	_, goal := w.branched()
	owner, url := w.client.WithToken(w.ana.Token), goals+"/"+goal
	one := func(part any) map[string]any {
		return map[string]any{"values": []any{map[string]any{"part": part, "unit": "month", "startsOn": "2027-01-01", "value": nil}}}
	}
	owner.PutJSON(url+"/values", one("north")).AssertOK()
	body := owner.Get(url).AssertOK().Body
	contains(t, body, `"by":"branch"`)
	contains(t, body, `{"part":"south","unit":"month","startsOn":"2027-01-01","value":100}`)
	contains(t, body, `{"unit":"month","startsOn":"2027-01-01","value":450}`)
	lacks(t, body, "north")

	for _, by := range []string{"day", "nothing", "@customer"} { // it is not a connection of many databases
		refused(t, owner.PatchJSON(url, map[string]any{"by": by}), http.StatusUnprocessableEntity, "validation.failed")
	}
	owner.PatchJSON(url, map[string]any{"name": "The same"}).AssertOK()
	contains(t, owner.Get(url).AssertOK().Body, "south")
	owner.PatchJSON(url, map[string]any{"by": nil}).AssertOK()
	body = owner.Get(url).AssertOK().Body
	lacks(t, body, "south")
	contains(t, body, "450")
	refused(t, owner.PutJSON(url+"/values", one("south")), http.StatusUnprocessableEntity, "validation.failed")
}
