package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

const byStateSQL = "SELECT state, count(*) AS n FROM visits WHERE :day [[AND state IN (:states)]] [[AND spent >= :least]] GROUP BY state ORDER BY state"

func byDay() map[string]any {
	return map[string]any{"name": "day", "type": "date_range", "column": "at"}
}

func states(more map[string]any) map[string]any {
	param := map[string]any{"name": "states", "type": "string", "multiple": true}
	for name, value := range more {
		param[name] = value
	}

	return param
}

func least() map[string]any { return map[string]any{"name": "least", "type": "number"} }

func TestFiltersOfASQLCardAreConditionsAndLists(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending)
	owner := w.client.WithToken(w.ana.Token)
	card := ulidOf(t, owner.PostJSON(widgets, map[string]any{"name": "By state", "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql": byStateSQL, "display": map[string]any{"type": "table"}, "params": []any{
			byDay(), states(map[string]any{"kind": "select", "options": []string{"SP", "RJ", "a, b"}, "default": []string{"SP"}}), least(),
		},
	}}).AssertStatus(http.StatusCreated).Body)
	address := arranged(t, w.client, w.ana, "In SQL", card)
	board := strings.TrimPrefix(address, dashboards+"/")
	filters := []any{
		map[string]any{"key": "states", "label": "States", "type": "select", "multiple": true, "options": []string{"SP", "RJ"}},
		map[string]any{"key": "day", "label": "Day", "type": "date_range"},
		map[string]any{"key": "least", "label": "Least", "type": "number"},
	}
	owner.PatchJSON(address, map[string]any{"filters": filters}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	at := func(filters string) string {
		return widgets + "/" + card + "/render?dash=" + board + "&filters=" + url.QueryEscape(filters)
	}
	const sp, rj = `{"state":"SP","n":4}`, `{"state":"RJ","n":4}`

	contains(t, owner.Get(at(``)).AssertOK().Body, `"rows":[`+sp+`]`) // the default of the card
	contains(t, owner.Get(at(`{"states":"SP,RJ"}`)).AssertOK().Body, `"rows":[`+rj+`,`+sp+`]`)
	contains(t, owner.Get(at(`{"states":"RJ","day":"2026-03-07..2026-03-08"}`)).AssertOK().Body, `"rows":[{"state":"RJ","n":2}]`)
	contains(t, owner.Get(at(`{"states":"RJ","day":"last-1-year","least":"2600"}`)).AssertOK().Body, `"rows":[{"state":"RJ","n":2}]`)
	contains(t, owner.Get(at(`{"states":"SP","day":"2026-02-02.."}`)).AssertOK().Body, `"rows":[{"state":"SP","n":1}]`)
	for _, value := range []string{`SP') OR 1=1 --`, `' OR '1'='1`, `]] OR 1=1 [[`, `:least`, `SP; DROP TABLE visits`} {
		refused(t, owner.Get(at(`{"states":"`+value+`"}`)), http.StatusUnprocessableEntity, "params.invalid")
	}
	refused(t, owner.Get(at(`{"day":"2026-01-01' OR 1=1"}`)), http.StatusUnprocessableEntity, "params.invalid")

	// In an embed the lock holds, whatever a visitor sends.
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"params": map[string]string{"states": "RJ"}, "allow": []string{"day"}})
	visitor := w.client.WithToken(token)
	for _, sent := range []string{"", bySending("states", "SP"), bySending("day", "2026-01-01..")} {
		body := visitor.Get(embed + "/widgets/" + card + "/render" + sent).AssertOK().Body
		contains(t, body, `"state":"RJ"`)
		lacks(t, body, `"state":"SP"`)
		lacks(t, body, "SELECT")
		lacks(t, body, `"column":"at"`)
	}

	// Who may not read the definition learns no option and no default.
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	body := w.client.WithToken(leo.Token).Get(widgets + "/" + card).AssertOK().Body
	contains(t, body, `"multiple":true`)
	for _, hidden := range []string{"a, b", `"default"`, `"column"`, "SELECT"} {
		lacks(t, body, hidden)
	}
}

