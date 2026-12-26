package font

import (
	"math"
	"testing"
)

func TestWidth(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.01 {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	near("nothing", Width("", 12, false), 0)
	near("twice the size", Width("São João", 24, false), 2*Width("São João", 12, false))
	near("CSS", WidthCSS("Ação", "bold 14px Inter, sans-serif"), Width("Ação", 14, true))
	near("a weight", WidthCSS("Ação", "normal normal 600 14px/1 Inter"), Width("Ação", 14, true))
	near("no weight", WidthCSS("Ação", "14.5px Inter"), Width("Ação", 14.5, false))
	near("no size", WidthCSS("Ação", ""), Width("Ação", 12, false))
	if Width("iii", 12, false) >= Width("WWW", 12, false) || Width("Ação", 12, false) >= Width("Ação", 12, true) {
		t.Error("every letter has the same width")
	}
	if Width("世界", 12, false) <= 0 {
		t.Error("a letter that the font does not have takes no place")
	}
}
