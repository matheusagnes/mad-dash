package prints

import (
	"fmt"
	"strings"
	"testing"

	"app/engine/paper"
)

// drawnAs writes a place as text: [] is a row of columns, () are rows, and _ a blank.
func drawnAs(place paper.Place) string {
	parts := make([]string, len(place.Parts))
	for i, part := range place.Parts {
		parts[i] = drawnAs(part)
		if place.Kind == paper.Columns {
			parts[i] += fmt.Sprint(place.Widths[i])
		}
	}
	switch place.Kind {
	case paper.Rows:
		return "(" + strings.Join(parts, " ") + ")"
	case paper.Columns:
		return "[" + strings.Join(parts, " ") + "]"
	case paper.Blank:
		return "_"
	}

	return place.Title
}

func TestTheCardsKeepTheirPlaces(t *testing.T) {
	at := func(title string, x, y, w, h int) placed {
		return placed{x, y, w, h, paper.Place{Kind: paper.Card, Title: title}}
	}
	for want, places := range map[string][]placed{
		"([a12])":                {at("a", 0, 0, 12, 4)},
		"([a6 b6] [c12])":        {at("c", 0, 4, 12, 2), at("b", 6, 0, 6, 4), at("a", 0, 0, 6, 4)},
		"([a8 ([b4] [c4])4])":    {at("a", 0, 0, 8, 4), at("b", 8, 0, 4, 2), at("c", 8, 2, 4, 2)},
		"([_3 a4 _5])":           {at("a", 3, 7, 4, 4)},
		"([([a5 _1] [b6])6 c6])": {at("a", 0, 0, 5, 2), at("b", 0, 2, 6, 2), at("c", 6, 1, 6, 3)},
		"([a4 _4 b4])":           {at("a", 0, 0, 4, 4), at("b", 8, 0, 4, 4)},
		"([(a b)6 _6])":          {at("a", 0, 0, 5, 4), at("b", 1, 2, 5, 4)},
		"([(a b c d)12])":        {at("a", 0, 0, 8, 2), at("b", 8, 0, 4, 4), at("c", 0, 2, 4, 4), at("d", 4, 4, 8, 2)},
	} {
		if got := drawnAs(rows(places, 0, columns)); got != want {
			t.Errorf("got %s, and not %s", got, want)
		}
	}
}
