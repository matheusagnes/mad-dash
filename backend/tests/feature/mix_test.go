package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

func TestANumberIsMadeWithTheOnesOfOtherCards(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	number := func(name, sql string, style map[string]any) string {
		return w.make(map[string]any{"name": name, "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
			"sql": sql, "display": map[string]any{"type": "kpis", "style": style},
		}})
	}
	in := func(code string) map[string]any { return map[string]any{"kind": "currency", "currency": code} }
	mixed := func(name, formula string, cards map[string]any, format map[string]any) string {
		return number(name, "SELECT 40 AS own", map[string]any{"format": format, "mix": map[string]any{"formula": formula, "label": "Together", "cards": cards}})
	}
	second := number("Second network", "SELECT 2 AS spend", map[string]any{"format": in("BRL")})
	abroad := number("Abroad", "SELECT 5 AS spend", map[string]any{"format": in("USD")})
	nothing := number("Nothing", "SELECT 0 AS clicks", nil)
	of := func(name, ulid string) map[string]any { return map[string]any{name: ulid} }

	sum := mixed("Sum", "own + second", of("second", second), in("BRL"))
	body := owner.Get(plain(sum)).AssertOK().Body
	for _, want := range []string{`"label":"Together"`, `"value":"42"`, `"currency":"BRL"`, `"label":"Second network"`} {
		contains(t, body, want)
	}
	contains(t, owner.Get(plain(mixed("Ratio", "own / second", of("second", second), in("BRL")))).AssertOK().Body, `"value":"20","format":{"kind":"number"}`)
	lacks(t, owner.Get(plain(mixed("By zero", "own / nothing", of("nothing", nothing), nil))).AssertOK().Body, `Inf`)

	apart := owner.Get(plain(mixed("Two currencies", "own + abroad", of("abroad", abroad), in("BRL")))).AssertOK().Body
	contains(t, apart, `"reason":"currencies"`)
	lacks(t, apart, `"value":"45"`)

	// What is made with others has none to lend, and two that name each other are drawn.
	deep := owner.Get(plain(mixed("Deep", "own + sum", of("sum", sum), in("BRL")))).AssertOK().Body
	contains(t, deep, `"reason":"missing_cards"`)

	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	reader := w.client.WithToken(leo.Token)
	partial := mixed("Partial", "own + coalesce(second, 0)", of("second", second), in("BRL"))
	contains(t, reader.Get(plain(sum)).AssertOK().Body, `"value":"42"`)
	private := filed(t, w.client, w.ana, "Private")
	owner.PutJSON("/api/v1/collections/"+private+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(widgets+"/"+second, map[string]any{"collectionUlid": private, "confirmAccess": true}).AssertOK()
	for _, card := range []string{sum, partial} {
		seen := reader.Get(plain(card)).AssertOK().Body
		contains(t, seen, `"reason":"missing_cards"`)
		for _, hidden := range []string{"Second network", `"value":"42"`, `"value":"2"`} {
			lacks(t, seen, hidden)
		}
		contains(t, owner.Get(plain(card)).AssertOK().Body, `"value":"42"`)
	}

	// Visitors have only what was published with it.
	visit := func(cards ...string) string {
		board := arranged(t, w.client, w.ana, "Board", cards...)
		owner.PostJSON(board+"/publish", nil).AssertOK()
		token := linked(t, owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated)).Token

		return w.client.WithToken("").Get(public + token + "/widgets/" + cards[0] + "/render").AssertOK().Body
	}
	lacks(t, visit(sum), "Second network")
	contains(t, visit(sum, second), `"value":"42"`)
}

func TestACalculationThatNobodyCanWorkOut(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	other := w.make(overDays(dataset))
	for name, mix := range map[string]map[string]any{
		"is not in the formula":    {"formula": "revenue * 2", "cards": map[string]any{"other": other}},
		"which is no metric":       {"formula": "revenue + other + secret", "cards": map[string]any{"other": other}},
		"name of a metric":         {"formula": "revenue + 1", "cards": map[string]any{"revenue": other}},
		"must be a widget":         {"formula": "revenue + other", "cards": map[string]any{"other": "another"}},
		"cannot have total":        {"formula": "total(revenue) + other", "cards": map[string]any{"other": other}},
		"must have from 1":         {"formula": "revenue", "cards": map[string]any{}},
		"lower case letters":       {"formula": "revenue + other", "cards": map[string]any{"Other One": other}},
		"numbers of other metrics": {"formula": "revenue + 'text' + other", "cards": map[string]any{"other": other}},
	} {
		card := overDays(dataset)
		card["spec"].(map[string]any)["display"] = map[string]any{"type": "kpis", "style": map[string]any{"mix": mix}}
		contains(t, owner.PostJSON(widgets, card).AssertStatus(http.StatusUnprocessableEntity).Body, name)
	}
}

func TestACopyIsMadeWithTheCopiesOfTheCards(t *testing.T) {
	w := tell(t, nil)
	dataset := w.dated()
	owner := w.client.WithToken(w.ana.Token)
	other := w.make(overDays(dataset))
	card := overDays(dataset)
	card["spec"].(map[string]any)["display"] = map[string]any{"type": "kpis", "style": map[string]any{
		"mix": map[string]any{"formula": "revenue + other", "cards": map[string]any{"other": other}},
	}}
	sum := w.make(card)
	board := arranged(t, w.client, w.ana, "Board", sum, other)
	copied := owner.PostJSON(board+"/copies", map[string]any{"name": "Copy", "copyCards": true}).AssertStatus(http.StatusCreated).Body
	for _, ulid := range []string{sum, other} {
		lacks(t, copied, ulid)
	}
	file := owner.Get(packages + "export?dashboard=" + strings.TrimPrefix(board, dashboards+"/")).AssertOK().Body
	contains(t, file, `"mix"`)
	lacks(t, file, other)

	found := false
	for _, ulid := range anyULID.FindAllString(strings.ToUpper(copied), -1) {
		if made := owner.Get(widgets + "/" + strings.ToLower(ulid)).Body; strings.Contains(made, `"mix"`) {
			found = true
			lacks(t, made, other)
		}
	}
	if !found {
		t.Error("the copy has no calculation")
	}
}
