package boards

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"app/engine/block"
	"app/engine/expr"
	"app/engine/model"
	"app/engine/ordered"
)

// Lent is a number that another one is made with, as the reader sees it.
type Lent struct {
	Name   string
	Value  float64
	Format *model.Format
}

// Work gives the number of a formula and how to write it, nil when there is none: something that
// it needs is not known, or it divides by zero. Numbers in several currencies make no other.
func Work(tree expr.Node, numbers map[string]Lent) (value *float64, format *model.Format, currencies []string) {
	used := map[string]Lent{}
	for _, name := range expr.Fields(tree) {
		if number, ok := numbers[name]; ok {
			used[name] = number
		}
	}
	format = formatOf(tree, used)
	if currencies = currenciesOf(used); len(currencies) > 1 {
		return nil, format, currencies
	}
	value = expr.Evaluate(tree, func(name string) *float64 {
		if one, ok := used[name]; ok {
			return &one.Value
		}

		return nil
	})

	return value, format, nil
}

// mix puts the number of a formula in the place of the ones that the card asked for. The other
// cards are drawn for this same reader, so nobody hears a number that they do not see there.
func (d *drawer) mix(ctx context.Context, drawing *Drawing) error {
	mix := d.Spec.Display.Style.Mix
	numbers, isNumber := drawing.Block.(*block.KPIs)
	if mix == nil || !isNumber {
		return nil
	}
	tree, err := expr.ParseMetric(mix.Formula)
	if err != nil {
		return err
	}
	known := map[string]Lent{}
	for _, item := range numbers.Items {
		if number, ok := block.Number(item.Value); ok {
			known[item.Col] = Lent{item.Label, number, item.Format}
		}
	}
	result := block.KPI{Label: mix.Label, Col: "mix"}
	missing := 0
	for _, name := range slices.Sorted(maps.Keys(mix.Cards)) {
		number, err := d.numberOf(ctx, mix.Cards[name])
		if err != nil {
			return err
		}
		if number == nil {
			missing++
			continue
		}
		known[name] = *number
		// Under the result, for the reader to know what is in it.
		result.Comparisons = append(result.Comparisons, block.Comparison{Label: number.Name, Value: ordered.FormatFloat(number.Value), Format: number.Format})
	}
	notices := slices.Clone(numbers.Notices)
	if missing > 0 {
		notices = append(notices, block.Notice{Reason: block.MissingCards, Count: missing})
	}
	value, format, currencies := Work(tree, known)
	if len(currencies) > 0 {
		notices = append(notices, block.Notice{Reason: block.Currencies, Examples: currencies})
	}
	if value != nil {
		result.Value = ordered.FormatFloat(*value)
	}
	result.Format = cmp.Or(mix.Format, format)
	same := *numbers
	same.Items, same.Columns = []block.KPI{result}, 0
	same.Notices = notices
	drawing.Block = &same

	return nil
}

func currenciesOf(numbers map[string]Lent) []string {
	found := map[string]bool{}
	for _, one := range numbers {
		if one.Format != nil && one.Format.Kind == "currency" {
			found[strings.ToUpper(one.Format.Currency)] = true
		}
	}

	return slices.Sorted(maps.Keys(found))
}

// formatOf is how the result is written when nobody chose: a sum of amounts is an amount.
func formatOf(tree expr.Node, numbers map[string]Lent) *model.Format {
	plain := &model.Format{Kind: "number"}
	if !adds(tree) {
		return plain
	}
	var format *model.Format
	for _, one := range numbers {
		if one.Format == nil || format != nil && one.Format.Kind != format.Kind {
			return plain
		}
		format = one.Format
	}
	if format == nil {
		return plain
	}

	return format
}

// adds tells whether an expression only puts together numbers of the same kind.
func adds(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.Field, *expr.Null:
		return true
	case *expr.Number:
		return node.Value == int64(0)
	case *expr.Unary:
		return adds(node.Operand)
	case *expr.Binary:
		return (node.Op == "+" || node.Op == "-") && adds(node.Left) && adds(node.Right)
	case *expr.Call:
		return node.Name == "coalesce" && !slices.ContainsFunc(node.Args, func(one expr.Node) bool { return !adds(one) })
	}

	return false
}
