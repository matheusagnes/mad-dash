package deliveries

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"app/boards"
	"app/engine/chart"
	"app/engine/dashboard"
	"app/engine/sheet"
	"app/models"
	"app/notify"
	"app/prints"
	"app/services"
	"app/tenant"
	"app/timelines"
)

const (
	// pdfTime is for how long the PDF of a message may be in the making. The message leaves
	// without it after that.
	pdfTime = 2 * time.Minute
	// chartBytes is how much the pictures of a message may weigh together. The charts after
	// that are tables.
	chartBytes = 4 << 20
)

// outcome is how a card was drawn.
type outcome struct {
	*boards.Drawing
	err error
}

// language is the one that a dashboard is drawn in.
func language(ctx context.Context) string {
	if locale := tenant.Organization(ctx).Locale(); locale != nil {
		return *locale
	}

	return "en"
}

// annotated is the drawing with the events that the owner sees over the chart.
func (a *allowance) annotated(ctx context.Context, card *boards.Card, drawing *boards.Drawing) (*boards.Drawing, error) {
	marked := *drawing
	var err error
	marked.Block, err = timelines.Annotate(a.as(ctx), drawing.Block, a.board.Dashboard, card.DatasetID())

	return &marked, err
}

// charts puts a picture in the widgets that are charts. One that cannot be made leaves the
// table in its place.
func (a *allowance) charts(ctx context.Context, rendered []notify.Rendered, drawn map[string]outcome) error {
	if prints.Missing(ctx) {
		return nil
	}
	slack := slices.ContainsFunc(a.channels, func(c models.NotificationChannel) bool { return c.Enabled && c.Type == string(notify.Slack) })
	left := chartBytes
	for i := range rendered {
		one := &rendered[i]
		if one.Failed {
			continue
		}
		at := slices.IndexFunc(a.cards, func(f frozen) bool { return f.ulid == one.ULID })
		picture, err := a.chart(ctx, a.cards[at].card, drawn[one.ULID].Drawing)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !errors.Is(err, chart.ErrTooLarge) {
			slog.WarnContext(ctx, "a chart of a subscription was not drawn", "dashboard", a.board.Dashboard.ULID, "widget", one.ULID, "error", explain(err))
		}
		if err != nil || picture == nil || len(picture) > left {
			continue
		}
		left -= len(picture)
		one.Chart = &notify.Picture{PNG: picture}
		if slack {
			if one.Chart.URL, err = share(ctx, picture); err != nil {
				slog.WarnContext(ctx, "a chart was not kept for Slack", "widget", one.ULID, "error", err)
			}
		}
	}

	return nil
}

func (a *allowance) chart(ctx context.Context, card *boards.Card, drawing *boards.Drawing) ([]byte, error) {
	marked, err := a.annotated(ctx, card, drawing)
	if err != nil {
		return nil, err
	}
	var style *dashboard.CardStyle
	for _, item := range a.board.Layout.Items {
		if item.Card != nil && item.Widget == card.Widget.ULID {
			style = item.Style
		}
	}

	return prints.Chart(ctx, marked, style, language(ctx), a.board.Dashboard)
}

// pdf has the whole dashboard, with what was already drawn for the message.
func (a *allowance) pdf(ctx context.Context, name string, drawn map[string]outcome, now time.Time) (sheet.File, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfTime)
	defer cancel()
	board := &prints.Board{
		Document: a.board, Name: name, Locale: language(ctx),
		Filters: a.board.Filters, Values: a.filters,
		Studio: services.From(ctx).Settings.StudioURL,
		Card: func(ctx context.Context, ulid string, _ *boards.Sorted) (string, *boards.Drawing, error) {
			card := a.cards[slices.IndexFunc(a.cards, func(f frozen) bool { return f.ulid == ulid })]
			if card.card == nil {
				return "", nil, card.err
			}
			one, isDrawn := drawn[ulid]
			if !isDrawn { // the message has no room for it
				one.Drawing, one.err = a.draw(ctx, card, nil)
			}
			if one.err != nil {
				return card.card.Name, nil, one.err
			}
			marked, err := a.annotated(ctx, card.card, one.Drawing)

			return card.card.Name, marked, err
		},
	}
	var content bytes.Buffer
	_, err := prints.Write(ctx, board, &content, func(int, int) error { return nil })

	return sheet.File{Name: sheet.Dated(name, now, sheet.PDF), Type: "application/pdf", Content: content.Bytes()}, err
}
