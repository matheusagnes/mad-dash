package connector

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"app/engine/failure"
	"app/engine/intake"
)

// file reads a spreadsheet that is at an address, as CSV or as a workbook.
type file struct{}

func (file) Spec() *Spec {
	return &Spec{
		Name: "file", Title: "CSV, XLSX", Category: Files, Docs: "https://www.rfc-editor.org/rfc/rfc4180",
		Auth: Auth{Fields: keyed()}, Hours: 1,
	}
}

func (file) Check(ctx context.Context, s *Session) (*Identity, error) {
	address, err := url.Parse(s.Fields["url"])
	if err != nil {
		return nil, fail(Refused, "address")
	}
	_, done, err := s.book(ctx)
	if err != nil {
		return nil, err
	}
	done()

	return &Identity{Name: address.Hostname()}, nil
}

func (file) Accounts(context.Context, *Session) ([]Account, error) { return nil, nil }

func (file) Tables(account *Account) ([]Table, error) {
	columns, err := columnsOf(account.Options)
	if err != nil {
		return nil, err
	}

	return []Table{{Name: account.Option("table"), Mode: Whole, Columns: columns}}, nil
}

// book brings the file to the disk. Whoever gets it calls done.
func (s *Session) book(ctx context.Context) (book *intake.Book, done func(), err error) {
	response, err := s.open(ctx, &Call{URL: s.Fields["url"], Sign: signed(s), Header: http.Header{"Accept": {"*/*"}}})
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	if err := judge(&Answer{Status: response.StatusCode, Header: response.Header}); err != nil {
		return nil, nil, err
	}
	temporary, err := os.CreateTemp("", "sheet-*")
	if err != nil {
		return nil, nil, err
	}
	done = func() {
		temporary.Close()
		os.Remove(temporary.Name())
	}
	size, err := io.Copy(temporary, io.LimitReader(response.Body, s.FileBytes+1))
	switch {
	case err != nil:
		done()

		return nil, nil, unreachable(ctx, err)
	case size > s.FileBytes:
		done()

		return nil, nil, fail(TooLarge, "")
	}
	start := make([]byte, min(size, 512))
	if _, err := temporary.ReadAt(start, 0); err != nil && !errors.Is(err, io.EOF) {
		done()

		return nil, nil, err
	}
	format := intake.CSV
	switch {
	case bytes.HasPrefix(start, []byte("PK\x03\x04")):
		format = intake.XLSX
	case isPage(start):
		done()

		return nil, nil, fail(Unexpected, "page") // most likely the one that asks for a password
	}
	book, err = intake.Open(ctx, temporary, size, format, s.Limits)
	if err != nil {
		done()

		return nil, nil, sheetFailure(err)
	}

	return book, done, nil
}

func isPage(start []byte) bool {
	start = bytes.ToLower(bytes.TrimLeft(start, "\ufeff \t\r\n"))

	return bytes.HasPrefix(start, []byte("<!doctype html")) || bytes.HasPrefix(start, []byte("<html"))
}

// sheetFailure keeps the reason that the reader of spreadsheets gives.
func sheetFailure(err error) error {
	refused, ok := errors.AsType[*failure.Error](err)
	if !ok {
		return err
	}
	why, _ := refused.Details.Get("reason")
	code := Unexpected
	if text := plain(why); text == "too_many_rows" || text == "too_many_columns" || text == "archive_too_large" {
		code = TooLarge
	}

	return fail(code, plain(why))
}

// lines gives the rows of a sheet as they are written, after the titles.
func lines(ctx context.Context, book *intake.Book, sheet string, titles func([]string) error, row func([]any) error) error {
	review, err := book.Review(ctx, sheet, nil)
	if err != nil {
		return sheetFailure(err)
	}
	if err := titles(review.Headers); err != nil {
		return err
	}
	for i := range review.Types {
		review.Types[i] = intake.Text
	}
	for cells, err := range review.Cells(ctx) {
		if err != nil {
			return sheetFailure(err)
		}
		if err := row(cells); err != nil {
			return err
		}
	}

	return nil
}

func (file) Explore(ctx context.Context, s *Session, options map[string]any) (*Preview, error) {
	book, done, err := s.book(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	grid := &grid{}
	if err := lines(ctx, book, plain(options["sheet"]), grid.title, grid.see); err != nil {
		return nil, err
	}
	preview := grid.preview()
	preview.Places = book.Sheets()

	return preview, nil
}

func (file) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	book, done, err := s.book(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	placed := &placed{mapper: Mapper{Columns: r.Columns, Zone: r.Account.Zone()}, row: row}
	if err := lines(ctx, book, r.Account.Option("sheet"), placed.title, placed.put); err != nil {
		return nil, err
	}

	return placed.next(r.Account), nil
}

// titled gives each column of a sheet a title of its own, for the ones that repeat or have none.
func titled(titles []string) []string {
	used, given := map[string]bool{}, make([]string, len(titles))
	for i, title := range titles {
		if title == "" {
			title = "#" + strconv.Itoa(i+1)
		}
		name := title
		for again := 2; used[name]; again++ {
			name = title + " (" + strconv.Itoa(again) + ")"
		}
		used[name], given[i] = true, name
	}

	return given
}

// grid looks at a sheet to say what is in it.
type grid struct {
	titles  []string
	guesses []guess
	rows    [][]string
}

func (g *grid) title(titles []string) error {
	g.titles, g.guesses = titled(titles), make([]guess, len(titles))

	return nil
}

func (g *grid) see(cells []any) error {
	shown := make([]string, len(g.titles))
	for i := range g.titles {
		if i < len(cells) {
			g.guesses[i].see(cells[i])
			shown[i] = plain(cells[i])
		}
	}
	if len(g.rows) < sampled {
		g.rows = append(g.rows, shown)
	}

	return nil
}

func (g *grid) preview() *Preview {
	preview := &Preview{Places: []string{}, Columns: make([]Column, len(g.titles)), Rows: g.rows, Key: []string{}}
	if preview.Rows == nil {
		preview.Rows = [][]string{}
	}
	for i, name := range names(g.titles) {
		preview.Columns[i] = g.guesses[i].column(name, g.titles[i], g.titles[i])
	}

	return preview
}

// placed puts the cells of a sheet in the columns that were chosen, by their titles: somebody
// may move them around, or put another one in the middle.
type placed struct {
	mapper Mapper
	at     map[string]int
	titles []string
	row    func([]any) error
}

func (p *placed) title(titles []string) error {
	p.titles, p.at = titled(titles), map[string]int{}
	for i, title := range p.titles {
		p.at[title] = i
	}
	for _, column := range p.mapper.Columns {
		if _, ok := p.at[column.From]; ok {
			return nil
		}
	}

	return fail(Unexpected, "columns") // another sheet, most likely
}

func (p *placed) put(cells []any) error {
	row, err := p.mapper.cells(func(column Column) any {
		if i, ok := p.at[column.From]; ok && i < len(cells) {
			return cells[i]
		}

		return nil
	})
	if err != nil {
		return err
	}

	return p.row(row)
}

func (p *placed) next(account *Account) *Next {
	next := &Next{}
	for _, column := range p.mapper.Columns {
		if _, ok := p.at[column.From]; !ok {
			next.Missing = append(next.Missing, column.Name)
		}
	}
	mapper := Mapper{seen: map[string]bool{}}
	for _, title := range p.titles {
		mapper.seen[title] = true
	}
	next.New = mapper.New(known(account))

	return next
}
