package exports

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"

	"go.laravel.com/db"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/dashboard"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prints"
	"app/services"
	"app/timelines"
)

// seen is a dashboard as its owner sees it now.
type seen struct {
	*prints.Board
	request boards.Request
	// mayNot refuses a card that the owner may not see.
	mayNot func(card *boards.Card) error
}

// card is one of the dashboard, or the reason why the owner does not see it.
func (s *seen) card(ctx context.Context, ulid string) (*boards.Card, error) {
	card, err := s.Document.Card(ctx, ulid)
	if err != nil {
		return nil, err
	}

	return card, s.mayNot(card)
}

// cards are the ones that the owner sees, and the ones that lend them a number.
func (s *seen) cards(ctx context.Context) ([]*boards.Card, error) {
	var cards []*boards.Card
	for _, ulid := range s.Document.Layout.Widgets() {
		card, err := s.card(ctx, ulid)
		if _, refused := errors.AsType[*api.Error](err); refused || db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		lenders, err := card.Lenders(ctx, &s.request)
		if err != nil {
			return nil, err
		}
		cards = append(append(cards, card), lenders...)
	}

	return cards, nil
}

// tellVisitor says each filter as the page of the visitor does. One that they cannot change has
// the value that it is fixed to, and not what they sent.
func (s *seen) tellVisitor(access dashboard.Access) error {
	reached, err := s.Document.Reached()
	if err != nil {
		return err
	}
	shown, err := s.Document.Shown(reached, access)
	if err != nil {
		return err
	}
	s.Filters, s.Values = shown, maps.Clone(s.Values)
	for _, filter := range shown {
		if filter.Locked {
			delete(s.Values, filter.Key)
		}
	}

	return nil
}

// open reads a dashboard as the owner does, with the rows that a file of the format has room for.
func (o Owner) open(ctx context.Context, ulid string, data input.Data, format sheet.Format) (*seen, error) {
	request := boards.Request{Origin: "export"}
	if err := request.Read(data); err != nil {
		return nil, err
	}
	request.Table = nil // each table has its own
	if format == sheet.PDF {
		request.Table = prints.Reading()
	}
	sorts, err := boards.ParseSorts(data)
	if err != nil {
		return nil, err
	}
	board := &seen{Board: &prints.Board{Values: request.Sent.Filters, Sorts: sorts}}
	if o.isVisitor() {
		board.Document, err = visited(ctx, ulid)
		if err != nil {
			return nil, err
		}
		visit := outside.Of(ctx)
		board.Theme, board.Embedded = visit.ThemeID, visit.Channel == models.EmbedChannel
		request.Access, board.mayNot = visit.Access(board.Document), func(*boards.Card) error { return nil }
		if err := board.tellVisitor(request.Access); err != nil {
			return nil, err
		}
	} else {
		may, err := permissions.Of(ctx)
		if err != nil {
			return nil, err
		}
		found, err := content.Find[models.Dashboard](ctx, may, ulid)
		if err != nil {
			return nil, err
		}
		if board.Document, err = boards.Open(ctx, may, found, data.String("mode") == "draft"); err != nil {
			return nil, err
		}
		board.Filters = board.Document.Filters
		board.Studio, request.Access = services.From(ctx).Settings.StudioURL, boards.AccessOf(may, board.Document)
		if may.External() {
			if err := board.tellVisitor(request.Access); err != nil {
				return nil, err
			}
		}
		board.mayNot = func(card *boards.Card) error {
			if card.Seen(may) {
				return nil
			}

			return boards.NotSeen()
		}
	}
	document := board.Document
	board.Name = document.Dashboard.Name
	if !document.IsDraft() {
		board.Name = document.Published().Name
	}
	request.Board, request.Dashboard = document.Board, document.Dashboard
	board.request = request
	board.Card = func(ctx context.Context, ulid string, sort *boards.Sorted) (string, *boards.Drawing, error) {
		card, err := board.card(ctx, ulid)
		if err != nil {
			return "", nil, err
		}
		request := request
		if sort != nil {
			reading := boards.Reading{Page: 1, Size: math.MaxInt32} // as many as there may be
			if request.Table != nil {
				reading = *request.Table
			}
			reading.Sort, request.Table = sort, &reading
		}
		drawing, err := card.Draw(ctx, &request)
		if err != nil {
			return card.Name, nil, err
		}
		drawing.Block, err = timelines.Annotate(ctx, drawing.Block, document.Dashboard, card.DatasetID())

		return card.Name, drawing, err
	}

	return board, nil
}

// visited is the dashboard of a visitor. Whatever is wrong with it, it does not exist.
func visited(ctx context.Context, ulid string) (*boards.Document, error) {
	visit := outside.Of(ctx)
	if visit.Dashboard.ULID != ulid {
		return nil, api.NotFound()
	}
	document, err := visit.Open(ctx)
	if _, refused := errors.AsType[*api.Error](err); refused {
		return nil, api.NotFound()
	}

	return document, err
}

// fillBoard gives what to write in the row when the file is ready.
func fillBoard(ctx context.Context, owner Owner, export *models.Export, path string) (db.Values, error) {
	data, err := asked(export)
	if err != nil {
		return nil, err
	}
	board, err := owner.open(ctx, *export.DashboardULID, data, sheet.Format(export.Format))
	if err != nil {
		return nil, err
	}
	if err := owner.mustDownload(ctx); err != nil {
		return nil, err
	}
	cards, err := board.cards(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := scopeOf(ctx, board.Document.Dashboard, cards)
	if err != nil {
		return nil, err
	}
	board.Locale = *export.Locale
	file, err := create(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	size := &counted{to: file}
	write := prints.Write
	if export.Format == string(sheet.XLSX) {
		write = prints.Workbook
	}
	made, err := write(ctx, board.Board, size, func(done, total int) error {
		return tell(ctx, export, db.Values{"status": models.ExportRunning, "row_count": done, "total": total})
	})
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, fmt.Errorf("a dashboard in %s: %w", export.Format, err)
	}

	return ready(ctx, export, db.Values{"scope": scope, "row_count": made.Cards, "truncated": made.Cut, "bytes": size.bytes.Load()}), nil
}
