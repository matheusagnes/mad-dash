package calculation

import (
	"slices"
	"time"

	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

// before moves the period of a question back. It is not ok when the question has none, and
// so nothing to be compared with.
func (p *Plan) before(c *sqlgen.Calculation, filters []model.Filter, options sqlgen.Options) (moved []model.Filter, ok bool, err error) {
	moved = slices.Clone(filters)
	for i, filter := range moved {
		if filter.Field == c.Date {
			if moved[i], err = options.Dated(filter); err != nil {
				return nil, false, err
			}
		}
	}
	if p.time < 0 {
		today, err := options.Today()
		if err != nil {
			return nil, false, err
		}
		from, to := ends(moved, c.Date)
		switch {
		case from.IsZero() && (to.IsZero() || c.Unit == ""), !from.IsZero() && to.IsZero() && from.After(today.Time):
			return nil, false, nil
		case to.IsZero():
			// Until today, and the period before ends before it too.
			to = today.Time
			moved = append(moved, model.Filter{Field: c.Date, Op: "<=", Value: to.Format(time.DateOnly)})
		}
		if c.Unit == "" {
			c.Back, c.Unit = length(moved, c.Date, from, to)
		}
	}
	for i, filter := range moved {
		if filter.Field == c.Date {
			moved[i] = each(filter, func(day time.Time, last bool) time.Time {
				out := period.Add(day, c.Unit, -c.Back)
				// The month before one of 28 days ends on the 31st.
				if ends := period.Add(period.Week(0).Start(day, "month"), "month", 1).AddDate(0, 0, -1); last && day.Equal(ends) &&
					c.Unit != "day" && c.Unit != "week" {
					out = period.Add(period.Week(0).Start(out, "month"), "month", 1).AddDate(0, 0, -1)
				}

				return out
			})
		}
	}

	return moved, true, nil
}

// Ends are the first and the last day that the filters of a question leave of a date, zero for
// none.
func Ends(filters []model.Filter, date string, options sqlgen.Options) (from, to time.Time, err error) {
	dated := slices.Clone(filters)
	for i, filter := range dated {
		if filter.Field == date {
			if dated[i], err = options.Dated(filter); err != nil {
				return from, to, err
			}
		}
	}
	from, to = ends(dated, date)

	return from, to, nil
}

// ends are the first and the last day that the filters on a date leave, zero for none.
func ends(filters []model.Filter, date string) (from, to time.Time) {
	for _, filter := range filters {
		if filter.Field != date {
			continue
		}
		days := daysOf(filter)
		if len(days) == 0 {
			continue
		}
		first, last := slices.MinFunc(days, time.Time.Compare), slices.MaxFunc(days, time.Time.Compare)
		switch filter.Op {
		case ">=":
			last = time.Time{}
		case ">":
			first, last = first.AddDate(0, 0, 1), time.Time{}
		case "<=":
			first = time.Time{}
		case "<":
			first, last = time.Time{}, last.AddDate(0, 0, -1)
		case "=", "in", "between":
		default:
			continue
		}
		if first.After(from) {
			from = first
		}
		if !last.IsZero() && (to.IsZero() || last.Before(to)) {
			to = last
		}
	}

	return from, to
}

// length is how far the period before is. Whole months follow the calendar, and any other
// days are compared with as many before them.
func length(filters []model.Filter, date string, from, to time.Time) (int, string) {
	for _, filter := range filters {
		if written, ok := period.Parse(filter.Period); ok && filter.Field == date {
			return written.Length()
		}
	}
	if from.Day() == 1 && to.AddDate(0, 0, 1).Day() == 1 {
		return (to.Year()-from.Year())*12 + int(to.Month()-from.Month()) + 1, "month"
	}

	return int(to.Sub(from).Hours()/24) + 1, "day"
}

// since makes the filters on a date begin earlier.
func since(filters []model.Filter, date string, options sqlgen.Options, earlier func(time.Time) time.Time) ([]model.Filter, error) {
	out := slices.Clone(filters)
	for i, filter := range out {
		if filter.Field != date {
			continue
		}
		filter, err := options.Dated(filter)
		if err != nil {
			return nil, err
		}
		days := daysOf(filter)
		if len(days) == 0 {
			continue
		}
		first := earlier(slices.MinFunc(days, time.Time.Compare)).Format(time.DateOnly)
		switch filter.Op {
		case ">=", ">":
			filter.Op, filter.Value = ">=", first
		case "between":
			filter.Value = []any{first, filter.Value.([]any)[1]}
		case "=", "in":
			filter.Op, filter.Value = "between", []any{first, slices.MaxFunc(days, time.Time.Compare).Format(time.DateOnly)}
		}
		out[i] = filter
	}

	return out, nil
}

func daysOf(filter model.Filter) []time.Time {
	var days []time.Time
	each(filter, func(day time.Time, _ bool) time.Time {
		days = append(days, day)

		return day
	})

	return days
}

// each changes the days of a filter, and leaves their hours. last: it is where a period ends.
func each(filter model.Filter, change func(day time.Time, last bool) time.Time) model.Filter {
	written := func(value any, last bool) any {
		text, _ := value.(string)
		if len(text) < len(time.DateOnly) {
			return value
		}
		day, err := time.Parse(time.DateOnly, text[:len(time.DateOnly)])
		if err != nil {
			return value
		}

		return change(day, last).Format(time.DateOnly) + text[len(time.DateOnly):]
	}
	values, isList := filter.Value.([]any)
	if !isList {
		filter.Value = written(filter.Value, filter.Op == "<=")

		return filter
	}
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = written(value, filter.Op == "between" && i == len(values)-1)
	}
	filter.Value = out

	return filter
}
