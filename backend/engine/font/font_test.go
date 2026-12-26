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
	near("nothing", Inter().Width("", 12, false), 0)
	near("twice the size", Inter().Width("São João", 24, false), 2*Inter().Width("São João", 12, false))
	near("CSS", Inter().WidthCSS("Ação", "bold 14px Inter, sans-serif"), Inter().Width("Ação", 14, true))
	near("a weight", Inter().WidthCSS("Ação", "normal normal 600 14px/1 Inter"), Inter().Width("Ação", 14, true))
	near("no weight", Inter().WidthCSS("Ação", "14.5px Inter"), Inter().Width("Ação", 14.5, false))
	near("no size", Inter().WidthCSS("Ação", ""), Inter().Width("Ação", 12, false))
	if Inter().Width("iii", 12, false) >= Inter().Width("WWW", 12, false) || Inter().Width("Ação", 12, false) >= Inter().Width("Ação", 12, true) {
		t.Error("every letter has the same width")
	}
	if Inter().Width("世界", 12, false) <= 0 {
		t.Error("a letter that the font does not have takes no place")
	}
}
