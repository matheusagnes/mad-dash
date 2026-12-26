// Package overview puts the customers of an organization side by side, with the same indicators.
// Every number is read with the access of who looks, from what is of that customer.
package overview

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"app/boards"
	"app/customers"
	"app/engine/expr"
	"app/engine/model"
	"app/models"
	"app/permissions"
	"app/tenant"
)

const (
	// PageSize is how many customers are in one page.
	PageSize = 20
	// MaxTotal is how many customers a total may be of. Each one is a question or more.
	MaxTotal = 300
)

// Days are the periods that somebody may ask for. All of them end yesterday, because the day of
// today is not over.
var Days = []string{"7", "15", "30"}

type Status string

const (
	OK Status = "ok"
	// None: there is nothing to read of this customer, or the reader may not see it. The answer does
	// not say which.
	None Status = "none"
	// Empty: it was read, and there is no number, as in a division by zero.
	Empty Status = "empty"
	// Failed: somebody has to look at the connection. It is never a zero.
	Failed Status = "failed"
	// Currencies: numbers in different currencies are not added up.
	Currencies Status = "currencies"
	// NoTotal: the number of several customers is not made of the ones of each, as in an average.
	NoTotal Status = "no_total"
)

// Cell is an indicator of a customer, in the period and in the one of the same size before it.
type Cell struct {
	Status   Status        `json:"status"`
	Value    *float64      `json:"value"`
	Previous *float64      `json:"previous"`
	Format   *model.Format `json:"format,omitzero"`
	// From are the models that are in the number.
	From []string `json:"from"`

	adds   bool
	inputs map[string]Cell
}

// Amount is a total in one currency.
type Amount struct {
	Value    float64       `json:"value"`
	Previous *float64      `json:"previous"`
	Format   *model.Format `json:"format,omitzero"`
}

// Total is an indicator of all the customers that the reader may see.
type Total struct {
	Status  Status   `json:"status"`
	Amounts []Amount `json:"amounts"`
	// Customers is how many are in it, and Failed how many should be and could not be read.
	Customers int `json:"customers"`
	Failed    int `json:"failed"`
}

// Span is some days, with the first and the last.
type Span struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Periods are the last days before today, and the same number of days before them.
func Periods(today time.Time, days int) (now, before Span) {
	span := func(end time.Time) Span {
		return Span{end.AddDate(0, 0, 1-days).Format(time.DateOnly), end.Format(time.DateOnly)}
	}

	return span(today.AddDate(0, 0, -1)), span(today.AddDate(0, 0, -1-days))
}

// Indicators are the ones that the organization chose.
func Indicators(ctx context.Context) ([]models.Indicator, error) {
	found, err := tenant.Query[models.CustomerOverview](ctx).Get(ctx)
	if err != nil || len(found) == 0 {
		return []models.Indicator{}, err
	}

	return found[0].Indicators.V, nil
}

// Customers are the ones that are in the overview of the reader, in order. With the ULID of
// somebody, only the ones that this person works for.
func Customers(ctx context.Context, member string) (found []models.Customer, team []models.User, err error) {
	all, err := customers.Visible(ctx).WhereNull("archived_at").OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, len(all))
	for i, one := range all {
		ids[i] = one.ID
	}
	groups, err := customers.Groups(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	for _, one := range all {
		works := member == ""
		if group := groups[one.ID][models.Team]; group != nil {
			for _, user := range group.Members {
				works = works || user.ULID == member
				if !slices.ContainsFunc(team, func(known models.User) bool { return known.ID == user.ID }) {
					team = append(team, user)
				}
			}
		}
		if works {
			found = append(found, one)
		}
	}
	slices.SortFunc(team, func(a, b models.User) int { return strings.Compare(a.Name+a.ULID, b.Name+b.ULID) })

	return found, team, nil
}

