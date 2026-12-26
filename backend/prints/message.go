package prints

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"time"

	"app/boards"
	"app/engine/block"
	"app/engine/chart"
	"app/engine/dashboard"
	"app/engine/paper"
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
func Chart(ctx context.Context, drawing *boards.Drawing, style *dashboard.CardStyle, locale string) ([]byte, error) {
	return picture(ctx, drawing.Block, style, locale)
}

// Sent draws a block that was already written for who asked for it.
func Sent(ctx context.Context, written jsontext.Value, locale string) ([]byte, error) {
	if its := services.From(ctx); its.Charts == nil || its.Paper == nil {
		return nil, nil
	}

	return picture(ctx, Written(written), nil, locale)
}

// Written is a block as it was sent to somebody, to draw it again.
func Written(text jsontext.Value) block.Block { return sent{text: text} }

type sent struct {
	block.Header
	text jsontext.Value
}

func (s sent) MarshalJSONTo(to *jsontext.Encoder) error { return to.WriteValue(s.text) }

func picture(ctx context.Context, card block.Block, style *dashboard.CardStyle, locale string) ([]byte, error) {
	its := services.From(ctx)
	drawn, err := its.Charts.Card(ctx, card, chart.Look{
		Width: chartWide, Height: chartHigh, Locale: locale, Palette: tenant.Organization(ctx).Palette(), Style: style,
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
		Lang: locale[:2], About: []string{}, Scale: pictureWide / chartWide,
		Sections: []paper.Section{{Place: paper.Place{Kind: paper.Card, Unit: drawn.Unit, Pieces: drawn.Pieces}}},
	}, &drawing)

	return drawing.Bytes(), err
}

// Filters are the ones in effect, each as "Region: South". When the code of the frontend cannot
// say them, only the ones that were sent are there, with their values as they are.
func Filters(ctx context.Context, document *boards.Document, values map[string]any, locale string) []string {
	lines := []string{}
	if len(document.Filters) == 0 {
		return lines
	}
	words, err := say(ctx, document.Filters, values, locale, nil)
	if err != nil {
		for _, filter := range document.Filters {
			if value, _ := values[filter.Key].(string); value != "" {
				lines = append(lines, filter.Label+": "+value)
			}
		}

		return lines
	}
	for _, filter := range words.Filters {
		lines = append(lines, filter.Label+": "+filter.Value)
	}

	return lines
}

// say asks for the words of the filters and of the texts.
func say(ctx context.Context, filters any, values map[string]any, locale string, texts []chart.Text) (*chart.Words, error) {
	painter := services.From(ctx).Charts
	if painter == nil {
		return nil, NoPDF()
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}

	return painter.Words(ctx, chart.Asking{
		Locale: locale, Today: today.Format(time.DateOnly), Filters: filters, Values: values, Texts: texts,
	})
}
