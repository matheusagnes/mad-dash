package prints

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"

	"app/api"
	"app/engine/chart"
	"app/engine/failure"
	"app/engine/sheet"
	"app/tenant"
)

// Workbook writes the numbers of the dashboard in a spreadsheet, with a sheet for each card.
// The first one says the filters in effect. A card that cannot be read has the reason in its
// sheet, and without any there is no file.
func Workbook(ctx context.Context, b *Board, to io.Writer, tell func(done, total int) error) (*Result, error) {
	reader, words, result := tenant.Reader(ctx, b.Locale), said[b.Locale], &Result{}
	ulids := b.Document.Layout.Widgets()
	if err := tell(0, len(ulids)); err != nil {
		return nil, err
	}
	var firstErr error
	tables := []sheet.Table{}
	if filters := b.inEffect(ctx); len(filters) > 0 {
		about := sheet.Table{Name: words.effect}
		for _, filter := range filters {
			about.Rows = append(about.Rows, []sheet.Cell{{Value: filter}})
		}
		tables = append(tables, about)
	}
	for i, ulid := range ulids {
		name, drawing, err := b.Card(ctx, ulid, b.Sorts[ulid])
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			result.Failed++
			warning := words.failed
			refused, _ := errors.AsType[*api.Error](err)
			if refused != nil && refused.Code == api.AuthForbidden {
				name, warning = "", words.denied
			} else if _, expected := errors.AsType[*failure.Error](err); refused == nil && !expected {
				slog.WarnContext(ctx, "a card was not read for a workbook", "dashboard", b.Document.Dashboard.ULID, "widget", ulid, "error", err)
			}
			tables = append(tables, sheet.Table{Name: name, Headers: []string{warning}})
		} else if table, ok := sheet.Tabulate(drawing.Block, &reader); ok && (len(table.Rows) > 0 || !b.Document.Layout.HidesEmpty(ulid)) {
			table.Name = name
			tables = append(tables, table)
			result.Cut = result.Cut || drawing.Meta.Truncated || drawing.Meta.Table != nil && drawing.Meta.Table.More
		}
		if err := tell(i+1, len(ulids)); err != nil {
			return nil, err
		}
	}
	if result.Cards = len(ulids); result.Failed == result.Cards && firstErr != nil {
		return nil, firstErr
	}
	if len(tables) == 0 {
		tables = append(tables, sheet.Table{Name: b.Name})
	}
	_, err := to.Write(sheet.Workbook(tables))

	return result, err
}

// inEffect says each filter that has a value. When the code of the frontend cannot say them, their
// keys and values are as they are.
func (b *Board) inEffect(ctx context.Context) []string {
	if len(b.Document.Filters) == 0 {
		return nil
	}
	lines := []string{}
	if words, err := say(ctx, chart.Asking{Locale: b.Locale, Filters: b.Filters, Values: b.Values}); err == nil {
		for _, filter := range words.Filters {
			lines = append(lines, filter.Label+": "+filter.Value)
		}

		return lines
	}
	for _, key := range slices.Sorted(maps.Keys(b.Values)) {
		if value := b.Values[key]; value != nil && value != "" {
			lines = append(lines, fmt.Sprint(key, ": ", value))
		}
	}

	return lines
}