// Cells are the indicators of some customers, by the id of each one and by the key.
func Cells(ctx context.Context, may *permissions.Permissions, indicators []models.Indicator, of []models.Customer, days int) (map[int64]map[string]Cell, error) {
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	read, err := readAll(ctx, may, indicators, of, today.Time, days)
	if err != nil {
		return nil, err
	}
	cells := map[int64]map[string]Cell{}
	for _, customer := range of {
		row := map[string]Cell{}
		for _, one := range indicators {
			if one.Formula == "" {
				row[one.Key] = sum(one, read, customer.ID)
			}
		}
		for _, one := range indicators {
			if one.Formula != "" {
				row[one.Key] = worked(one, row)
			}
		}
		cells[customer.ID] = row
	}

	return cells, nil
}

// sum puts together the readings of a customer.
func sum(one models.Indicator, read answers, customer int64) Cell {
	cell := Cell{Status: None, From: []string{}}
	for i := range one.Readings {
		part, isThere := read[place{customer, one.Key, i}]
		if !isThere {
			continue
		}
		if part.failed {
			return Cell{Status: Failed, From: []string{}}
		}
		if !slices.Contains(cell.From, part.name) {
			cell.From = append(cell.From, part.name)
		}
		now, before := part.now, part.before
		if cell.Status == OK && isNothing(now) && isNothing(before) {
			continue // in whatever currency
		}
		if cell.Status == None {
			cell.Status, cell.Value, cell.Previous, cell.Format, cell.adds = OK, now.Value, before.Value, now.Format, now.Adds
			continue
		}
		switch {
		case !cell.adds || !now.Adds: // somebody changed the metric after it was chosen
			return Cell{Status: Failed, From: []string{}}
		case isZero(cell):
			cell.Value, cell.Previous, cell.Format = now.Value, before.Value, now.Format
			continue
		case currencyOf(cell.Format) != currencyOf(now.Format):
			return Cell{Status: Currencies, From: cell.From}
		}
		cell.Value, cell.Previous = plus(cell.Value, now.Value), plus(cell.Previous, before.Value)
	}
	if cell.Status == OK && cell.Value == nil {
		cell.Status = Empty
	}

	return cell
}

func isZero(cell Cell) bool {
	return cell.Value != nil && *cell.Value == 0 && cell.Previous != nil && *cell.Previous == 0
}

func isNothing(number boards.Figure) bool {
	return number.Adds && number.Value != nil && *number.Value == 0
}

func plus(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}

	return new(*a + *b)
}

func currencyOf(format *model.Format) string {
	if format == nil || format.Kind != "currency" {
		return ""
	}

	return cmp.Or(strings.ToUpper(format.Currency), "¤")
}

// worked gives the result of a formula over the other indicators of the same row.
func worked(one models.Indicator, row map[string]Cell) Cell {
	cell := Cell{Status: Failed, From: []string{}, inputs: map[string]Cell{}}
	tree, err := expr.ParseMetric(one.Formula)
	if err != nil {
		return cell
	}
	hasNone := false
	for _, name := range expr.Fields(tree) {
		input := row[name]
		if input.Status == Failed || input.Status == Currencies {
			return Cell{Status: input.Status, From: []string{}}
		}
		hasNone = hasNone || input.Status == None || input.Status == ""
		cell.inputs[name] = input
	}
	value, format, currencies := boards.Work(tree, lent(cell.inputs, func(c Cell) *float64 { return c.Value }))
	if len(currencies) > 1 {
		return Cell{Status: Currencies, From: []string{}}
	}
	cell.Previous, _, _ = boards.Work(tree, lent(cell.inputs, func(c Cell) *float64 { return c.Previous }))
	cell.Status, cell.Value, cell.Format = OK, value, written(one, format)
	if value == nil {
		cell.Status = Empty
		if hasNone {
			cell.Status = None
		}
	}

	return cell
}

func written(one models.Indicator, format *model.Format) *model.Format {
	if one.Percent {
		return &model.Format{Kind: "percent"}
	}

	return format
}

