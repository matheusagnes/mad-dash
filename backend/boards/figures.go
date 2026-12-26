package boards

import (
	"context"
	"errors"

	"golang.org/x/sync/errgroup"

	"app/api"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/locale"
)

// How much of an answer a text may tell: the series, and the points of each one.
const figureSeries, figurePoints = 6, 12

// Told are the numbers in the texts of a dashboard, for one reader: by the name that the texts
// call them, as "revenue.s1.total".
type Told struct {
	Figures insight.Figures `json:"figures"`
	// Failed has why there is no number, by the key of the question.
	Failed map[string]string `json:"failed"`
}

// FiguresOf are all the numbers that a text could tell of an answer.
func FiguresOf(drawing *Drawing, reader locale.Locale) []insight.Told {
	return insight.FiguresOf(drawing.Answer(), reader, figureSeries, figurePoints)
}

// Tell asks for the questions that the texts name, and gives the numbers that they tell. The rest
// of each answer stays here: it is not on the page. Draw decides who reads and with which filters.
func (d *Document) Tell(ctx context.Context, reader locale.Locale, draw func(ctx context.Context, ulid string) (*Drawing, error)) (*Told, error) {
	told := &Told{insight.Figures{}, map[string]string{}}
	cited := d.Layout.Cited()
	drawings, failed := make([]*Drawing, len(d.Layout.Figures)), make([]string, len(d.Layout.Figures))
	group, asking := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for i, figure := range d.Layout.Figures {
		group.Go(func() error {
			var err error
			drawings[i], err = draw(asking, figure.Widget)
			if refused, ok := errors.AsType[*api.Error](err); ok {
				failed[i], err = refused.Code, nil
			} else if refused, ok := errors.AsType[*failure.Error](err); ok {
				failed[i], err = refused.Code, nil
			}

			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	for i, figure := range d.Layout.Figures {
		if failed[i] != "" {
			told.Failed[figure.Key] = failed[i]

			continue
		}
		for _, series := range FiguresOf(drawings[i], reader) {
			for _, name := range cited[figure.Key] {
				if text, there := series.Figures[name]; there {
					told.Figures[figure.Key+"."+name] = text
				}
			}
		}
	}

	return told, nil
}
