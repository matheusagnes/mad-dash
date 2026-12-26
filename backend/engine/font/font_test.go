package font

import (
	"math"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
)

func TestWidth(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.01 {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	near("nothing", Ours().Width("", 12, false), 0)
	near("twice the size", Ours().Width("São João", 24, false), 2*Ours().Width("São João", 12, false))
	near("CSS", Ours().WidthCSS("Ação", "bold 14px 'Manrope', 'Inter'"), Ours().Width("Ação", 14, true))
	near("a weight", Ours().WidthCSS("Ação", "normal normal 600 14px/1 Inter"), Ours().Width("Ação", 14, true))
	near("no weight", Ours().WidthCSS("Ação", "14.5px Inter"), Ours().Width("Ação", 14.5, false))
	near("no size", Ours().WidthCSS("Ação", ""), Ours().Width("Ação", 12, false))
	if Ours().Width("iii", 12, false) >= Ours().Width("WWW", 12, false) || Ours().Width("Ação", 12, false) >= Ours().Width("Ação", 12, true) {
		t.Error("every letter has the same width")
	}
	mono, err := Read("Go Mono", gomono.TTF)
	if err != nil {
		t.Fatal(err)
	}
	near("one of somebody", mono.Width("iii", 12, false), mono.Width("WWW", 12, true))
	near("a letter of the other one", mono.Width("ế", 12, false), last().Width("ế", 12, false))
	near("a sign of a table", Ours().Width("✓", 12, true), last().Width("✓", 12, true))
	if css := mono.CSS(); css != "'Go Mono', 'Inter'" {
		t.Errorf("got %s", css)
	}
	if _, err := Read("Broken", []byte("\x00\x01\x00\x00")); err == nil {
		t.Error("a broken font was read")
	}
	if Ours().Width("世界", 12, false) <= 0 {
		t.Error("a letter that the font does not have takes no place")
	}
}