func lent(cells map[string]Cell, of func(Cell) *float64) map[string]boards.Lent {
	numbers := map[string]boards.Lent{}
	for name, cell := range cells {
		if value := of(cell); value != nil {
			numbers[name] = boards.Lent{Name: name, Value: *value, Format: cell.Format}
		}
	}

	return numbers
}

// Totals puts all the customers together. A formula is worked out again from the totals, because
// the sum of some ratios is the ratio of nothing.
func Totals(indicators []models.Indicator, cells map[int64]map[string]Cell) map[string]Total {
	totals := map[string]Total{}
	for _, one := range indicators {
		if one.Formula == "" {
			totals[one.Key] = added(one.Key, cells)
		} else {
			totals[one.Key] = again(one, cells)
		}
	}

	return totals
}

func added(key string, cells map[int64]map[string]Cell) Total {
	total := Total{Status: None, Amounts: []Amount{}}
	at := map[string]int{}
	for _, customer := range sorted(cells) {
		cell := cells[customer][key]
		switch {
		case cell.Status == Failed || cell.Status == Currencies:
			total.Failed++
			continue
		case cell.Status != OK && cell.Status != Empty:
			continue
		case !cell.adds:
			return Total{Status: NoTotal, Amounts: []Amount{}}
		}
		total.Customers++
		currency := currencyOf(cell.Format)
		if i, known := at[currency]; known {
			total.Amounts[i].Value += *cell.Value
			total.Amounts[i].Previous = plus(total.Amounts[i].Previous, cell.Previous)
			continue
		}
		at[currency] = len(total.Amounts)
		total.Amounts = append(total.Amounts, Amount{*cell.Value, cell.Previous, cell.Format})
	}

	return total.settled()
}

// again works a formula out of the sums of what it reads, over the customers that have all of it.
func again(one models.Indicator, cells map[int64]map[string]Cell) Total {
	total := Total{Status: None, Amounts: []Amount{}}
	tree, err := expr.ParseMetric(one.Formula)
	if err != nil {
		return Total{Status: Failed, Amounts: []Amount{}}
	}
	sums, currencies := map[string]Cell{}, map[string]bool{}
	for _, customer := range sorted(cells) {
		cell := cells[customer][one.Key]
		if cell.Status == Failed || cell.Status == Currencies {
			total.Failed++
			continue
		}
		isWhole := true
		for _, input := range cell.inputs {
			isWhole = isWhole && input.Status == OK
		}
		if cell.Status != OK && !isWhole {
			continue
		}
		total.Customers++
		for name, input := range cell.inputs {
			if input.Status != OK {
				continue
			}
			if !input.adds {
				return Total{Status: NoTotal, Amounts: []Amount{}}
			}
			if currency := currencyOf(input.Format); currency != "" {
				currencies[currency] = true
			}
			if sum, known := sums[name]; known {
				input.Value, input.Previous = plus(sum.Value, input.Value), plus(sum.Previous, input.Previous)
			}
			sums[name] = input
		}
	}
	if len(currencies) > 1 {
		return Total{Status: Currencies, Amounts: []Amount{}, Failed: total.Failed}
	}
	value, format, _ := boards.Work(tree, lent(sums, func(c Cell) *float64 { return c.Value }))
	previous, _, _ := boards.Work(tree, lent(sums, func(c Cell) *float64 { return c.Previous }))
	if value != nil && total.Customers > 0 {
		total.Amounts = append(total.Amounts, Amount{*value, previous, written(one, format)})
	}

	return total.settled()
}

func (t Total) settled() Total {
	switch {
	case len(t.Amounts) > 0:
		t.Status = OK
	case t.Failed > 0:
		t.Status = Failed
	}

	return t
}

func sorted(cells map[int64]map[string]Cell) []int64 { return slices.Sorted(maps.Keys(cells)) }
