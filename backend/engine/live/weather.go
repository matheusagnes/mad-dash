package live

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"strings"
	"time"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/places"
	"app/engine/widget"
)

// Forecast is what is kept of the one of a place.
type Forecast struct {
	Hours []Hour `json:"hours"`
}

// Hour starts at At. What follows it is not known for the last ones.
type Hour struct {
	At     time.Time `json:"at"`
	Degree float64   `json:"degree"`
	Wind   float64   `json:"wind"` // meters in a second
	Sky    string    `json:"sky,omitzero"`
	Rain   float64   `json:"rain,omitzero"` // millimeters until the next one
}

// ReadForecast keeps the days that a card shows.
func ReadForecast(answer []byte, now time.Time) (*Forecast, error) {
	type ahead struct {
		Summary struct {
			Symbol string `json:"symbol_code"`
		} `json:"summary"`
		Details struct {
			Rain float64 `json:"precipitation_amount"`
		} `json:"details"`
	}
	var sent struct {
		Properties struct {
			Series []struct {
				Time time.Time `json:"time"`
				Data struct {
					Instant struct {
						Details struct {
							Degree *float64 `json:"air_temperature"`
							Wind   float64  `json:"wind_speed"`
						} `json:"details"`
					} `json:"instant"`
					One *ahead `json:"next_1_hours"`
					Six *ahead `json:"next_6_hours"`
				} `json:"data"`
			} `json:"timeseries"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(answer, &sent); err != nil {
		return nil, err
	}
	forecast := &Forecast{}
	for _, one := range sent.Properties.Series {
		if one.Data.Instant.Details.Degree == nil || one.Time.After(now.Add(shownDays*24*time.Hour)) {
			continue
		}
		hour := Hour{At: one.Time, Degree: *one.Data.Instant.Details.Degree, Wind: one.Data.Instant.Details.Wind}
		next := one.Data.One
		if next == nil {
			next = one.Data.Six // after two days there is one for each six hours
		}
		if next != nil {
			hour.Sky, hour.Rain = next.Summary.Symbol, next.Details.Rain
		}
		forecast.Hours = append(forecast.Hours, hour)
	}
	if len(forecast.Hours) == 0 {
		return nil, errNoReading
	}

	return forecast, nil
}

const shownDays = 3

// WeatherBlock draws now, the rest of today, and the two days after it. Now is in the time zone of
// the reader.
func (c *Card) WeatherBlock(language string, forecast *Forecast, now time.Time) *block.KPIs {
	reader, words := locale.Of(language), wordsOf(language)
	drawn := &block.KPIs{Header: block.Header{Type: widget.KPIs}}
	city, uf, _ := places.Municipal(c.City)
	number := func(value float64, decimals int) string {
		return reader.Number(value, &model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(decimals)}})
	}
	if forecast == nil {
		drawn.Items = []block.KPI{{Label: city.Name + " (" + uf + ")"}}

		return drawn
	}

	current := forecast.Hours[0]
	for _, hour := range forecast.Hours {
		if !hour.At.After(now) {
			current = hour
		}
	}
	drawn.Items = append(drawn.Items, block.KPI{
		Label: city.Name + " (" + uf + ")", Value: number(math.Round(current.Degree), 0) + " °C",
		Sub: joined(words.sky(current.Sky), fmt.Sprintf(words.wind, number(math.Round(current.Wind*3.6), 0)),
			current.At.In(now.Location()).Format("15:04")+" · "+weather.Name),
	})
	for ahead := range shownDays {
		day := now.AddDate(0, 0, ahead)
		low, high, rain, count := math.Inf(1), math.Inf(-1), 0.0, 0
		for _, hour := range forecast.Hours {
			at := hour.At.In(now.Location())
			if at.YearDay() != day.YearDay() || at.Year() != day.Year() || hour.At.Before(current.At) {
				continue
			}
			low, high, rain, count = min(low, hour.Degree), max(high, hour.Degree), rain+hour.Rain, count+1
		}
		if count == 0 {
			continue
		}
		label := words.today
		switch ahead {
		case 0:
		case 1:
			label = words.tomorrow
		default:
			label = reader.Styled(day.Format(time.DateOnly), "weekday")
		}
		drawn.Items = append(drawn.Items, block.KPI{
			Label: label, Value: number(math.Round(low), 0) + " – " + number(math.Round(high), 0) + " °C",
			Sub: fmt.Sprintf(words.rain, number(rain, 1)),
		})
	}

	return drawn
}

func joined(parts ...string) string {
	kept := parts[:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}

	return strings.Join(kept, " · ")
}
