// Package intake reads the spreadsheets that people send, within limits, and tells what a
// table made of one would have.
package intake

import (
	"context"
	"io"
	"iter"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Format string

const (
	CSV  Format = "csv"
	XLSX Format = "xlsx"
	XLS  Format = "xls" // of Excel 97 to 2003
	ODS  Format = "ods"
)

// Extensions are the ends of the names of the files that can be read.
var Extensions = []string{"csv", "txt", "xlsx", "xls", "ods"}

// Named is the format of a file, by the end of its name.
func Named(name string) (Format, bool) {
	end := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if end == "txt" {
		return CSV, true
	}

	return Format(end), slices.Contains(Extensions, end)
}

// Type is what the values of a column are.
type Type string

const (
	Text    Type = "text"
	Integer Type = "integer"
	Real    Type = "real"
	Date    Type = "date" // or a moment, in ISO 8601
)

var Types = []Type{Text, Integer, Real, Date}

type Limits struct {
	Rows, Columns int
	Expanded      int64 // the bytes of a workbook once it is not compressed, and of its table
}

// Book is a file that somebody sent. It is read again for each thing asked of it, and never
// kept whole.
type Book struct {
	limits   Limits
	text     func() io.Reader // of a CSV
	workbook workbooks        // nil for a CSV
}

// workbooks are the kinds of file with sheets.
type workbooks interface {
	sheets() []string
	rows(ctx context.Context, sheet string, columns int) iter.Seq2[line, error]
}

// Open looks at what is in a file. Nothing here goes on after the context is over.
func Open(ctx context.Context, file io.ReaderAt, size int64, format Format, limits Limits) (*Book, error) {
	if format == CSV {
		return &Book{limits: limits, text: func() io.Reader { return io.NewSectionReader(file, 0, size) }}, nil
	}
	book := &Book{limits: limits}
	var err error
	switch format {
	case XLS:
		book.workbook, err = openOldBook(ctx, file, size)
	case ODS:
		book.workbook, err = openDocument(ctx, file, size, limits.Expanded)
	default:
		book.workbook, err = openWorkbook(ctx, file, size, limits.Expanded)
	}
	if err != nil {
		return nil, err
	}

	return book, nil
}

// whileWanted reads until the context is over.
type whileWanted struct {
	ctx context.Context
	io.Reader
}

func (r whileWanted) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	return r.Reader.Read(p)
}

// Sheets are the ones that can be chosen. A CSV has none.
func (b *Book) Sheets() []string {
	if b.workbook == nil {
		return []string{}
	}

	return b.workbook.sheets()
}

// Review is what a table made of a sheet has. The whole sheet was read.
type Review struct {
	Sheet    string // empty for a CSV
	Headers  []string
	Types    []Type
	Sample   [][]string
	Rows     int
	Formulas int

	lines func(context.Context) iter.Seq2[line, error]
}

// Review reads the first sheet when none is named. Without types, they are the ones that
// every value has.
func (b *Book) Review(ctx context.Context, sheet string, types []Type) (*Review, error) {
	const sampled = 10

	r := &Review{Sample: [][]string{}}
	if b.workbook == nil {
		r.lines = func(ctx context.Context) iter.Seq2[line, error] { return textRows(ctx, b.text) }
	} else {
		if sheet == "" && len(b.workbook.sheets()) > 0 {
			sheet = b.workbook.sheets()[0]
		}
		if !slices.Contains(b.workbook.sheets(), sheet) {
			return nil, refuse("sheet_missing")
		}
		r.Sheet = sheet
		r.lines = func(ctx context.Context) iter.Seq2[line, error] { return b.workbook.rows(ctx, sheet, b.limits.Columns) }
	}

	size := int64(0) // many cells can share one long text
	for row, err := range r.lines(ctx) {
		if err != nil {
			return nil, err
		}
		for _, cell := range row.cells {
			size += int64(len(cell))
		}
		if b.workbook != nil && size > b.limits.Expanded {
			return nil, refuse("archive_too_large")
		}
		r.Formulas += row.formulas
		if r.Headers == nil {
			if len(row.cells) > b.limits.Columns {
				return nil, refuse("too_many_columns", "columns", len(row.cells), "limit", b.limits.Columns)
			}
			for _, cell := range row.cells {
				r.Headers = append(r.Headers, strings.TrimSpace(cell))
			}
			if types != nil && len(types) != len(r.Headers) {
				return nil, refuse("invalid_types")
			}
			r.Types = make([]Type, len(r.Headers))
			continue
		}
		if r.Rows++; r.Rows > b.limits.Rows {
			return nil, refuse("too_many_rows", "rows", b.limits.Rows, "limit", b.limits.Rows)
		}
		cells, err := r.fit(row)
		if err != nil {
			return nil, err
		}
		if len(r.Sample) < sampled {
			r.Sample = append(r.Sample, cells)
		}
		for i, cell := range cells {
			is := typeOf(cell)
			switch {
			case is == "":
			case types == nil:
				r.Types[i] = both(r.Types[i], is)
			case both(types[i], is) != types[i]:
				return nil, refuse("type_mismatch", "row", row.number, "column", r.Headers[i], "type", string(types[i]))
			}
		}
	}
	if r.Headers == nil {
		return nil, refuse("empty")
	}
	for i := range r.Types {
		if types != nil {
			r.Types[i] = types[i]
		} else if r.Types[i] == "" {
			r.Types[i] = Text
		}
	}

	return r, nil
}

