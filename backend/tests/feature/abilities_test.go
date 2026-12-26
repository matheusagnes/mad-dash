package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// locking is a dashboard with a card that a lock of the state reaches, and one that shows what is
// of everybody. The author of neither opened anything to visitors.
type locking struct {
	*clicks
	owner           *laraveltest.Client
	card, everybody string
}

func lockable(t *testing.T) *locking {
	t.Helper()
	c := clicking(t)
	l := &locking{clicks: c, owner: c.client.WithToken(c.ana.Token)}
	l.card = c.card(by("product", "revenue"), map[string]any{"type": "bar"})
	l.everybody = c.card(by("product", "revenue"), map[string]any{"type": "bar"})
	layout := showing(l.card, l.everybody)
	items := layout["items"].([]any)
	items[0].(map[string]any)["bindings"] = map[string]any{"uf": map[string]string{"target": "field", "field": "state"}}
	items[1].(map[string]any)["bindings"] = map[string]any{"uf": map[string]string{"target": "ignore"}}
	l.owner.PatchJSON(c.board, map[string]any{
		"layout": layout, "filters": []any{map[string]any{"key": "uf", "label": "State", "type": "text"}},
	}).AssertOK()
	l.owner.PostJSON(c.board+"/publish", nil).AssertOK()

	return l
}

// visitor has a token that is locked to a state.
func (l *locking) visitor(state string, can ...string) *laraveltest.Client {
	l.t.Helper()
	token, _ := issued(l.t, l.client, l.ana, strings.TrimPrefix(l.board, dashboards+"/"), map[string]any{
		"params": map[string]string{"uf": state}, "can": append([]string{}, can...),
	})

	return l.client.WithToken(token)
}

type mayAsk struct {
	Meta struct {
		Ask *struct {
			Fields  []struct{ Field string }
			Metrics []struct{ Metric string }
			Now     struct{ Type string }
		}
	}
}

func (a mayAsk) fields() (names []string) {
	for _, field := range a.Meta.Ask.Fields {
		names = append(names, field.Field)
	}

	return names
}

func readAsking(t *testing.T, response *webtest.Response) (got mayAsk) {
	t.Helper()
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return got
}

func instead(ask map[string]any) string { return written(map[string]any{"ask": ask}) }

func TestATokenOpensTheWholeMenuOnlyWhenItWasGiven(t *testing.T) {
	l := lockable(t)
	plain, given := l.visitor("RJ"), l.visitor("RJ", "drill")
	address := embed + "/widgets/"
	ink := map[string]any{"@0": "ink"}

	if got := readOpened(t, into(plain, address+l.card, `{}`)).Meta.Points; got != nil && (len(got.By) > 0 || len(got.Records) > 0 || got.Rest) {
		t.Errorf("a token that was given nothing opens %+v", got)
	}
	got := readOpened(t, into(given, address+l.card, `{}`)).Meta.Points
	var offered []string
	for _, group := range got.By {
		offered = append(offered, group.Field)
	}
	if !slices.Contains(offered, "secret") || slices.Contains(offered, "state") || len(got.Records) != 1 || !got.Rest || got.Explore {
		t.Errorf("the menu is %+v", got)
	}
	records := into(given, address+l.card, going(map[string]any{"at": ink, "records": "revenue"})).AssertOK().Body
	contains(t, records, "c3")
	for _, other := range []string{"SP", "a1", "RJ"} {
		lacks(t, records, `"`+other+`"`) // of another customer, and the lock itself
	}
	if months := readOpened(t, into(given, address+l.card, going(map[string]any{"at": ink, "by": map[string]string{"field": "day", "bucket": "month"}}))); len(months.Data.Block.Series) != 1 || !slices.Equal(months.Data.Block.Series[0].Values, []float64{30}) {
		t.Errorf("the ink of RJ by month is %+v", months.Data.Block)
	}

	want := into(plain, address+l.card, going(map[string]any{"at": ink, "by": "nothing"})).Body
	for what, response := range map[string]*webtest.Response{
		"without it":                into(plain, address+l.card, going(map[string]any{"at": ink, "by": "secret"})),
		"records without it":        into(plain, address+l.card, going(map[string]any{"at": ink, "records": "revenue"})),
		"the field of the lock":     into(given, address+l.card, going(map[string]any{"at": ink, "by": "state"})),
		"a card of everybody":       into(given, address+l.everybody, going(map[string]any{"at": ink, "by": "state"})),
		"the records of everybody":  into(given, address+l.everybody, going(map[string]any{"at": ink, "records": "revenue"})),
		"another question by drill": into(given, address+l.card, instead(map[string]any{"metrics": []string{"revenue"}, "type": "table"})),
	} {
		refused(t, response, http.StatusUnprocessableEntity, "params.invalid")
		if response.Body != want {
			t.Errorf("%s: %s is not %s", what, response.Body, want)
		}
	}
	link := l.link(l.card)
	refused(t, into(l.client, link+l.card, going(map[string]any{"at": ink, "by": "secret"})), http.StatusUnprocessableEntity, "params.invalid")
}

