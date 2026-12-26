package exports

import (
	"cmp"
	"context"
	"errors"
	"io"
	"strings"

	"go.laravel.com/db"

	"app/appearance"
	"app/boards"
	"app/customers"
	"app/engine/font"
	"app/engine/locale"
	"app/engine/look"
	"app/engine/outline"
	"app/engine/paper"
	"app/engine/sheet"
	"app/engine/widget"
	"app/models"
	"app/services"
	"app/tenant"
)

// layout is what every kind of file says of a report in the same words.
type layout struct {
	boards.Paged
	report widget.Report
	words  words
	fill   *strings.Replacer
	title  string
	note   string
	about  string // the filters in effect
	logo   *models.Attachment
	font   *font.Font
	lang   string
	reader *locale.Locale
}

// layoutOf takes the brand of whose the dashboard is, or the card when it is read by itself.
func layoutOf(ctx context.Context, card *boards.Card, from *models.Dashboard, title, language string) (*layout, error) {
	l := &layout{words: said[language], lang: language[:2], title: title, reader: new(tenant.Reader(ctx, language))}
	if report := card.Spec.Display.Report; report != nil {
		l.report = *report
	}
	l.note = now(ctx, l.reader)
	l.fill = strings.NewReplacer("{title}", l.title, "{date}", l.note, "{organization}", tenant.Organization(ctx).Name)
	collection := card.Widget.CollectionID
	if from != nil {
		collection = from.CollectionID
	}
	customer, err := customers.Of(ctx, collection)
	if err != nil {
		return nil, err
	}
	brand := appearance.Brand(ctx, customer)
	if l.font, err = appearance.Font(ctx, brand); err != nil || l.report.Letterhead == "" {
		return l, err
	}
	shared, err := tenant.Query[models.Letterhead](ctx).WhereEq("ulid", l.report.Letterhead).With("logo").First(ctx)
	if db.IsNotFound(err) {
		return l, nil // it was deleted, and the pages are as they were without one
	}
	if err != nil {
		return nil, err
	}
	known := shared.Summary()
	l.report.Header, l.report.Footer = cmp.Or(l.report.Header, known.Header), cmp.Or(l.report.Footer, known.Footer)
	if l.logo = shared.Logo; l.logo == nil {
		l.logo, err = appearance.Logo(ctx, brand)
	}

	return l, err
}

// name is what a line is called.
func (l *layout) name(of outline.Line) string {
	name := cmp.Or(of.Name.Said(l.reader), l.words.empty)
	switch of.Kind {
	case outline.Group:
		return l.Levels[of.Level] + ": " + name
	case outline.Total:
		return l.words.totalOf + name
	case outline.Grand:
		return "Total"
	}

	return ""
}

// line is one for the files with only cells.
func (l *layout) line(of outline.Line) line {
	written := line{kind: paper.Row, level: of.Level, cells: of.Cells, starts: of.Break}
	switch of.Kind {
	case outline.Group:
		written.kind, written.cells = paper.Group, []sheet.Cell{{Value: l.name(of)}}
	case outline.Total, outline.Grand:
		written.kind = paper.Total
		written.cells[l.Lead] = sheet.Cell{Value: l.name(of)}
	}

	return written
}

func (l *layout) band(band *widget.ReportBand) *paper.Band {
	if band == nil {
		return nil
	}

	return &paper.Band{Left: l.fill.Replace(band.Left), Center: l.fill.Replace(band.Center), Right: l.fill.Replace(band.Right)}
}