// fit gives a row as many cells as there are columns, and does not lose any.
func (r *Review) fit(row line) ([]string, error) {
	cells := row.cells
	for i := len(r.Headers); i < len(cells); i++ {
		if strings.TrimSpace(cells[i]) != "" {
			return nil, refuse("row_width", "row", row.number)
		}
	}
	for len(cells) < len(r.Headers) {
		cells = append(cells, "")
	}

	return cells[:len(r.Headers)], nil
}

// Cells reads the rows below the headers again, each value with the type of its column, and
// nil where there is nothing.
func (r *Review) Cells(ctx context.Context) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		header := true
		for row, err := range r.lines(ctx) {
			if header && err == nil {
				header = false
				continue
			}
			var cells []string
			if err == nil {
				cells, err = r.fit(row)
			}
			values := make([]any, len(cells))
			for i, cell := range cells {
				values[i] = as(r.Types[i], cell)
			}
			if !yield(values, err) || err != nil {
				return
			}
		}
	}
}

func as(kind Type, cell string) any {
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return nil
	}
	switch kind {
	case Integer:
		if value, err := strconv.ParseInt(cell, 10, 64); err == nil {
			return value
		}
	case Real:
		if value, err := strconv.ParseFloat(cell, 64); err == nil {
			return value
		}
	}

	return cell
}

// both is the type of a column that has values of two types.
func both(a, b Type) Type {
	numbers := (a == Integer || a == Real) && (b == Integer || b == Real)
	switch {
	case a == "" || a == b:
		return b
	case numbers:
		return Real
	}

	return Text
}

// typeOf is empty for a cell with nothing in it. A number that would change when it is
// written again is a text: the zeros of a postal code, and the digits of a long identifier.
func typeOf(cell string) Type {
	cell = strings.TrimSpace(cell)
	digits := strings.TrimPrefix(cell, "-")
	switch {
	case cell == "":
		return ""
	case digits == "" || digits[0] != '.' && (digits[0] < '0' || digits[0] > '9'):
		return Text
	case strings.Trim(digits, "0123456789") == "":
		if len(digits) > 18 || len(digits) > 1 && digits[0] == '0' {
			return Text
		}

		return Integer
	case strings.Trim(digits, "0123456789.eE+-") == "":
		if value, err := strconv.ParseFloat(cell, 64); err == nil && !math.IsInf(value, 0) {
			return Real
		}
	}
	if isDate(cell) {
		return Date
	}

	return Text
}

func isDate(cell string) bool {
	day, clock, timed := cell, "", false
	if len(cell) > 10 && (cell[10] == ' ' || cell[10] == 'T') {
		day, clock, timed = cell[:10], strings.TrimSuffix(cell[11:], "Z"), true
	}
	_, err := time.Parse(time.DateOnly, day)
	if err != nil || !timed {
		return err == nil
	}
	if len(clock) == len("15:04") {
		clock += ":00"
	}
	_, err = time.Parse(time.TimeOnly, clock)

	return err == nil && len(clock) >= len(time.TimeOnly) && clock[2] == ':'
}
