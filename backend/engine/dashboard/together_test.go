package dashboard_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"app/engine/dashboard"
)

const third = "01maq91dv403x3pcyhdkayc3ec"

func TestAWidgetIsOnlyOnceAlsoInsideOfOthers(t *testing.T) {
	layout, err := parseLayout(t, fmt.Sprintf(`{"items":[
		{"widget":%[1]q,"with":[{"widget":%[1]q},{"widget":%[2]q,"bindings":{"uf":{"target":"ignore"}}},{"widget":"no"}]},
		{"kind":"text","id":"p","variant":"image","picture":%[3]q,"spots":[
			{"widget":%[2]q,"x":1,"y":1},{"widget":%[3]q,"x":-5,"y":33.333,"label":" Sales ","size":"huge","tone":"dark"}]}]}`, first, second, third))
	if err != nil {
		t.Fatal(err)
	}
	if got := layout.Widgets(); !reflect.DeepEqual(got, []string{first, second, third}) {
		t.Errorf("got %v", got)
	}
	if spots := layout.Items[1].Spots; len(spots) != 1 || spots[0].X != 0 || spots[0].Y != 33.3 || spots[0].Label != "Sales" || spots[0].Size != "" || spots[0].Tone != "dark" {
		t.Errorf("got %+v", spots)
	}
}

func TestTooManyInOnePlaceIsSaid(t *testing.T) {
	for name, item := range map[string]string{
		"others": fmt.Sprintf(`{"widget":%q,"with":[%s]}`, first, strings.TrimSuffix(strings.Repeat(`{},`, 5), ",")),
		"spots":  fmt.Sprintf(`{"kind":"text","id":"p","variant":"image","picture":%q,"spots":[%s]}`, third, strings.TrimSuffix(strings.Repeat(`{},`, 25), ",")),
	} {
		if _, err := parseLayout(t, `{"items":[`+item+`]}`); err == nil {
			t.Errorf("%s: some were lost without a word", name)
		}
	}
	if _, err := parseLayout(t, `{"items":[],"scenarios":[`+strings.TrimSuffix(strings.Repeat(`{},`, 11), ",")+`]}`); err == nil {
		t.Error("scenarios were lost without a word")
	}
}

func TestAPageNeedsAnAddress(t *testing.T) {
	for address, isGood := range map[string]bool{
		"https://weather.example/now?city={{city}}": true, "": false, "http://weather.example": false, "javascript:alert(1)": false,
		"https://ana:secret@weather.example": false, "https://{{site}}/": false,
	} {
		_, err := parseLayout(t, fmt.Sprintf(`{"items":[{"kind":"text","id":"p","variant":"page","url":%q}]}`, address))
		if (err == nil) != isGood {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestAClosedPageTellsNothing(t *testing.T) {
	layout, err := parseLayout(t, `{"items":[{"kind":"text","id":"p","variant":"page","title":"Weather","url":"https://weather.example"},{"kind":"text","id":"q","variant":"page","url":"https://maps.example"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	stored := layout
	layout.ClosePages(func(address string) bool { return address == "https://maps.example" })
	if text := written(t, asJSON(t, layout)); strings.Contains(text, "eather") || !strings.Contains(text, "maps.example") {
		t.Errorf("got %s", text)
	}
	if stored.Items[0].Note.URL == "" {
		t.Error("the layout that was read from is changed too")
	}
}

func TestAScenarioTellsOnlyOfWhatMayBeChanged(t *testing.T) {
	layout, err := parseLayout(t, `{"items":[],"scenarios":[
		{"id":"a","name":" Good ","values":{"uf":"SP","margin":"30","9x":"no","n":3}},
		{"id":"b","name":"Secret","values":{"margin":"10"}},{"id":"a","name":"Twice","values":{}},{"id":"c","name":"","values":{"uf":"RJ"}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := []dashboard.Scenario{
		{ID: "a", Name: "Good", Values: map[string]string{"uf": "SP", "margin": "30"}}, {ID: "b", Name: "Secret", Values: map[string]string{"margin": "10"}},
	}; !reflect.DeepEqual(layout.Scenarios, want) {
		t.Errorf("got %+v", layout.Scenarios)
	}
	stored := layout
	layout.Tell(func(key string) bool { return key == "uf" })
	if want := []dashboard.Scenario{{ID: "a", Name: "Good", Values: map[string]string{"uf": "SP"}}}; !reflect.DeepEqual(layout.Scenarios, want) {
		t.Errorf("got %+v", layout.Scenarios)
	}
	if len(stored.Scenarios) != 2 || len(stored.Scenarios[0].Values) != 2 {
		t.Error("the layout that was read from is changed too")
	}
}
