package boards

import (
	"context"
	"maps"
	"slices"
	"strings"

	"app/engine/block"
	"app/engine/expr"
	"app/engine/model"
	"app/engine/ordered"
)

// lent is the number of another card, as the reader sees it there.
type lent struct {
	name   string
	value  float64
	format *model.Format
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
	known := map[string]lent{}
	for _, item := range numbers.Items {
		if number, ok := block.Number(item.Value); ok {
			known[item.Col] = lent{item.Label, number, item.Format}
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
		result.Comparisons = append(result.Comparisons, block.Comparison{Label: number.name, Value: ordered.FormatFloat(number.value), Format: number.format})
	}
	notices := slices.Clone(numbers.Notices)
	if missing > 0 {
		notices = append(notices, block.Notice{Reason: block.MissingCards, Count: missing})
	}
	used := map[string]lent{}
	for _, name := range expr.Fields(tree) {
		if number, ok := known[name]; ok {
			used[name] = number
		}
	}
	if currencies := currenciesOf(used); len(currencies) > 1 {
		notices = append(notices, block.Notice{Reason: block.Currencies, Examples: currencies})
	} else if number := expr.Evaluate(tree, func(name string) *float64 {
		if one, ok := used[name]; ok {
			return &one.value
		}

		return nil
	}); number != nil {
		result.Value = ordered.FormatFloat(*number)
	}
	if result.Format = mix.Format; result.Format == nil {
		result.Format = formatOf(tree, used)
	}
	same := *numbers
	same.Items, same.Columns = []block.KPI{result}, 0
	same.Notices = notices
	drawing.Block = &same

	return nil
}

func currenciesOf(numbers map[string]lent) []string {
	found := map[string]bool{}
	for _, one := range numbers {
		if one.format != nil && one.format.Kind == "currency" {
			found[strings.ToUpper(one.format.Currency)] = true
		}
	}

	return slices.Sorted(maps.Keys(found))
}

// formatOf is how the result is written when nobody chose: a sum of amounts is an amount.
func formatOf(tree expr.Node, numbers map[string]lent) *model.Format {
	plain := &model.Format{Kind: "number"}
	if !adds(tree) {
		return plain
	}
	var format *model.Format
	for _, one := range numbers {
		if one.format == nil || format != nil && one.format.Kind != format.Kind {
			return plain
		}
		format = one.format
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