func TestAVisitorAsksTheModelOfACardOnlyWhenTheTokenSaysSo(t *testing.T) {
	l := lockable(t)
	plain, given := l.visitor("RJ", "drill"), l.visitor("RJ", "explore")
	address := embed + "/widgets/"

	if got := readAsking(t, into(plain, address+l.card, `{}`)); got.Meta.Ask != nil {
		t.Errorf("without it a visitor may ask %+v", got.Meta.Ask)
	}
	if got := readAsking(t, into(given, address+l.everybody, `{}`)); got.Meta.Ask != nil {
		t.Errorf("a card of everybody may be asked %+v", got.Meta.Ask)
	}
	got := readAsking(t, into(given, address+l.card, `{}`))
	if fields := got.fields(); slices.Contains(fields, "state") || !slices.Contains(fields, "day") || len(got.Meta.Ask.Metrics) != 3 || got.Meta.Ask.Now.Type != "bar" {
		t.Errorf("a visitor may ask %+v", got.Meta.Ask)
	}

	month := map[string]string{"field": "day", "bucket": "month"}
	months := readOpened(t, into(given, address+l.card, instead(map[string]any{"metrics": []string{"revenue"}, "by": []any{month}, "type": "bar"})))
	if len(months.Data.Block.Data) != 1 || months.Data.Block.Data[0].Value != 43 {
		t.Errorf("RJ by month is %v", months.Data.Block.Data)
	}
	some := instead(map[string]any{
		"metrics": []string{"revenue"}, "by": []any{"id"}, "type": "table", "where": []any{map[string]any{"field": "total", "op": ">", "value": 20}},
	})
	if rows := readOpened(t, into(given, address+l.card, some)).Data.Block.Rows; len(rows) != 1 || rows[0]["revenue"] != 30.0 {
		t.Errorf("the large orders of RJ are %v", rows)
	}
	// Whatever is sent with it, the lock is the one of the token.
	sent := "&filters=" + url.QueryEscape(`{"uf":"SP"}`)
	body := given.Get(address + l.card + "/render?reading=" + url.QueryEscape(some) + sent).AssertOK().Body
	contains(t, body, "30")

	asks := func(ask map[string]any) map[string]any {
		whole := map[string]any{"metrics": []string{"revenue"}, "by": []any{"product"}, "type": "table"}
		for name, value := range ask {
			whole[name] = value
		}

		return whole
	}
	for what, ask := range map[string]map[string]any{
		"by the field of the lock":     asks(map[string]any{"by": []any{"state"}}),
		"a condition on the lock":      asks(map[string]any{"where": []any{map[string]any{"field": "state", "op": "=", "value": "SP"}}}),
		"a metric that is not there":   asks(map[string]any{"metrics": []string{"profit"}}),
		"a field that is not there":    asks(map[string]any{"by": []any{"margin"}}),
		"nothing":                      asks(map[string]any{"metrics": []string{}}),
		"a kind that is not one":       asks(map[string]any{"type": "map_br"}),
		"a condition with a parameter": asks(map[string]any{"where": []any{map[string]any{"field": "id", "op": "=", "param": "uf"}}}),
		"a condition with a segment":   asks(map[string]any{"where": []any{map[string]any{"segment": "large"}}}),
		"too many groups":              asks(map[string]any{"by": []any{"product", "id", "day"}}),
	} {
		t.Run(what, func(t *testing.T) {
			refused(t, into(given, address+l.card, instead(ask)), http.StatusUnprocessableEntity, "params.invalid")
		})
	}
	refused(t, into(given, address+l.everybody, instead(asks(nil))), http.StatusUnprocessableEntity, "params.invalid")
	refused(t, into(plain, address+l.card, instead(asks(nil))), http.StatusUnprocessableEntity, "params.invalid")

	typed := l.make(map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": l.source.ULID,
		"spec": map[string]any{"sql": "SELECT state, total FROM notes", "display": map[string]any{"type": "table"}},
	})
	l.link(typed)
	token, _ := issued(t, l.client, l.ana, strings.TrimPrefix(l.board, dashboards+"/"), map[string]any{"can": []string{"explore", "drill"}})
	refused(t, into(l.client.WithToken(token), address+typed, instead(asks(nil))), http.StatusUnprocessableEntity, "params.invalid")
}

