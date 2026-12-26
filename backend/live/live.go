// Package live brings what a live card shows from who publishes it, and keeps it for everybody: the
// numbers are the same for every organization, and the sources ask not to be called for nothing.
package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"golang.org/x/sync/singleflight"

	"app/engine/block"
	"app/engine/live"
	"app/engine/places"
	"app/release"
	"app/services"
	"app/tenant"
)

const (
	// The Central Bank publishes the quotes of a day once.
	quotesAge = time.Hour
	// The weather service asks for three hours far from the Nordic countries. Its forecast has each
	// hour, so the one of now is right all the same.
	weatherAge = 3 * time.Hour
	// What the source said the last time is shown with its date while it does not answer.
	kept = 14 * 24 * time.Hour
	// rest is how long a source that failed is left alone.
	rest = 5 * time.Minute
)

// ErrOff is for an installation that asks nobody.
var ErrOff = errors.New("MD_LIVE_DATA is off")

// Shown is a card ready to draw.
type Shown struct {
	Block  *block.KPIs `json:"block"`
	Source live.Source `json:"source"`
	// CheckedAt is when the source was asked, or nil when it never answered.
	CheckedAt *string `json:"checkedAt"`
}

// Show gives the card in a language, with the hours of the organization.
func Show(ctx context.Context, card *live.Card, language string) (*Shown, error) {
	if services.From(ctx).LiveData == nil {
		return nil, ErrOff
	}
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx).In(zone)
	shown := &Shown{Source: card.Source()}
	checked := func(at time.Time) {
		if written := at.UTC().Format(time.RFC3339); shown.CheckedAt == nil || written < *shown.CheckedAt {
			shown.CheckedAt = &written // the oldest of them
		}
	}
	if card.City != "" {
		forecast, err := weatherOf(ctx, card.City)
		if err != nil {
			return nil, err
		}
		checked(forecast.At)
		shown.Block = card.WeatherBlock(language, forecast.Value, now)

		return shown, nil
	}
	readings := map[string]*live.Reading{}
	var last error
	for _, name := range card.Quotes {
		reading, err := quoteOf(ctx, name)
		if err != nil {
			last = err

			continue
		}
		checked(reading.At)
		readings[name] = reading.Value
	}
	if len(readings) == 0 {
		return nil, last
	}
	shown.Block = card.QuotesBlock(language, readings)

	return shown, nil
}

func quoteOf(ctx context.Context, name string) (*answer[live.Reading], error) {
	// The Central Bank is in Brasília, and a date of its series is of there.
	brasilia := time.FixedZone("BRT", -3*60*60)

	return remembered(ctx, "live.quote."+name, quotesAge, func(ctx context.Context, now time.Time) (*live.Reading, error) {
		// The target of a rate is published for the weeks to come.
		last := 2
		if live.Quotes[name].Set {
			last = 20
		}
		address := fmt.Sprintf("https://api.bcb.gov.br/dados/serie/bcdata.sgs.%d/dados/ultimos/%d?formato=json", live.Quotes[name].Series, last)
		body, err := get(ctx, address, "mad-dash/"+release.Version())
		if err != nil {
			return nil, err
		}

		return live.ReadSeries(body, now.In(brasilia))
	})
}

func weatherOf(ctx context.Context, city string) (*answer[live.Forecast], error) {
	return remembered(ctx, "live.weather."+city, weatherAge, func(ctx context.Context, now time.Time) (*live.Forecast, error) {
		at, isKnown := places.CenterOf(city)
		if !isKnown {
			return nil, fmt.Errorf("the municipality %s has no center", city)
		}
		degrees := func(value float64) string { return strconv.FormatFloat(value, 'f', 2, 64) }
		// Its terms ask for the address of who calls, to write to them when something goes wrong.
		body, err := get(ctx, "https://api.met.no/weatherapi/locationforecast/2.0/compact?lat="+degrees(at.Latitude)+"&lon="+degrees(at.Longitude),
			"mad-dash/"+release.Version()+" "+services.From(ctx).Settings.StudioURL)
		if err != nil {
			return nil, err
		}

		return live.ReadForecast(body, now)
	})
}

type answer[T any] struct {
	Value *T        `json:"value"`
	At    time.Time `json:"at"`
}

var together singleflight.Group

// remembered asks again when the answer is older than age, once for everybody who waits in this
// server. While the source does not answer, the last answer stays.
func remembered[T any](ctx context.Context, key string, age time.Duration, ask func(ctx context.Context, now time.Time) (*T, error)) (*answer[T], error) {
	now := date.Now(ctx)
	before, isThere, err := cache.Get[answer[T]](ctx, key)
	if err != nil {
		return nil, err
	}
	if isThere && now.Sub(before.At) < age {
		return &before, nil
	}
	isResting, err := cache.Has(ctx, key+".resting")
	if err != nil {
		return nil, err
	}
	if !isResting {
		// Whoever waits with others must not lose the answer because the first one left.
		found, failed, _ := together.Do(key, func() (any, error) {
			ctx := context.WithoutCancel(ctx)
			value, err := ask(ctx, now)
			if err != nil {
				slog.WarnContext(ctx, "the source of a live card did not answer", "key", key, "error", err)

				return nil, errors.Join(err, cache.Put(ctx, key+".resting", true, rest))
			}
			got := answer[T]{value, now}

			return &got, cache.Put(ctx, key, got, kept)
		})
		if failed == nil {
			return found.(*answer[T]), nil
		}
	}
	if isThere {
		return &before, nil
	}

	return nil, errors.New("the source of a live card does not answer")
}

func get(ctx context.Context, address, agent string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", agent)
	request.Header.Set("Accept", "application/json")
	response, err := services.From(ctx).LiveData.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNonAuthoritativeInfo {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}

	return io.ReadAll(response.Body)
}