// paper is the table for the pages, but for which columns have numbers.
func (l *layout) paper() paper.Table {
	report := &l.report
	table := paper.Table{
		Title: l.title, Note: l.note, About: l.about, Lang: l.lang, Page: l.words.page, Columns: make([]paper.Column, len(l.Headers)),
		Look: paper.Look{
			Paper: papers[report.Paper], Landscape: report.Landscape, Size: report.Size, Accent: report.Accent, Stripes: report.Stripes,
			Font: l.font, Header: l.band(report.Header), Footer: l.band(report.Footer),
		},
	}
	if l.logo != nil {
		table.Look.Logo = l.logo.Content
	}
	for i, header := range l.Headers {
		table.Columns[i].Title = header
	}
	if cover := report.Cover; cover != nil {
		table.Look.Cover = &paper.Cover{
			Title: cmp.Or(l.fill.Replace(cover.Title), l.title), Subtitle: l.fill.Replace(cover.Subtitle), Text: l.fill.Replace(cover.Text),
		}
	}

	return table
}

// papers are the names of Typst.
var papers = map[widget.Paper]string{"letter": "us-letter", "legal": "us-legal", "a3": "a3"}

// html is the same for a page of the browser, which has no number.
func (l *layout) html() outline.Look {
	table := l.paper()
	page := outline.Look{
		Title: l.title, Note: l.note, About: l.about, Lang: l.lang, Accent: table.Look.Accent, Ink: look.InkOver(table.Look.Accent), Stripes: table.Look.Stripes,
	}
	if l.logo != nil {
		page.Logo = l.logo.DataURI()
	}
	texts := func(band *paper.Band) []string {
		if band == nil {
			return nil
		}
		var some []string
		for _, text := range []string{band.Left, band.Center, band.Right} {
			if strings.Contains(text, "{page") {
				text = ""
			}
			some = append(some, text)
		}

		return some
	}
	page.Header, page.Footer = texts(table.Look.Header), texts(table.Look.Footer)
	if cover := table.Look.Cover; cover != nil {
		page.Cover = []string{cover.Title, cover.Subtitle, cover.Text}
	}

	return page
}

// bound is a kind of file with a report.
type bound interface {
	begin() error
	line(outline.Line) error
	note(text string) error // after the lines
	close() error
}

func (m *making) report(ctx context.Context) (more bool, err error) {
	layout, err := layoutOf(ctx, m.card, m.request.Dashboard, m.export.Title, language(ctx, m.export))
	if err != nil {
		return false, err
	}
	layout.about = m.about(layout.words)
	var to bound
	switch sheet.Format(m.export.Format) {
	case sheet.PDF:
		pages, err := m.pages(ctx)
		if err != nil {
			return false, err
		}
		defer pages.stop()
		to = &printed{layout, pages}
	case sheet.HTML:
		to = &browsed{layout: layout, to: m.size}
	default:
		to = &flat{layout, sheet.NewWriter(m.size, sheet.Format(m.export.Format), m.export.Title, layout.reader)}
	}
	blank := false
	steady := &steady[outline.Line]{cells: func(one outline.Line) []sheet.Cell { return one.Cells }, write: to.line}
	more, err = m.card.Report(ctx, m.request, m.most(ctx), layout.reader, func(paged boards.Paged) error {
		layout.Paged = paged

		return to.begin()
	}, func(lines []outline.Line) error {
		rows := 0
		for _, one := range lines {
			if one.Kind == outline.Row {
				rows++
			}
			blank = blank || one.Blank
			if err := steady.add(one); err != nil {
				return err
			}
		}

		return m.wrote(ctx, rows)
	})
	if errors.Is(err, errFull) {
		more, err = true, nil
	}
	if err == nil {
		err = steady.flush()
	}
	if err == nil && blank {
		err = to.note(layout.words.noTotal)
	}
	if err == nil && more {
		err = to.note(layout.words.cut)
	}
	if pages, isPDF := to.(*printed); isPDF && err != nil {
		pages.stop()
	}

	return more, errors.Join(err, to.close())
}

type printed struct {
	*layout
	*pages
}

func (p *printed) begin() error {
	p.table = p.paper()

	return nil
}

func (p *printed) line(one outline.Line) error { return p.add(p.layout.line(one)) }
func (p *printed) note(text string) error      { return p.pages.note(text) }
func (p *printed) close() error                { return p.pages.Close() }

