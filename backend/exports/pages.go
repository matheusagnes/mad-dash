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
	seen   []line
	lines  chan paper.Line
	done   chan error
	still  func() error // whether somebody wants it, while the pages are joined
}

// line is one of the table, with the numbers as they are.
type line struct {
	kind   paper.Kind
	level  int
	cells  []sheet.Cell
	starts bool // a page
}

func (l line) written(reader *locale.Locale) paper.Line {
	written := paper.Line{Kind: l.kind, Level: l.level, Break: l.starts, Cells: make([]string, len(l.cells))}
	for i, cell := range l.cells {
		written.Cells[i] = cell.Read(reader)
	}

	return written
}

type words struct{ page, cut, totalOf, empty, filters, noTotal string }

// The rest of what is on a page comes from the table.
var said = map[string]words{
	"pt-BR": {"Página {page} de {pages}", "A tabela tem mais linhas do que cabe neste arquivo.", "Total de ", "(vazio)", "Filtros: ",
		"Os totais em branco não são a soma das linhas, e não dá para calculá-los desta tabela."},
	"es": {"Página {page} de {pages}", "La tabla tiene más filas de las que caben en este archivo.", "Total de ", "(vacío)", "Filtros: ",
		"Los totales en blanco no son la suma de las filas, y no se pueden calcular en esta tabla."},
	"fr": {"Page {page} sur {pages}", "Le tableau a plus de lignes que ce fichier ne peut en contenir.", "Total de ", "(vide)", "Filtres : ",
		"Les totaux vides ne sont pas la somme des lignes, et ne peuvent pas être calculés à partir de ce tableau."},
	"en": {"Page {page} of {pages}", "The table has more rows than this file can have.", "Total of ", "(empty)", "Filters: ",
		"The totals that are blank are not the sum of the rows, and cannot be worked out for this table."},
}

func (m *making) pages(ctx context.Context) (*pages, error) {
	press := services.From(ctx).Paper
	if press == nil {
		return nil, noPDF() // the worker may be another container
	}
	language := language(ctx, m.export)
	p := &pages{press: press, to: m.size, reader: m.reader, words: said[language], still: func() error { return m.tell(ctx) }}
	if p.reader == nil {
		p.reader = new(tenant.Reader(ctx, language))
	}
	p.ctx, p.stop = context.WithCancel(ctx)
	p.table = paper.Table{Title: m.export.Title, Note: now(ctx, p.reader), About: m.about(p.words), Lang: language[:2], Page: p.words.page}

	return p, nil
}

// language is the one of who asked, or else the one of the organization.
func language(ctx context.Context, export *models.Export) string {
	for _, locale := range []*string{export.Locale, tenant.Organization(ctx).Locale()} {
		if locale != nil {
			return *locale
		}
	}

	return "en"
}

// now is the hour of the file, on the clocks of the organization.
func now(ctx context.Context, reader *locale.Locale) string {
	at := date.Now(ctx)
	if zone, err := tenant.Organization(ctx).Clock(); err == nil {
		at = at.In(zone)
	}

	return reader.Moment(at)
}

func (p *pages) Header(names []string) error {
	p.table.Columns = make([]paper.Column, len(names))
	for i, name := range names {
		p.table.Columns[i].Title = name
	}

	return nil
}

func (p *pages) Row(cells []sheet.Cell) error { return p.add(line{kind: paper.Row, cells: cells}) }

func (p *pages) add(one line) error {
	if p.lines != nil {
		return p.send(one)
	}
	if p.seen = append(p.seen, one); len(p.seen) < first {
		return nil
	}

	return p.begin()
}

// sided puts the numbers on the right.
func sided(columns []paper.Column, seen []line) {
	for _, one := range seen {
		if one.kind != paper.Row {
			continue
		}
		for i := range columns {
			switch one.cells[i].Value.(type) {
			case int64, float64:
				columns[i].Right = true
			}
		}
	}
}

func (p *pages) begin() error {
	sided(p.table.Columns, p.seen)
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
	for _, one := range p.seen {
		if err := p.send(one); err != nil {
			return err
		}
	}
	p.seen = nil

	return nil
}

// send may find that the pages ended, and then Close tells why.
func (p *pages) send(one line) error {
	select {
	case p.lines <- one.written(p.reader):
		return nil
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

// note is a text as wide as the table.
func (p *pages) note(text string) error {
	return p.add(line{kind: paper.Note, cells: []sheet.Cell{{Value: text}}})
}

// totals is the writer of the last line.
type totals struct{ *pages }

func (t totals) Row(cells []sheet.Cell) error { return t.add(line{kind: paper.Total, cells: cells}) }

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
