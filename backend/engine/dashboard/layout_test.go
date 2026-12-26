package dashboard_test

import (
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"app/engine/dashboard"
	"app/engine/ordered"
)

const (
	first  = "01maq91dv3qtzvje5ax84xhvyw"
	second = "01maq91dv403x3pcyhdkayc3eb"
)

func parseLayout(t *testing.T, text string) (dashboard.Layout, error) {
	t.Helper()

	return dashboard.ParseLayout(decode(t, text))
}

// TestRecordedLayouts saves the recorded documents again. What came out then has to come
// out now, but for what is listed here.
func TestRecordedLayouts(t *testing.T) {
	layouts, filters := 0, 0
	eachRequest(t, "*", func(t *testing.T, c recorded) {
		if !strings.HasPrefix(c.Request.URI, "/api/v1/dashboards/") || c.Response.Status != 200 || c.Request.Method != "PATCH" {
			t.Skip("not a dashboard being saved")
		}
		sent, wanted := c.Request.Body.decode(t), at(c.Response.Body.decode(t), "data")
		if layout := at(sent, "layout"); layout != nil {
			if items, ok := layout.([]any); ok {
				object := &ordered.Map{}
				object.Set("items", items)
				layout = object
			}
			if tabs, _ := at(layout, "tabs").([]any); len(tabs) > 10 {
				if _, err := dashboard.ParseLayout(layout); err == nil {
					t.Error("tabs were lost without a word")
				}

				return
			}
			compareLayout(t, layout, at(wanted, "layout"))
			layouts++
		}
		if list := at(sent, "filters"); list != nil {
			got, err := dashboard.ParseFilters(list)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := asJSON(t, got), at(wanted, "filters"); !reflect.DeepEqual(got, want) {
				t.Errorf("got  %s\nwant %s", written(t, got), written(t, want))
			}
			filters++
		}
	})
	if layouts < 20 || filters < 2 {
		t.Errorf("only %d layouts and %d filters were compared", layouts, filters)
	}
}

func compareLayout(t *testing.T, sent, want any) {
	t.Helper()
	board := document(t, sent, nil)
	for _, item := range at(want, "items").([]any) {
		object := item.(*ordered.Map)
		if x, w := at(item, "x").(int64), at(item, "w").(int64); x+w > 12 {
			object.Set("x", 12-w) // it used to stick out of the grid
		}
		for _, binding := range ordered.Entries(at(item, "bindings")) {
			if at(binding, "op") == "eq" {
				binding.(*ordered.Map).Set("op", "=")
			}
		}
	}
	got := asJSON(t, board.Layout)
	if !same(got, want) {
		t.Errorf("got  %s\nwant %s", written(t, got), written(t, want))
	}

	// What is stored is read back as it was.
	stored, err := json.Marshal(board.Layout)
	if err != nil {
		t.Fatal(err)
	}
	var back dashboard.Layout
	if err := json.Unmarshal(stored, &back); err != nil || !reflect.DeepEqual(back, board.Layout) {
		t.Errorf("read back %+v (%v), stored %s", back, err, stored)
	}
}

// same compares whatever the order of the keys.
func same(a, b any) bool {
	if list, ok := a.([]any); ok {
		other, ok := b.([]any)
		if !ok || len(list) != len(other) {
			return false
		}
		for i := range list {
			if !same(list[i], other[i]) {
				return false
			}
		}

		return true
	}
	object, ok := a.(*ordered.Map)
	if !ok {
		return reflect.DeepEqual(a, b)
	}
	other, ok := b.(*ordered.Map)
	if !ok || object.Len() != other.Len() {
		return false
	}
	for key, value := range object.All() {
		if !same(value, at(other, key)) {
			return false
		}
	}

	return true
}