// book is a workbook, where a text may be a row. The rows of a CSV are only the ones of the table.
type book interface {
	Strong(cells []sheet.Cell) error
	Text(text string) error
}

func bookOf(to sheet.Writer) book {
	found, _ := to.(book)

	return found
}

// flat is for CSV and Excel, where the names of the groups and of the totals are rows too.
type flat struct {
	*layout
	to sheet.Writer
}

func (f *flat) begin() error {
	if f.about != "" {
		if err := f.note(f.about); err != nil {
			return err
		}
	}

	return f.to.Header(f.Headers)
}

func (f *flat) line(one outline.Line) error {
	written := f.layout.line(one)
	if book := bookOf(f.to); book != nil && written.kind != paper.Row {
		return book.Strong(written.cells)
	}
	cells := written.cells
	if short := len(f.Headers) - len(cells); short > 0 {
		cells = append(cells, make([]sheet.Cell, short)...) // every line of a CSV has all the columns
	}

	return f.to.Row(cells)
}

func (f *flat) note(text string) error {
	if book := bookOf(f.to); book != nil {
		return book.Text(text)
	}

	return nil
}

func (f *flat) close() error { return f.to.Close() }

// browsed waits for the first rows, which say what columns have numbers.
type browsed struct {
	*layout
	to   io.Writer
	seen []outline.Line
	page *outline.Page
}

func (b *browsed) begin() error { return nil }

func (b *browsed) line(one outline.Line) error {
	if b.page == nil {
		if b.seen = append(b.seen, one); len(b.seen) < first {
			return nil
		}

		return b.open()
	}

	return b.write(one)
}

func (b *browsed) open() error {
	columns, seen := make([]paper.Column, len(b.Headers)), make([]line, 0, len(b.seen))
	for _, one := range b.seen {
		if one.Kind == outline.Row {
			seen = append(seen, line{kind: paper.Row, cells: one.Cells})
		}
	}
	sided(columns, seen)
	right := make([]bool, len(columns))
	for i, column := range columns {
		right[i] = column.Right
	}
	b.page = outline.NewPage(b.to, b.html(), b.Headers, right, b.reader)
	for _, one := range b.seen {
		if err := b.write(one); err != nil {
			return err
		}
	}
	b.seen = nil

	return nil
}

func (b *browsed) write(one outline.Line) error {
	name := b.name(one)
	if one.Kind == outline.Total || one.Kind == outline.Grand {
		one.Cells[b.Lead] = sheet.Cell{Value: name}
	}

	return b.page.Line(one, name)
}

func (b *browsed) note(text string) error {
	if b.page == nil {
		if err := b.open(); err != nil {
			return err
		}
	}
	b.page.Note(text)

	return nil
}

func (b *browsed) close() error {
	if b.page == nil {
		if err := b.open(); err != nil {
			return err
		}
	}

	return b.page.Close(b.html().Footer)
}

// firstRows are enough to fill the largest page.
const firstRows = 150

// FirstPage draws the first page of a report that somebody is writing, as a PNG, and before it
// the cover if it has one.
func FirstPage(ctx context.Context, card *boards.Card, request *boards.Request, title, language string) ([][]byte, error) {
	press := services.From(ctx).Paper
	if press == nil {
		return nil, noPDF()
	}
	layout, err := layoutOf(ctx, card, request.Dashboard, title, language)
	if err != nil {
		return nil, err
	}
	var seen []line
	_, err = card.Report(ctx, request, firstRows, layout.reader, func(paged boards.Paged) error {
		layout.Paged = paged

		return nil
	}, func(lines []outline.Line) error {
		for _, one := range lines {
			seen = append(seen, layout.line(one))
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	table := layout.paper()
	sided(table.Columns, seen)
	var decimals sheet.Decimals
	for _, one := range seen {
		decimals.See(one.cells)
	}
	written := make([]paper.Line, len(seen))
	for i, one := range seen {
		decimals.Set(one.cells)
		written[i] = one.written(layout.reader)
	}

	return press.First(ctx, table, written)
}
