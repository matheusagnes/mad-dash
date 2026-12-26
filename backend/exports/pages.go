package exports

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"go.laravel.com/date"

	"app/api"
	"app/engine/locale"
	"app/engine/paper"
	"app/engine/sheet"
	"app/models"
	"app/services"
	"app/tenant"
)

// first is how many rows are seen before the pages begin, to know which columns are numbers.
const first = 200

// pages writes a table to print. The rows go to who draws the pages one by one, and wait
// while a part of them is drawn.
type pages struct {
	ctx    context.Context
	stop   context.CancelFunc
	press  *paper.Press
	to     io.Writer
	table  paper.Table
	reader *locale.Locale
	words  words
	seen   [][]sheet.Cell
	lines  chan paper.Line
	done   chan error
	still  func() error // whether somebody wants it, while the pages are joined
}

type words struct{ page, cut string }

// The rest of what is on a page comes from the table.
var said = map[string]words{
	"pt-BR": {"Página {page} de {pages}", "A tabela tem mais linhas do que cabe neste arquivo."},
	"es":    {"Página {page} de {pages}", "La tabla tiene más filas de las que caben en este archivo."},
	"en":    {"Page {page} of {pages}", "The table has more rows than this file can have."},
}

func newPages(ctx context.Context, to io.Writer, export *models.Export, reader *locale.Locale, still func() error) (*pages, error) {
	press := services.From(ctx).Paper
	if press == nil {
		return nil, noPDF() // the worker may be another container
	}
	language := "en"
	if export.Locale != nil {
		language = *export.Locale
	}
	if reader == nil {
		reader = new(locale.Of(language))
	}
	at := date.Now(ctx)
	if zone, err := tenant.Organization(ctx).Clock(); err == nil {
		at = at.In(zone)
	}
	p := &pages{press: press, to: to, reader: reader, words: said[language], still: still}
	p.ctx, p.stop = context.WithCancel(ctx)
	p.table = paper.Table{Title: export.Title, Note: reader.Moment(at), Lang: language[:2], Page: p.words.page}

	return p, nil
}

func (p *pages) Header(names []string) error {
	p.table.Columns = make([]paper.Column, len(names))
	for i, name := range names {
		p.table.Columns[i].Title = name
	}

	return nil
}

func (p *pages) Row(cells []sheet.Cell) error {
	if p.lines != nil {
		return p.send(paper.Row, cells)
	}
	if p.seen = append(p.seen, cells); len(p.seen) < first {
		return nil
	}

	return p.begin()
}

func (p *pages) begin() error {
	for i := range p.table.Columns {
		column := &p.table.Columns[i]
		for _, row := range p.seen {
			switch row[i].Value.(type) {
			case int64, float64:
				column.Right = true
			}
		}
	}
	p.lines, p.done = make(chan paper.Line), make(chan error, 1)
	go func() {
		_, err := p.press.Table(p.ctx, p.table, func(yield func(paper.Line, error) bool) {
			for {
				select {
				case line, more := <-p.lines:
					if !more || !yield(line, nil) {
						return
					}
				case <-p.ctx.Done():
					yield(paper.Line{}, p.ctx.Err())

					return
				}
			}
		}, p.to)
		p.done <- err
		p.stop()
	}()
	for _, row := range p.seen {
		if err := p.send(paper.Row, row); err != nil {
			return err
		}
	}
	p.seen = nil

	return nil
}

// last writes the line with the totals, or the one that says that there are more rows.
func (p *pages) last(kind paper.Kind, cells []sheet.Cell) error {
	if p.lines == nil {
		if err := p.begin(); err != nil {
			return err
		}
	}

	return p.send(kind, cells)
}

// send may find that the pages ended, and then Close tells why.
func (p *pages) send(kind paper.Kind, cells []sheet.Cell) error {
	line := paper.Line{Kind: kind, Cells: make([]string, len(cells))}
	for i, cell := range cells {
		line.Cells[i] = cell.Said(p.reader)
	}
	select {
	case p.lines <- line:
		return nil
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

// totals is the writer of the last line.
type totals struct{ *pages }

func (t totals) Row(cells []sheet.Cell) error { return t.last(paper.Total, cells) }

func (p *pages) Close() error {
	var failed error
	if p.lines == nil {
		failed = p.begin()
	}
	close(p.lines)
	defer p.stop()
	each := time.NewTicker(time.Second)
	defer each.Stop()
	for {
		select {
		case err := <-p.done:
			if errors.Is(err, paper.ErrTooLarge) || errors.Is(err, paper.ErrTooLong) {
				err = errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportTooLarge, "The table is too large for a PDF file."))
			}

			return errors.Join(failed, err)
		case <-each.C:
			if err := p.still(); err != nil {
				p.stop()
				<-p.done

				return err
			}
		}
	}
}