func TestATextWithCommasIsOneValueOfAList(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending + "; INSERT INTO visits VALUES ('2026-01-01', 'a, b', 1)")
	owner := w.client.WithToken(w.ana.Token)
	run := func(params ...any) string {
		return owner.PostJSON("/api/v1/datasources/"+w.source.ULID+"/query", map[string]any{"sql": byStateSQL, "params": params}).AssertOK().Body
	}
	contains(t, run(byDay(), states(map[string]any{"default": "a, b"}), least()), `"rows":[["a, b",1]]`)
	contains(t, run(byDay(), states(map[string]any{"default": []string{"a, b", "SP"}}), least()), `"rows":[["SP",4],["a, b",1]]`)
	contains(t, run(byDay(), states(nil), least()), `"rows":[["RJ",4],["SP",4],["a, b",1]]`)
}

func TestSQLWithParametersThatIsRefused(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending)
	owner := w.client.WithToken(w.ana.Token)
	on := func(column string) map[string]any { return map[string]any{"name": "x", "column": column} }
	for name, c := range map[string]struct {
		sql   string
		param map[string]any
		code  string
	}{
		"a column that is more":     {"SELECT 1 FROM visits WHERE :x", on("state = state OR state"), "widget.invalid_spec"},
		"a column with a quote":     {"SELECT 1 FROM visits WHERE :x", on(`state"`), "widget.invalid_spec"},
		"a list that is not in one": {"SELECT 1 FROM visits WHERE state = :x", map[string]any{"name": "x", "multiple": true}, "sql.parameter_list"},
		"a piece without an end":    {"SELECT 1 FROM visits [[WHERE state = :x", map[string]any{"name": "x"}, "sql.optional_piece"},
		"a piece that writes":       {"SELECT 1 FROM visits [[; DELETE FROM visits WHERE state = :x]]", map[string]any{"name": "x"}, "sql.forbidden"},
	} {
		response := owner.PostJSON(widgets, map[string]any{"name": name, "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
			"sql": c.sql, "display": map[string]any{"type": "table"}, "params": []any{c.param},
		}})
		if response.Status != http.StatusUnprocessableEntity || !strings.Contains(response.Body, c.code) {
			t.Errorf("%s: %d %s", name, response.Status, response.Body)
		}
	}
}

func TestAModelOfSQLHasConditionsAndLists(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending)
	owner := w.client.WithToken(w.ana.Token)
	_, stored := modeled(t, w.client, w.ana, w.source, map[string]any{
		"base": "sql", "sql": "SELECT * FROM visits WHERE :day [[AND state IN (:states)]]", "params": []any{byDay(), states(nil)},
		"fields":  []any{map[string]any{"name": "state", "type": "string", "column": "state"}},
		"metrics": []any{map[string]any{"name": "visits", "agg": "count", "field": "*"}},
	})
	card := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "By state", "kind": "model", "datasetUlid": stored.ULID, "spec": grouped("table", map[string]any{"field": "state"}),
	}).AssertStatus(http.StatusCreated).Body)
	address := arranged(t, w.client, w.ana, "Of a model", card)
	owner.PatchJSON(address, map[string]any{"filters": []any{
		map[string]any{"key": "states", "label": "States", "type": "select", "multiple": true, "options": []string{"SP", "RJ"}},
		map[string]any{"key": "day", "label": "Day", "type": "date_range"},
	}}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	draw := func(filters string) string {
		return owner.Get(rendered(card, address) + "&filters=" + url.QueryEscape(filters)).AssertOK().Body
	}
	contains(t, draw(`{}`), `"rows":[{"state":"RJ","visits":4},{"state":"SP","visits":4}]`)
	contains(t, draw(`{"states":"SP,RJ","day":"..2026-01-31"}`), `"rows":[{"state":"RJ","visits":1},{"state":"SP","visits":3}]`)
	contains(t, draw(`{"states":"RJ"}`), `"rows":[{"state":"RJ","visits":4}]`)
}