func TestLayoutKeepsOnlyWhatMakesSense(t *testing.T) {
	card := `"widget":"` + first + `"`
	tests := map[string]struct{ sent, want string }{
		"empty":              {`{}`, `[]`},
		"defaults":           {`{"items":[{` + card + `}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"upper case":         {`{"items":[{"widget":"` + strings.ToUpper(first) + `"}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"outside the grid":   {`{"items":[{` + card + `,"x":11,"y":1e300,"w":6,"h":-1}]}`, `[{"widget":"` + first + `","x":6,"y":2400,"w":6,"h":1}]`},
		"numbers as texts":   {`{"items":[{` + card + `,"x":"3","w":[5]}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"twice":              {`{"items":[{` + card + `,"x":1},{` + card + `,"x":2}]}`, `[{"widget":"` + first + `","x":1,"y":0,"w":4,"h":4}]`},
		"line break in id":   {`{"items":[{"widget":"` + first + `\n"},{"kind":"text","id":"a\n","text":"x"}]}`, `[]`},
		"unknown kinds":      {`{"items":[{"kind":"iframe","id":"a"},{"kind":3},7,null,[]]}`, `[]`},
		"unknown tab":        {`{"tabs":[{"id":"a"}],"items":[{` + card + `,"tabId":"b"}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"dangerous color":    {`{"items":[{` + card + `,"style":{"accent":"red;background:url(//x)"}}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"style":              {`{"items":[{` + card + `,"style":{"accent":" var(--c-1) ","columns":99,"spark":"x","hideTitle":"yes"}}]}`, `[{"widget":"` + first + `","style":{"accent":"var(--c-1)","columns":6},"x":0,"y":0,"w":4,"h":4}]`},
		"binding to nowhere": {`{"items":[{` + card + `,"bindings":{"a":{"target":"field","field":"b c"}}}]}`, `[{"widget":"` + first + `","bindings":{"a":{"target":"field"}},"x":0,"y":0,"w":4,"h":4}]`},
		"broken bindings":    {`{"items":[{` + card + `,"bindings":{"a\n":{"target":"param"},"b":{"target":"x"},"c":1}}]}`, `[{"widget":"` + first + `","x":0,"y":0,"w":4,"h":4}]`},
		"note":               {`{"items":[{"kind":"text","id":"n","tone":"pos","title":"x"}]}`, `[{"kind":"text","id":"n","text":"","variant":"text","x":0,"y":0,"w":4,"h":4}]`},
		"callout":            {`{"items":[{"kind":"text","id":"n","text":"a","variant":"callout","tone":"x","title":" b "}]}`, `[{"kind":"text","id":"n","text":"a","variant":"callout","tone":"info","title":"b","x":0,"y":0,"w":4,"h":4}]`},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			layout, err := parseLayout(t, test.sent)
			if err != nil {
				t.Fatal(err)
			}
			if got := written(t, layout.Items); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}

func TestLayoutRefusals(t *testing.T) {
	bindings := make([]string, 101)
	for i := range bindings {
		bindings[i] = fmt.Sprintf(`"k%d":{"target":"ignore"}`, i)
	}
	for name, sent := range map[string]string{
		"not an object":     `"x"`,
		"a list":            `[{"widget":"` + first + `"}]`,
		"too many items":    `{"items":[` + strings.Repeat(`1,`, 60) + `1]}`,
		"too many tabs":     `{"tabs":[` + strings.Repeat(`1,`, 10) + `1]}`,
		"too many bindings": `{"items":[{"widget":"` + first + `","bindings":{` + strings.Join(bindings, ",") + `}}]}`,
		"unknown op":        `{"items":[{"widget":"` + first + `","bindings":{"a":{"target":"field","op":"like"}}}]}`,
	} {
		if layout, err := parseLayout(t, sent); err == nil {
			t.Errorf("%s: accepted as %+v", name, layout)
		}
	}
}

func TestLongTextsAreCutByCharacters(t *testing.T) {
	layout, err := parseLayout(t, `{"tabs":[{"id":"a","title":"`+strings.Repeat("é", 80)+`"}],"items":[{"kind":"text","id":"n","text":"`+strings.Repeat("é", 5000)+`"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := len([]rune(layout.Tabs[0].Title)); got != 60 {
		t.Errorf("the title has %d characters", got)
	}
	if got := len([]rune(layout.Items[0].Note.Text)); got != 4000 {
		t.Errorf("the note has %d characters", got)
	}
}

func TestFilters(t *testing.T) {
	got, err := dashboard.ParseFilters(decode(t, `[
		{"key":"a","type":"boolean","default":false,"required":"yes"},
		{"key":"b","label":" B ","type":"select","options":[true,1.5,"",{"value":"x"},{"value":"x","label":"again"},{},null],"default":[]},
		{"key":"c","optionsSource":{"dataset":"no","field":"f"},"default":{"x":1}},
		{"key":"d","optionsSource":{"dataset":"`+first+`","field":"f","limit":0}},
		{"key":"a"},{"key":"e","type":"nope"},{"key":"f g"},{"key":"h\n"},{"key":"`+strings.Repeat("k", 65)+`"},3]`))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"key":"a","label":"a","type":"boolean","default":false},` +
		`{"key":"b","label":"B","type":"select","options":[{"value":"1","label":"1"},{"value":"1.5","label":"1.5"},{"value":"x","label":"x"}]},` +
		`{"key":"c","label":"c","type":"text"},` +
		`{"key":"d","label":"d","type":"text","optionsSource":{"dataset":"` + first + `","field":"f","limit":1}}]`
	if got := written(t, got); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	for name, sent := range map[string]string{
		"not a list":       `"x"`,
		"too many":         `[` + strings.Repeat(`1,`, 20) + `1]`,
		"too many options": `[{"key":"a","options":[` + strings.Repeat(`1,`, 100) + `1]}]`,
	} {
		if _, err := dashboard.ParseFilters(decode(t, sent)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAFilterSaysWhereItIsAndWhatItIsAbout(t *testing.T) {
	got, err := dashboard.ParseFilters(decode(t, `[
		{"key":"a","type":"location","place":"state","group":"  Where ","in":"`+first+`","session":true,"options":["SP"]},
		{"key":"b","type":"location","place":"planet","in":"../x","session":"yes"},
		{"key":"c","type":"id","multiple":true,"place":"state","options":["1"],"optionsSource":{"dataset":"`+first+`","field":"f"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"key":"a","label":"a","type":"location","options":[{"value":"SP","label":"SP"}],"place":"state","group":"Where","in":"` + first + `","session":true},` +
		`{"key":"b","label":"b","type":"location"},{"key":"c","label":"c","type":"id","multiple":true}]`
	if got := written(t, got); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for sent, want := range map[string]string{"side": "side", "floating": "floating", "under": ""} {
		if layout, err := dashboard.ParseLayout(decode(t, `{"tabs":[],"items":[],"filterBar":"`+sent+`"}`)); err != nil || layout.FilterBar != want {
			t.Errorf("%s: got %q and %v", sent, layout.FilterBar, err)
		}
	}
}

func TestAFilterMayBeInAnAddressButNotInTheSite(t *testing.T) {
	for address, ok := range map[string]bool{
		"https://erp.example/orders/{{uf}}?state={{uf}}#{{uf}}": true,
		"https://{{uf}}/orders":                                 false,
		"https://{{uf}}.erp.example/orders":                     false,
		"https://erp.example:{{uf}}/orders":                     false,
		"https://{{uf}}@erp.example/orders":                     false,
		"javascript:alert({{uf}})":                              false,
		"{{uf}}":                                                false,
	} {
		note := `{"kind":"text","id":"p","variant":"link","title":"Order","text":"","x":0,"y":0,"w":4,"h":4,"url":"` + address + `"}`
		if _, err := dashboard.ParseLayout(decode(t, `{"tabs":[],"items":[`+note+`]}`)); (err == nil) != ok {
			t.Errorf("%s: got %v", address, err)
		}
	}
}

func TestAppendFillsTheRowBeforeItMakesAnother(t *testing.T) {
	layout := dashboard.Layout{}
	for _, ulid := range []string{"a", "b", "c", "b"} {
		layout.Append(ulid)
	}
	layout.Items = append(layout.Items, dashboard.Item{Note: &dashboard.Note{ID: "n"}, Y: 8, W: 12, H: 1})
	layout.Append("d")
	places := ""
	for _, item := range layout.Items {
		if item.Card != nil {
			places += fmt.Sprint(item.Widget, item.X, item.Y, " ")
		}
	}
	if want := "a0 0 b6 0 c0 4 d0 9 "; places != want {
		t.Errorf("got %q, want %q", places, want)
	}
	tabs := dashboard.Layout{Tabs: []dashboard.Tab{{ID: "one"}, {ID: "two"}}, Items: []dashboard.Item{{Card: &dashboard.Card{Widget: "a"}, W: 12, H: 9, TabID: "two"}}}
	if tabs.Append("b"); tabs.Items[1].TabID != "one" || tabs.Items[1].Y != 0 {
		t.Errorf("in a layout with tabs it went to %+v", tabs.Items[1])
	}
}

func TestAPictureKeepsWhatItShowsWhenItLeadsNowhere(t *testing.T) {
	parse := func(item string) (dashboard.Layout, error) {
		return dashboard.ParseLayout(decode(t, `{"tabs":[],"items":[{"kind":"text","id":"p","variant":"image","x":0,"y":0,"w":4,"h":4,`+item+`}]}`))
	}
	for name, wrong := range map[string]string{
		"no picture": `"text":"x"`, "an address": `"picture":"https://evil.example/a.png"`,
		"two places":   `"picture":"` + first + `","dashboard":"` + first + `","url":"https://a.example"`,
		"a script":     `"picture":"` + first + `","url":"javascript:alert(1)"`,
		"no dashboard": `"picture":"` + first + `","dashboard":"nope"`,
	} {
		if _, err := parse(wrong); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	layout, err := parse(`"picture":"` + first + `","text":"The shop","dashboard":"` + first + `"`)
	if err != nil {
		t.Fatal(err)
	}
	if got := layout.Links(); len(got) != 1 || len(layout.Pictures()) != 1 {
		t.Fatalf("got %v and %v", got, layout.Pictures())
	}
	layout.CloseLinks(func(string) bool { return false })
	if note := layout.Items[0].Note; note.Picture != first || note.Text != "The shop" || note.Dashboard != "" || note.Closed {
		t.Errorf("got %+v", note)
	}
	layout.WithoutPictures()
	if len(layout.Items) != 0 {
		t.Errorf("got %+v", layout.Items)
	}
}

func TestACardWritesOnlyWhereItSays(t *testing.T) {
	parse := func(item string) (dashboard.Layout, error) {
		return dashboard.ParseLayout(decode(t, `{"tabs":[],"items":[{"kind":"text","id":"w","x":0,"y":0,"w":4,"h":4,`+item+`}]}`))
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf(`"k%d":"region"`, i)
	}
	for name, wrong := range map[string]string{
		"nowhere":          `"variant":"action"`,
		"a name":           `"variant":"action","write":"orders"`,
		"not a column":     `"variant":"records","write":"` + first + `","limits":{"place":"region; DROP TABLE x"}`,
		"a list":           `"variant":"records","write":"` + first + `","limits":{"place":["region"]}`,
		"too many filters": `"variant":"records","write":"` + first + `","limits":{` + strings.Join(many, ",") + `}`,
	} {
		if _, err := parse(wrong); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if layout, err := parse(`"variant":"text","text":"x","write":"` + first + `"`); err != nil || len(layout.Writes()) != 0 {
		t.Errorf("a text writes in %v: %v", layout.Writes(), err)
	}

	layout, err := parse(`"variant":"records","title":"Orders","write":"` + first + `","limits":{"place":"region"}`)
	if err != nil {
		t.Fatal(err)
	}
	if note := layout.Items[0].Note; !slices.Equal(layout.Writes(), []string{first}) || note.Limits["place"] != "region" {
		t.Fatalf("got %+v", note)
	}
	seen, copied := layout, layout
	seen.CloseWrites(func(string) bool { return false })
	if note := seen.Items[0].Note; !note.Closed || note.Write != "" || note.Limits != nil || note.Heading != "" {
		t.Errorf("a closed one still says %+v", note)
	}
	copied.WithoutWrites()
	if len(copied.Items) != 0 || len(layout.Writes()) != 1 {
		t.Errorf("got %+v, from %+v", copied.Items, layout.Items)
	}
}

func TestACardOfCodeOnlyNamesCardsOfItsDashboard(t *testing.T) {
	parse := func(note string) (dashboard.Layout, error) {
		return dashboard.ParseLayout(decode(t, `{"tabs":[],"items":[{"widget":"`+first+`","x":0,"y":0,"w":4,"h":4},
			{"kind":"text","id":"w","x":0,"y":4,"w":4,"h":4,`+note+`}]}`))
	}
	for name, wrong := range map[string]string{
		"too long":   `"variant":"html","html":"` + strings.Repeat("x", 100_001) + `"`,
		"a bad name": `"variant":"html","html":"x","cards":{"a b":"` + first + `"}`,
		"no card":    `"variant":"html","html":"x","cards":{"a":"sales"}`,
	} {
		if _, err := parse(wrong); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if layout, err := parse(`"variant":"text","text":"x","html":"<b>"`); err != nil || layout.Codes() != nil {
		t.Errorf("a text has the code %v: %v", layout.Codes(), err)
	}

	layout, err := parse(`"variant":"html","title":"Mine","html":"<b>","cards":{"a":"` + first + `","b":"` + second + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	if cards := layout.Items[1].Cards; len(cards) != 1 || cards["a"] != first {
		t.Fatalf("got %v", cards)
	}
	copied := layout.Showing(map[string]string{first: second})
	if copied.Items[1].Cards["a"] != second || layout.Items[1].Cards["a"] != first {
		t.Errorf("the copy reads %v, and the first one %v", copied.Items[1].Cards, layout.Items[1].Cards)
	}
	closed := layout
	closed.CloseCodes(func(string) bool { return false })
	if note := closed.Items[1].Note; !note.Closed || note.HTML != "" || note.Cards != nil || layout.Items[1].HTML == "" {
		t.Errorf("got %+v", note)
	}
}