func TestWhatATokenMayDoIsAskedForByName(t *testing.T) {
	l := lockable(t)
	refused(t, l.owner.PostJSON(l.board+"/embed-token", map[string]any{"can": []string{"everything"}}), http.StatusUnprocessableEntity, "validation.failed")

	token, _ := issued(t, l.client, l.ana, strings.TrimPrefix(l.board, dashboards+"/"), map[string]any{"can": []string{"hooks"}})
	contains(t, l.client.WithToken(token).Get(embed+"/dashboards/"+strings.TrimPrefix(l.board, dashboards+"/")).AssertOK().Body, `"can":["hooks"]`)
	contains(t, l.owner.Get("/api/v1/embed-tokens").AssertOK().Body, `"can":["hooks"]`)
	token, _ = issued(t, l.client, l.ana, strings.TrimPrefix(l.board, dashboards+"/"), nil)
	contains(t, l.client.WithToken(token).Get(embed+"/dashboards/"+strings.TrimPrefix(l.board, dashboards+"/")).AssertOK().Body, `"can":[]`)
}

func TestADashboardIsReadInTheLanguageOfThePage(t *testing.T) {
	l := lockable(t)
	board := strings.TrimPrefix(l.board, dashboards+"/")
	words := "/api/v1/organizations/current/translations"
	text := func(source, text string) map[string]string { return map[string]string{"source": source, "text": text} }
	l.owner.PutJSON(words+"/es", map[string]any{"texts": []any{text("Notes", "Pedidos"), text("State", "Estado"), text("ink", "tinta")}}).AssertOK()
	l.owner.PutJSON(words+"/es-MX", map[string]any{"texts": []any{text("ink", "tinte")}}).AssertOK()
	contains(t, l.owner.Get(words).AssertOK().Body, `{"locale":"es","texts":3}`)

	given, plain := l.visitor("RJ", "translations", "drill"), l.visitor("RJ")
	document := given.Get(embed + "/dashboards/" + board + "?locale=es").AssertOK().Body
	contains(t, document, `"Pedidos"`)
	contains(t, document, `"Estado"`)
	card := embed + "/widgets/" + l.card + "/render?points=1&locale="
	drawn := given.Get(card + "es-MX").AssertOK().Body
	contains(t, drawn, `"tinte"`)
	contains(t, drawn, `"ink"`) // what a click sends is still the value of the database
	for _, address := range []string{card + "fr", card + "es%27", strings.TrimSuffix(card, "&locale=")} {
		contains(t, given.Get(address).AssertOK().Body, `"label":"ink"`)
	}
	contains(t, plain.Get(card+"es").AssertOK().Body, `"label":"ink"`)

	// Nobody else reads or writes it.
	bia := tests.Join(t, l.client, "bia@example.com", models.Owner, nil)
	if got := l.client.WithToken(bia.Token).Get(words + "/es").AssertOK().Body; strings.Contains(got, "Pedidos") {
		t.Errorf("another organization reads %s", got)
	}
	editor := tests.Join(t, l.client, "leo@example.com", models.Editor, &l.ana.Organization)
	l.client.WithToken(editor.Token).PutJSON(words+"/es", map[string]any{"texts": []any{}}).AssertStatus(http.StatusForbidden)
	for name, texts := range map[string]any{
		"without a translation": []any{map[string]string{"source": "Notes"}}, "not a list": "Notes", "too long": []any{text("Notes", strings.Repeat("a", 2001))},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, l.owner.PutJSON(words+"/es", map[string]any{"texts": texts}), http.StatusUnprocessableEntity, "validation.failed")
		})
	}
	l.owner.PutJSON(words+"/not_one", map[string]any{"texts": []any{}}).AssertStatus(http.StatusNotFound)
	l.owner.PutJSON(words+"/es", map[string]any{"texts": []any{}}).AssertOK()
	contains(t, given.Get(card+"es").AssertOK().Body, `"label":"ink"`)
}
