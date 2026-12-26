package live

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"time"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/widget"
)

// Quote is a series that the Central Bank publishes.
type Quote struct {
	Series int
	// Every is how often there is a new one, which says how much of its date to write.
	Every string // day, month
	Rate  bool   // a percent, and not an amount in reais
	// Set: it is decided for the days to come, and the one before says nothing.
	Set bool
}

// Quotes are the ones to choose from, by name.
var Quotes = map[string]Quote{
	"usd":    {Series: 1, Every: "day"},
	"eur":    {Series: 21619, Every: "day"},
	"gbp":    {Series: 21623, Every: "day"},
	"selic":  {Series: 432, Every: "day", Rate: true, Set: true},
	"cdi":    {Series: 4389, Every: "day", Rate: true, Set: true},
	"ipca":   {Series: 433, Every: "month", Rate: true},
	"ipca12": {Series: 13522, Every: "month", Rate: true},
	"igpm":   {Series: 189, Every: "month", Rate: true},
}

// Reading is a quote at its date, with the one before.
type Reading struct {
	Value  float64   `json:"value"`
	At     time.Time `json:"at"`
	Before *Reading  `json:"before,omitzero"`
}

var errNoReading = errors.New("the source has no number")

// ReadSeries takes the last number of an answer that is not of a day to come.
func ReadSeries(answer []byte, now time.Time) (*Reading, error) {
	var rows []struct {
		Date  string `json:"data"`
		Value string `json:"valor"`
	}
	if err := json.Unmarshal(answer, &rows); err != nil {
		return nil, err
	}
	var all []Reading
	for _, row := range rows {
		at, failed := time.ParseInLocation("02/01/2006", row.Date, now.Location())
		value, wrong := strconv.ParseFloat(row.Value, 64)
		if failed == nil && wrong == nil && !at.After(now) {
			all = append(all, Reading{Value: value, At: at})
		}
	}
	// Some series come from the newest to the oldest.
	slices.SortFunc(all, func(a, b Reading) int { return a.At.Compare(b.At) })
	if len(all) == 0 {
		return nil, errNoReading
	}
	last := all[len(all)-1]
	if len(all) > 1 {
		last.Before = &all[len(all)-2]
	}

	return &last, nil
}

// QuotesBlock draws them in the order that somebody chose. One without a reading is left empty.
func (c *Card) QuotesBlock(language string, readings map[string]*Reading) *block.KPIs {
	reader, words := locale.Of(language), wordsOf(language)
	drawn := &block.KPIs{Header: block.Header{Type: widget.KPIs}}
	for _, name := range c.Quotes {
		quote, item := Quotes[name], block.KPI{Label: words.quotes[name]}
		written := func(r *Reading) (string, *model.Format, string) {
			style := model.DateStyle("short")
			if quote.Every == "month" {
				style = "month"
			}
			on := reader.Styled(r.At.Format(time.DateOnly), style)
			if quote.Rate {
				// Moved as a text, so that 0.36 is 0.0036.
				value, _ := strconv.ParseFloat(strconv.FormatFloat(r.Value, 'f', -1, 64)+"e-2", 64)

				return strconv.FormatFloat(value, 'f', -1, 64), &model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(2)}}, on
			}

			return strconv.FormatFloat(r.Value, 'f', -1, 64), &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL", Decimals: new(4)}}, on
		}
		if reading := readings[name]; reading != nil {
			value, format, on := written(reading)
			item.Value, item.Format, item.Sub = value, format, on+" · "+centralBank.Name
			if before := reading.Before; before != nil && !quote.Set {
				value, format, on := written(before)
				item.Comparisons = []block.Comparison{{Label: on, Value: value, Format: format}}
			}
		}
		drawn.Items = append(drawn.Items, item)
	}

	return drawn
}
