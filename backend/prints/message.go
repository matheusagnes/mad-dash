package prints

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"app/boards"
	"app/customers"
	"app/engine/block"
	"app/engine/chart"
	"app/engine/dashboard"
	"app/engine/paper"
	"app/models"
	"app/services"
	"app/tenant"
)

// The place that a message has for a chart, in pixels. Twice as many are drawn.
const (
	chartWide = 600
	chartHigh = 280
	// pictureWide is how many points a picture has for the chart.
	pictureWide = 450.0
)

type piece struct {
	Kind string `json:"kind"`
}

// Chart draws a card as a PNG for a message, or gives nil for one that is not a chart: the
// others say more as text.
func Chart(ctx context.Context, drawing *boards.Drawing, style *dashboard.CardStyle, locale string, from *models.Dashboard) ([]byte, error) {
	customer, err := customers.Of(ctx, from.CollectionID)
	if err != nil {
		return nil, err
	}
	dress, err := dressed(ctx, customer, from.ThemeID)
	if err != nil {
		return nil, err
	}

	return picture(ctx, drawing.Block, style, locale, dress)
}

// Sent draws a block that was already written for who asked for it.
func Sent(ctx context.Context, written jsontext.Value, locale string) ([]byte, error) {
	if its := services.From(ctx); its.Charts == nil || its.Paper == nil {
		return nil, nil
	}

	dress, err := dressed(ctx, nil)
	if err != nil {
		return nil, err
	}

	return picture(ctx, Written(written), nil, locale, dress)
}

// Written is a block as it was sent to somebody, to draw it again.
func Written(text jsontext.Value) block.Block { return sent{text: text} }

type sent struct {
	block.Header
	text jsontext.Value
}

func (s sent) MarshalJSONTo(to *jsontext.Encoder) error { return to.WriteValue(s.text) }

func picture(ctx context.Context, card block.Block, style *dashboard.CardStyle, locale string, dress *dress) ([]byte, error) {
	its := services.From(ctx)
	drawn, err := its.Charts.Card(ctx, card, chart.Look{
		Width: chartWide, Height: chartHigh, Locale: locale, Dress: dress.charts, Style: style,
	})
	if err != nil {
		return nil, err
	}
	var pieces []piece
	if err := json.Unmarshal(drawn.Pieces, &pieces); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(pieces, func(p piece) bool { return p.Kind == "image" }) {
		return nil, nil
	}
	var drawing bytes.Buffer
	err = its.Paper.Picture(ctx, paper.Board{
		Lang: locale[:2], About: []string{}, Scale: pictureWide / chartWide, Brand: dress.Brand,
		Sections: []paper.Section{{Place: paper.Place{Kind: paper.Card, Unit: drawn.Unit, Pieces: drawn.Pieces}}},
	}, &drawing)

	return drawing.Bytes(), err
}

// Filters are the ones in effect, each as "Region: South". When the code of the frontend cannot
// say them, their values are as they are.
func Filters(ctx context.Context, effect boards.Effect, locale string) []string {
	lines := []string{}
	if len(effect.Filters)+len(effect.Chosen) == 0 {
		return lines
	}
	words, err := say(ctx, chart.Asking{Locale: locale, Filters: effect.Filters, Values: effect.Values, Conditions: effect.Chosen})
	if err == nil {
		for _, filter := range words.Filters {
			lines = append(lines, filter.Label+": "+filter.Value)
		}

		return lines
	}
	for _, filter := range effect.Filters {
		if value := effect.Values[filter.Key]; value != nil && value != "" {
			lines = append(lines, fmt.Sprint(filter.Label, ": ", value))
		}
	}
	for _, chosen := range effect.Chosen {
		value := chosen.Value
		if value == nil {
			value = ""
		}
		lines = append(lines, strings.TrimSpace(fmt.Sprint(chosen.Label, ": ", strings.TrimPrefix(chosen.Op+" ", " "), value)))
	}

	return lines
}

// say asks for the words of the filters and of the texts.
func say(ctx context.Context, asking chart.Asking) (*chart.Words, error) {
	painter := services.From(ctx).Charts
	if painter == nil {
		return nil, NoPDF()
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	asking.Today, asking.Formats = today.Format(time.DateOnly), tenant.Organization(ctx).Formats()

	return painter.Words(ctx, asking)
}
