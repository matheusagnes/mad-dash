package exports

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/db"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/dashboard"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prints"
	"app/services"
	"app/timelines"
)

// open gives a dashboard as the owner sees it now.
func (o Owner) open(ctx context.Context, ulid string, data input.Data) (*prints.Board, error) {
	request := boards.Request{Origin: "export"}
	if err := request.Read(data); err != nil {
		return nil, err
	}
	request.Table = prints.Reading() // and not the order of one table
	board := &prints.Board{Sent: request.Sent}
	var mayNot func(card *boards.Card) error
	var err error
	if o.link != nil {
		board.Document, err = visited(ctx, ulid)
		if err != nil {
			return nil, err
		}
		request.Access, mayNot = outside.Of(ctx).Access(board.Document), func(*boards.Card) error { return nil }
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
		board.Studio, request.Access = services.From(ctx).Settings.StudioURL, dashboard.Access{Studio: true}
		mayNot = func(card *boards.Card) error {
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
	board.Card = func(ctx context.Context, ulid string) (string, *boards.Drawing, error) {
		card, err := document.Card(ctx, ulid)
		if err != nil {
			return "", nil, err
		}
		if err := mayNot(card); err != nil {
			return "", nil, err
		}
		drawing, err := card.Draw(ctx, new(request))
		if err != nil {
			return card.Name, nil, err
		}
		drawing.Block, err = timelines.Annotate(ctx, drawing.Block, document.Dashboard, card.DatasetID())

		return card.Name, drawing, err
	}

	return board, nil
}

// visited is the dashboard of a public link. Whatever is wrong with it, it does not exist.
func visited(ctx context.Context, ulid string) (*boards.Document, error) {
	visit := outside.Of(ctx)
	if visit.Dashboard.ULID != ulid {
		return nil, api.NotFound()
	}
	document, err := visit.Open(ctx)
	if _, refused := errors.AsType[*api.Error](err); refused {
		return nil, api.NotFound()
	}
	if err != nil {
		return nil, err
	}

	return document, boards.CloseLinks(ctx, nil, &document.Layout)
}

// fillBoard gives what to write in the row when the file is ready.
func fillBoard(ctx context.Context, owner Owner, export *models.Export, path string) (db.Values, error) {
	data, err := asked(export)
	if err != nil {
		return nil, err
	}
	board, err := owner.open(ctx, *export.DashboardULID, data)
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
	made, err := prints.Write(ctx, board, size, func(done, total int) error {
		return tell(ctx, export, db.Values{"status": models.ExportRunning, "row_count": done, "total": total})
	})
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, fmt.Errorf("a dashboard in PDF: %w", err)
	}

	return ready(ctx, export, db.Values{"row_count": made.Cards, "bytes": size.bytes.Load()}), nil
}
