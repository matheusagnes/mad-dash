package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// dated is a table where each day of January 2027 is worth its number, and the days of
// December are worth 1000.
func (w *told) dated() (dataset string) {
	w.t.Helper()
	w.exec(`CREATE TABLE days (day TEXT, total REAL);
		WITH RECURSIVE d(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM d WHERE n < 61)
		INSERT INTO days SELECT date('2026-12-01', '+' || n || ' days'), CASE WHEN n < 31 THEN 1000 ELSE n - 30 END FROM d`)
	_, stored := modeled(w.t, w.client, w.ana, w.source, map[string]any{
		"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "days"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "d", "column": "day"},
			map[string]any{"name": "total", "type": "number", "table": "d", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	})

	return stored.ULID
}

func (w *told) make(widget map[string]any) string {
	w.t.Helper()

	return ulidOf(w.t, w.client.WithToken(w.ana.Token).PostJSON(widgets, widget).AssertStatus(http.StatusCreated).Body)
}

func overDays(dataset string, filters ...any) map[string]any {
	return map[string]any{"name": "Total", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
		"query": map[string]any{"metrics": []string{"revenue"}, "filters": filters}, "display": map[string]any{"type": "kpis"},
	}}
}

// worth is the number on a card.
func worth(t *testing.T, response *webtest.Response) float64 {
	t.Helper()
	var answer struct {
		Data struct {
			Block struct {
				Items []struct{ Value string }
			} `json:"block"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if len(answer.Data.Block.Items) != 1 {
		t.Fatalf("no number in %s", response.Body)
	}
	number, err := strconv.ParseFloat(answer.Data.Block.Items[0].Value, 64)
	if err != nil {
		t.Fatal(err)
	}

	return number
}

func TestAPeriodMovesWithTheDaysOfTheOrganization(t *testing.T) {
	w := tell(t, nil)
	if err := model.Update(w.client.Context(), &w.ana.Organization, db.Values{"timezone": "America/Sao_Paulo"}); err != nil {
		t.Fatal(err)
	}
	dataset := w.dated()
	bound := w.make(overDays(dataset))
	written := w.make(map[string]any{"name": "SQL", "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql":     "SELECT SUM(total) AS total FROM days WHERE day >= :when_from AND day <= :when_to",
		"params":  []any{map[string]any{"name": "when", "type": "date_range", "default": "this-month"}},
		"display": map[string]any{"type": "kpis"},
	}})
	fixed := w.make(overDays(dataset, map[string]any{"field": "day", "op": "=", "value": "last-2-days"}))

	owner := w.client.WithToken(w.ana.Token)
	layout := showing(bound, written, fixed)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"when": map[string]string{"target": "field", "field": "day"}}
	owner.PatchJSON(w.board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "when", "label": "When", "type": "date_range", "default": "last-2-days"},
	}}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	contains(t, owner.Get(w.board).AssertOK().Body, `"default":"last-2-days"`)

	board := strings.TrimPrefix(w.board, dashboards+"/")
	link := owner.PostJSON(dashboards+"/"+board+"/public-link", nil).AssertStatus(http.StatusCreated)
	var shared struct {
		Data struct{ Token string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(link.Body), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	visitor := public + shared.Data.Token
	contains(t, w.client.Get(visitor).AssertOK().Body, `"timezone":"America/Sao_Paulo"`)
	free, _ := issued(t, w.client, w.ana, board, map[string]any{"allow": []string{"when"}, "ttl": 86400})
	held, _ := issued(t, w.client, w.ana, board, map[string]any{"params": map[string]any{"when": "last-1-day"}, "ttl": 86400})

	check := func(name string, response *webtest.Response, want float64) {
		t.Helper()
		if got := worth(t, response); got != want {
			t.Errorf("%s at %s: got %v, want %v", name, w.client.Now(), got, want)
		}
	}
	at := func(yesterday float64) { // the 12th is worth 12
		t.Helper()
		lastTwo := yesterday + yesterday - 1
		for _, widget := range []string{bound, written, fixed} {
			check("studio", owner.Get(rendered(widget, w.board)), lastTwo)
			check("public", w.client.Get(visitor+"/widgets/"+widget+"/render"), lastTwo)
			check("embed", w.client.WithToken(free).Get(embed+"/widgets/"+widget+"/render"), lastTwo)
		}
		for _, widget := range []string{bound, written} {
			check("locked", w.client.WithToken(held).Get(embed+"/widgets/"+widget+"/render"), yesterday)
			chosen := "&filters=" + url.QueryEscape(`{"when":"yesterday..today"}`)
			check("chosen", owner.Get(rendered(widget, w.board)+chosen), 2*yesterday+1)
			visits := "?filters=" + url.QueryEscape(`{"when":"month-to-date"}`)
			check("chosen by a visitor", w.client.Get(visitor+"/widgets/"+widget+"/render"+visits), (yesterday+1)*(yesterday+2)/2)
			check("not chosen by a visitor", w.client.WithToken(held).Get(embed+"/widgets/"+widget+"/render"+visits), yesterday)
		}
	}
	at(12)
	// In UTC it is the 14th, and there it still is the 13th.
	w.client.TravelTo(time.Date(2027, 1, 14, 2, 59, 0, 0, time.UTC))
	at(12)
	w.client.Travel(time.Minute)
	at(13)

	refused(t, owner.Get(rendered(written, w.board)+"&filters="+url.QueryEscape(`{"when":"last-0-days"}`)), http.StatusUnprocessableEntity, "params.invalid")
}

func TestADigestAndAnAlertFollowThePeriod(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	card := w.make(overDays(dataset))
	owner := w.client.WithToken(w.ana.Token)
	layout := showing(card)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"when": map[string]string{"target": "field", "field": "day"}}
	owner.PatchJSON(w.board, map[string]any{"layout": layout, "filters": []any{
		map[string]any{"key": "when", "label": "When", "type": "date_range", "default": "last-7-days"},
	}}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	w.subscription(map[string]any{"channels": []string{}})
	w.widget = w.make(map[string]any{"name": "Yesterday", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "day"}}, "metrics": []string{"revenue"},
			"filters": []any{map[string]any{"field": "day", "op": "=", "value": "yesterday"}},
		},
		"display": map[string]any{"type": "bar"},
	}})
	w.alert(map[string]any{"threshold": 12, "recipients": []string{}})

	w.client.Travel(time.Hour) // yesterday was worth 12, and the week 6 + ... + 12
	w.run()
	w.expect(1, 0)
	contains(t, w.sent.Emails()[0].HTML, "63")
	w.client.Travel(24 * time.Hour)
	w.run()
	w.expect(2, 1)
	contains(t, w.sent.Emails()[1].HTML, "70")
}

func TestAPeriodInAQuestionOfAModel(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	ask := func(filter map[string]any) *webtest.Response {
		return owner.PostJSON("/api/v1/datasets/"+dataset+"/preview", map[string]any{
			"query": map[string]any{"metrics": []string{"revenue"}, "filters": []any{filter}},
		})
	}
	contains(t, ask(map[string]any{"field": "day", "op": "=", "value": "last-2-days"}).AssertOK().Body, `[[23]]`)
	contains(t, ask(map[string]any{"field": "day", "op": ">=", "value": "today-from-1-month-ago"}).AssertOK().Body, `[[19496]]`)
	refused(t, ask(map[string]any{"field": "day", "op": "=", "value": "last-2-dayz"}), http.StatusUnprocessableEntity, "validation.failed")
}

func TestAnAgentAndASolutionKeepAPeriod(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	claude := connected(t, w.client, w.ana, everything()...)
	card := claude.makes("widget", overDays(dataset))
	fixed := claude.makes("widget", overDays(dataset, map[string]any{"field": "day", "op": "=", "value": "last-2-days"}))
	claude.fails("validation.failed", "create_widget", overDays(dataset, map[string]any{"field": "day", "op": "=", "value": "last-0-days"}))
	board := claude.makes("dashboard", map[string]any{"name": "Days"})
	layout := showing(card, fixed)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"when": map[string]string{"target": "field", "field": "day"}}
	claude.must("update_dashboard", map[string]any{"dashboardUlid": board, "layout": layout, "filters": []any{
		map[string]any{"key": "when", "label": "When", "type": "date_range", "default": "yesterday"},
	}})
	drawn, _ := json.Marshal(claude.must("render_widget", map[string]any{"widgetUlid": fixed}))
	contains(t, string(drawn), "23") // the 11th and the 12th

	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	theirs := &told{t: t, client: w.client, ana: bia, source: connect(t, w.client, bia, func(d *models.DataSource) { d.Name = "Customer" })}
	theirs.dated()
	s := solution{t: t, client: w.client, agency: w.ana, customer: bia, from: w.source, to: theirs.source, main: dashboards + "/" + board}
	made := s.install(s.export())
	if len(made.Data.Dashboards) != 1 {
		t.Fatal(made)
	}
	main := dashboards + "/" + made.Data.Dashboards[0].ULID
	owner := w.client.WithToken(bia.Token)
	contains(t, owner.Get(main).AssertOK().Body, `"default":"yesterday"`)
	found, err := db.Table("widgets").WhereEq("organization_id", bia.Organization.ID).OrderBy("id").Pluck[string](w.client.Context(), "ulid")
	if err != nil || len(found) != 2 {
		t.Fatal(found, err)
	}
	for _, yesterday := range []float64{12, 13} {
		bound, chosen := worth(t, owner.Get(rendered(found[0], main))), worth(t, owner.Get(rendered(found[1], main)))
		if bound+chosen != 3*yesterday-1 { // yesterday, and the two last days
			t.Errorf("on the %vth the cards say %v and %v", yesterday+1, bound, chosen)
		}
		w.client.Travel(24 * time.Hour)
	}
}
