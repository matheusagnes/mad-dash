package insight

import (
	"app/engine/block"
	"app/engine/model"
)

// Headline is one of the numbers that go in a short message.
type Headline struct {
	Widget string
	Metric string
	Value  float64
	Summed bool
	Format *model.Format
}

// Headlines takes the first numbers of a dashboard, up to a limit. It only adds up what
// can be: not rates, nor columns that may be years or codes, nor half of the rows.
func Headlines(widgets []Widget, limit int) []Headline {
	var headlines []Headline
	for _, widget := range widgets {
		all := seriesOf(widget.Block)
		if trend, ok := widget.Block.(*block.Trend); ok && len(all[0].values) > 0 {
			// It is the last value that the widget shows.
			all = []series{{name: trend.Label, values: all[0].values[len(all[0].values)-1:], format: trend.Format}}
		}
		_, isTable := widget.Block.(*block.Table)
		for i, s := range all {
			if i == 0 && len(all) > 1 && s.name == "value" || s.isEmpty() {
				continue // each part of it follows
			}
			headline := Headline{Widget: widget.Name, Metric: s.name, Value: s.values[0], Format: s.format, Summed: len(s.values) > 1}
			if s.name == "value" || s.name == widget.Name {
				headline.Metric = ""
			}
			if headline.Summed {
				measures := s.format != nil && (s.format.Kind == "currency" || s.format.Kind == "number")
				if widget.Truncated || !s.adds() || s.format != nil && s.format.Kind == "percent" || isTable && !measures {
					continue
				}
				headline.Value = 0
				for _, value := range s.values {
					if isThere(value) {
						headline.Value += value
					}
				}
			}
			if len(headlines) == limit {
				return headlines
			}
			headlines = append(headlines, headline)
		}
	}

	return headlines
}
