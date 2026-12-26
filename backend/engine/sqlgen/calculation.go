package sqlgen

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
)

// Calculation is a column made from the answers to a question, and not by the database: the
// same metric a year before, what is accumulated so far, the place of each group.
type Calculation struct {
	Name   string          `json:"name"` // of the column, like the one of a metric
	Label  string          `json:"label,omitzero"`
	Metric string          `json:"metric"`
	Kind   CalculationKind `json:"kind"`

	// Back is how many of Unit before, for what compares. None is the period before.
	Back int    `json:"back,omitzero"`
	Unit string `json:"unit,omitzero"` // day, week, month, quarter, year
	// Date is the field whose filter is the period, for a question that has no dates in its
	// groups. It may be left out when only one is filtered.
	Date string `json:"date,omitzero"`
	// Restart is when what is accumulated goes back to zero: every week, month, quarter or
	// year. Empty for never.
	Restart string `json:"restart,omitzero"`
	Periods int    `json:"periods,omitzero"` // of a moving average
	// Within are the dimensions that make the whole of a share, or that a place is in. None
	// is all the rows.
	Within []string `json:"within,omitzero"`
	// Ascending gives the first place to the smallest.
	Ascending bool `json:"ascending,omitzero"`
}

type CalculationKind string

const (
	Previous      CalculationKind = "previous"
	Change        CalculationKind = "change"
	ChangePercent CalculationKind = "change_percent"
	RunningTotal  CalculationKind = "running_total"
	MovingAverage CalculationKind = "moving_average"
	Share         CalculationKind = "share"
	Rank          CalculationKind = "rank"
)

// Compares tells whether it is about another period.
func (k CalculationKind) Compares() bool { return k == Previous || k == Change || k == ChangePercent }

const (
	maxCalculations = 20
	maxPeriods      = 366
)

var (
	calculationKinds = []CalculationKind{Previous, Change, ChangePercent, RunningTotal, MovingAverage, Share, Rank}
	calendarUnits    = []string{"day", "week", "month", "quarter", "year"}
)

// ParseCalculations reads a list of {name, metric, kind, …}. Nil is an empty one.
func ParseCalculations(value any) ([]Calculation, error) {
	object := &ordered.Map{}
	object.Set("calculations", value)
	items, err := list(object, "calculations", maxCalculations)
	if err != nil {
		return nil, err
	}
	var out []Calculation
	for i, item := range items {
		c, problem := parseCalculation(item)
		if problem != "" {
			return nil, failure.New(failure.Invalid, fmt.Sprintf("calculations[%d]%s", i, problem),
				failure.Details("reason", "calculation", "index", i))
		}
		out = append(out, c)
	}

	return out, nil
}

func parseCalculation(item any) (Calculation, string) {
	object, ok := item.(*ordered.Map)
	if !ok {
		return Calculation{}, " must be an object."
	}
	var c Calculation
	for key, value := range object.All() {
		ok := true
		switch key {
		case "name":
			c.Name, ok = value.(string)
		case "label":
			c.Label, ok = value.(string)
		case "metric":
			c.Metric, ok = value.(string)
		case "kind":
			kind, _ := value.(string)
			c.Kind = CalculationKind(kind)
			if !slices.Contains(calculationKinds, c.Kind) {
				return c, fmt.Sprintf(".kind must be one of: %s.", strings.Join(texts(calculationKinds), ", "))
			}
		case "unit", "restart":
			unit, _ := value.(string)
			if !slices.Contains(calendarUnits, unit) || key == "restart" && unit == "day" {
				return c, fmt.Sprintf(".%s must be a unit of the calendar.", key)
			}
			if key == "unit" {
				c.Unit = unit
			} else {
				c.Restart = unit
			}
		case "date":
			c.Date, ok = value.(string)
		case "back", "periods":
			n, isInteger := value.(int64)
			if !isInteger || n < 1 || n > maxPeriods {
				return c, fmt.Sprintf(".%s must be a whole number between 1 and %d.", key, maxPeriods)
			}
			if key == "back" {
				c.Back = int(n)
			} else {
				c.Periods = int(n)
			}
		case "within":
			dimensions, isList := value.([]any)
			ok = isList
			for _, dimension := range dimensions {
				name, isText := dimension.(string)
				ok = ok && isText
				c.Within = append(c.Within, name)
			}
		case "ascending":
			c.Ascending, ok = value.(bool)
		default:
			return c, fmt.Sprintf(" has an unknown key '%s'.", key)
		}
		if !ok {
			return c, fmt.Sprintf(".%s is not of the right type.", key)
		}
	}

	switch {
	case c.Name == "" || c.Metric == "" || c.Kind == "":
		return c, " needs a name, a metric and a kind."
	case c.Kind.Compares():
		if (c.Back == 0) != (c.Unit == "") {
			return c, " needs both back and unit, or none of them for the period before."
		}
	case c.Back != 0 || c.Unit != "" || c.Date != "":
		return c, ": back, unit and date are for what compares with another period."
	}
	switch {
	case (c.Kind == MovingAverage) != (c.Periods != 0) || c.Periods == 1:
		return c, ": a moving average needs periods, at least 2, and nothing else has them."
	case c.Restart != "" && c.Kind != RunningTotal:
		return c, ": restart is for a running total."
	case c.Within != nil && c.Kind != Share && c.Kind != Rank:
		return c, ": within is for a share or a rank."
	case c.Ascending && c.Kind != Rank:
		return c, ": ascending is for a rank."
	}

	return c, ""
}

func texts[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}

	return out
}
