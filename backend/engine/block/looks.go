package block

import (
	"math"
	"slices"
	"strings"

	"app/engine/widget"
)

// Look is what makes a number stand out. It says what the color means, and never which
// color it is: that is of the theme, light or dark.
type Look struct {
	Tone  widget.Tone `json:"tone,omitzero"`
	Label string      `json:"label,omitzero"`
	// Strength is from 0 to 1, for a color that follows the size of the number. A rule has
	// none.
	Strength *float64 `json:"strength,omitzero"`
	// Bar is where a bar in the cell begins and ends, from 0 to 1.
	Bar *[2]float64 `json:"bar,omitzero"`
}

// ColumnLooks has one look for each row of a table, or nil.
type ColumnLooks struct {
	Col   string  `json:"col"`
	Cells []*Look `json:"cells"`
}

// paint gives the numbers of a column their looks, or nil when no condition is about it.
// others gives the cells of another column, in the same order.
func paint(conditions []widget.Condition, col string, values []any, others func(string) []any) []*Look {
	var looks []*Look
	for _, c := range conditions {
		if c.Col != col {
			continue
		}
		if looks == nil {
			looks = make([]*Look, len(values))
		}
		apply := scaled
		switch c.Kind {
		case widget.RuleCondition:
			apply = ruled
		case widget.BarCondition:
			apply = barred
		}
		apply(c, values, others, looks)
	}
	if !slices.ContainsFunc(looks, func(l *Look) bool { return l != nil }) {
		return nil
	}

	return looks
}

func lookAt(looks []*Look, i int) *Look {
	if looks[i] == nil {
		looks[i] = &Look{}
	}

	return looks[i]
}

// ruled gives a tone to the values that follow a rule. The first rule wins over the next
// ones, and over a scale.
func ruled(c widget.Condition, values []any, others func(string) []any, looks []*Look) {
	var than []any
	if c.ValueCol != "" {
		if than = others(c.ValueCol); than == nil {
			return
		}
	}
	for i, value := range values {
		with := c.Value
		if than != nil {
			with = than[i]
		}
		if (looks[i] == nil || looks[i].Tone == "" || looks[i].Strength != nil) && follows(c, value, with) {
			look := lookAt(looks, i)
			look.Tone, look.Label, look.Strength = c.Tone, c.Label, nil
		}
	}
}

func follows(c widget.Condition, value, with any) bool {
	isEmpty := value == nil || text(value) == ""
	switch c.Op {
	case "is_null":
		return isEmpty
	case "is_not_null":
		return !isEmpty
	}
	if isEmpty || with == nil {
		return false
	}
	n, isNumber := number(value)
	limit, isLimit := number(with)
	if !isNumber || !isLimit {
		written, with := strings.ToLower(text(value)), strings.ToLower(text(with))
		switch c.Op {
		case "=":
			return written == with
		case "!=":
			return written != with
		case "contains":
			return strings.Contains(written, with)
		}

		return false
	}
	switch c.Op {
	case "=":
		return n == limit
	case "!=":
		return n != limit
	case ">":
		return n > limit
	case ">=":
		return n >= limit
	case "<":
		return n < limit
	case "<=":
		return n <= limit
	case "between":
		return n >= limit && c.To != nil && n <= *c.To
	case "contains":
		return strings.Contains(text(value), text(with))
	}

	return false
}

// span is the least and the most of the numbers, or what somebody chose.
func span(low, high *float64, values []any) (float64, float64) {
	least, most := math.Inf(1), math.Inf(-1)
	for _, value := range values {
		if n, ok := number(value); ok {
			least, most = min(least, n), max(most, n)
		}
	}
	if low != nil {
		least = *low
	}
	if high != nil {
		most = *high
	}

	return least, most
}

func scaled(c widget.Condition, values []any, _ func(string) []any, looks []*Look) {
	least, most := span(c.Min, c.Max, values)
	for i, value := range values {
		n, ok := number(value)
		if !ok || looks[i] != nil && looks[i].Tone != "" {
			continue
		}
		if tone, strength := shade(n, least, most, c.Scale, c.Middle, c.Invert); strength > 0 {
			look := lookAt(looks, i)
			look.Tone, look.Strength = tone, &strength
		}
	}
}

// shade is how strong the color of a number is. The two sides of a middle are measured
// alike, so that the same distance has the same color.
func shade(n, least, most float64, scale widget.Scale, middle *float64, invert bool) (widget.Tone, float64) {
	if scale != widget.GoodBad {
		strength := 0.5
		if most > least {
			strength = (n - least) / (most - least)
		}
		if invert {
			strength = 1 - strength
		}

		return "", round(min(max(strength, 0), 1), 3)
	}
	center := 0.0
	if middle != nil {
		center = *middle
	}
	reach := max(math.Abs(most-center), math.Abs(center-least))
	if reach == 0 || n == center {
		return "", 0
	}
	tone := widget.Positive
	if n < center != invert {
		tone = widget.Negative
	}

	return tone, round(min(math.Abs(n-center)/reach, 1), 3)
}

// barred draws from zero, which is always in the column: a bar that began at the least
// number would make it look like nothing.
func barred(c widget.Condition, values []any, _ func(string) []any, looks []*Look) {
	least, most := span(c.Min, c.Max, values)
	if c.Min == nil {
		least = min(least, 0)
	}
	if c.Max == nil {
		most = max(most, 0)
	}
	if !(most > least) {
		return
	}
	place := func(n float64) float64 { return round(min(max((n-least)/(most-least), 0), 1), 4) }
	for i, value := range values {
		if n, ok := number(value); ok {
			from, to := place(0), place(n)
			lookAt(looks, i).Bar = &[2]float64{min(from, to), max(from, to)}
		}
	}
}
