package insight

import (
	"math"
	"slices"

	"app/engine/block"
	"app/engine/model"
)

// Number is one that somebody chose of a widget. Name is empty for the only one it has.
type Number struct {
	Name   string
	Value  float64
	Format *model.Format
}

// Pick reads a number by the names that a rule uses, or the first one without a name. The point is
// a label of the chart: without it, it is the last one of a chart that follows time.
func Pick(a Answer, name, point string) (Number, error) {
	if cards, ok := a.Block.(*block.KPIs); ok && slices.ContainsFunc(cards.Notices, func(n block.Notice) bool { return n.Reason == block.MissingCards }) {
		return Number{}, unavailable(ResultTruncated, "Numbers of other widgets could not be read, so this one is not of all of them.")
	}
	if name == "" {
		all := slices.DeleteFunc(seriesOf(a.Block), isBlank)
		if len(all) == 0 {
			return Number{}, unavailable(NumberUnavailable, "The widget has no number to read.")
		}
		name = all[0].name
	}
	s, err := find(a.Block, name)
	if err != nil {
		return Number{}, err
	}
	at := 0
	if days, ascending := timeline(s.labels); point != "" {
		at = slices.Index(s.labels, point)
	} else if s.ordered || len(days) > 0 && ascending {
		at = len(s.values) - 1
	} else if len(s.values) > 1 {
		at = -1
	}
	if at < 0 {
		return Number{}, unavailable(PointUnavailable, "Say which point of the chart the number is of.")
	}
	if value := s.values[at]; !isThere(value) || math.Abs(value) >= 1e14 {
		return Number{}, unavailable(NumberUnavailable, "The widget has no number there.")
	}
	if s.name == "value" || s.name == "right" {
		s.name = ""
	}

	return Number{s.name, s.values[at], s.format}, nil
}
