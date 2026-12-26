package connector

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"strconv"

	"app/engine/failure"
	"app/engine/intake"
)

// file reads a spreadsheet that is at an address, as CSV or as a workbook.
type file struct{}

func (file) Spec() *Spec {
	return &Spec{
		Name: "file", Title: "CSV, XLSX, ODS, XLS", Category: Files, Docs: "https://www.rfc-editor.org/rfc/rfc4180",
		Auth: Auth{Fields: atAnAddress()}, Hours: 1,
	}
}

// atAnAddress are the fields of an API with a key, and the ones of a server of files.
func atAnAddress() []Field {
	fields := keyed()
	for i := range fields {
		switch fields[i].Name {
		case "url":
			fields[i].Schemes = fileAddresses
		case "auth":
			fields[i].Choices = append(fields[i].Choices, SSHKey)
		}
	}

	return append(fields, Field{Name: "privateKey", Secret: true, Long: true}, Field{Name: HostKey})
}

func (file) Check(ctx context.Context, s *Session) (*Identity, error) {
	address, err := url.Parse(s.Fields["url"])
	if err != nil {
		return nil, fail(Refused, "address")
	}
	file, err := s.fetch(ctx, mark{})
	if err != nil {
		return nil, err
	}
	defer file.done()
	if _, err := s.book(ctx, file); err != nil {
		return nil, err
	}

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

// book reads what came to the disk.
func (s *Session) book(ctx context.Context, file *fetched) (*intake.Book, error) {
	about, err := file.Stat()
	if err != nil {
		return nil, err
	}
	start := make([]byte, min(about.Size(), 512))
	if _, err := file.ReadAt(start, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	format := intake.CSV
	switch {
	case bytes.HasPrefix(start, []byte("PK\x03\x04")):
		format = intake.XLSX
		// The first thing inside of an ODS is its type, and it is not compressed.
		if bytes.Contains(start, []byte("application/vnd.oasis.opendocument.spreadsheet")) {
			format = intake.ODS
		}
	case bytes.HasPrefix(start, []byte("\xd0\xcf\x11\xe0")):
		format = intake.XLS
	case isPage(start):
		return nil, fail(Unexpected, "page") // most likely the one that asks for a password
	}
	book, err := intake.Open(ctx, file, about.Size(), format, s.Limits)

	return book, sheetFailure(err)
}

func isPage(start []byte) bool {
	start = bytes.ToLower(bytes.TrimLeft(start, "\ufeff \t\r\n"))

	return bytes.HasPrefix(start, []byte("<!doctype html")) || bytes.HasPrefix(start, []byte("<html"))
}

// sheetFailure keeps the reason that the reader of spreadsheets gives.
func sheetFailure(err error) error {
	refused, ok := errors.AsType[*failure.Error](err)
	if !ok {
		return err // or none
	}
	why, _ := refused.Details.Get("reason")
	code := Unexpected
	if text := plain(why); text == "too_many_rows" || text == "too_many_columns" || text == "archive_too_large" {
		code = TooLarge
	}

	return fail(code, plain(why))
}

// lines gives the rows of a sheet as they are written, after what is known of all of them.
func lines(ctx context.Context, book *intake.Book, sheet string, begin func(*intake.Review) error, row func([]any) error) error {
	review, err := book.Review(ctx, sheet, nil)
	if err != nil {
		return sheetFailure(err)
	}
	if err := begin(review); err != nil {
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
	file, err := s.fetch(ctx, mark{})
	if err != nil {
		return nil, err
	}
	defer file.done()
	book, err := s.book(ctx, file)
	if err != nil {
		return nil, err
	}
	grid := &grid{}
	if err := lines(ctx, book, plain(options["sheet"]), func(r *intake.Review) error { return grid.title(r.Headers) }, grid.see); err != nil {
		return nil, err
	}
	preview := grid.preview()
	preview.Places = book.Sheets()

	return preview, nil
}

// Read gives nothing when the file is the one of the last time. It fails when it lost a column or
// all of its rows, for somebody to look before what there is goes away.
func (file) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	last := markOf(r.Version)
	file, err := s.fetch(ctx, last)
	if err != nil {
		return nil, err
	}
	if file.File != nil {
		defer file.done()
	}
	if file.same {
		return &Next{Same: true, Version: file.String()}, nil
	}
	book, err := s.book(ctx, file)
	if err != nil {
		return nil, err
	}
	placed := &placed{mapper: Mapper{Columns: r.Columns, Zone: r.Account.Zone()}, row: row}
	begin := func(review *intake.Review) error {
		if err := placed.title(review.Headers); err != nil {
			return err
		}
		if gone := placed.gone(); len(gone) > 0 {
			return fail(Columns, gone[0])
		}
		if review.Rows == 0 && last.Sum != "" {
			return fail(Unexpected, "empty")
		}

		return nil
	}
	if err := lines(ctx, book, r.Account.Option("sheet"), begin, placed.put); err != nil {
		return nil, err
	}
	next := placed.next(r.Account)
	next.Version = file.String()

	return next, nil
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

// gone are the columns that were chosen, and that the sheet does not have.
func (p *placed) gone() []string {
	var names []string
	for _, column := range p.mapper.Columns {
		if _, ok := p.at[column.From]; !ok {
			names = append(names, column.Name)
		}
	}

	return names
}

func (p *placed) next(account *Account) *Next {
	next := &Next{Missing: p.gone()}
	mapper := Mapper{seen: map[string]bool{}}
	for _, title := range p.titles {
		mapper.seen[title] = true
	}
	next.New = mapper.New(known(account))

	return next
}
