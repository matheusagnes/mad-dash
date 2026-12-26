package intake

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/failure"
)

const (
	mostEntries = 3000 // files in a workbook
	mostSheets  = 100
	mostStrings = 4_000_000
	lastColumn  = 16384 // XFD
)

// packed is a file made of parts in XML.
type packed struct {
	archive  *zip.Reader
	expanded int64 // the bytes that a part of it may have
}

// workbook is what is needed of an XLSX to read its sheets.
type workbook struct {
	*packed
	names   []string
	parts   map[string]string // by the name of the sheet
	since   time.Time         // the day 0 of its dates
	strings []string
	styles  []shown // by the style of a cell
}

// excelBegins is the day 0 of the dates of most workbooks.
var excelBegins = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

func (w *workbook) sheets() []string { return w.names }

// shown is how a number is seen.
type shown int

const (
	asNumber shown = iota
	asDate
	asTime
)

func unpack(file io.ReaderAt, size, expanded int64) (*packed, error) {
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return nil, refuse("invalid_file")
	}
	total := uint64(0)
	for _, entry := range archive.File {
		if !filepath.IsLocal(entry.Name) {
			return nil, refuse("invalid_file") // it was made to be written somewhere else
		}
		if total += entry.UncompressedSize64; entry.UncompressedSize64 > uint64(expanded) || total > uint64(expanded) {
			return nil, refuse("archive_too_large")
		}
	}
	if len(archive.File) > mostEntries {
		return nil, refuse("archive_too_large")
	}

	return &packed{archive, expanded}, nil
}

func openWorkbook(ctx context.Context, file io.ReaderAt, size, expanded int64) (*workbook, error) {
	parts, err := unpack(file, size, expanded)
	if err != nil {
		return nil, err
	}
	w := &workbook{packed: parts, parts: map[string]string{}, since: excelBegins}

	return w, w.readParts(ctx)
}

func (w *workbook) readParts(ctx context.Context) error {
	targets, kinds, once := map[string]string{}, map[string]string{}, map[string]bool{}
	for token, err := range w.tokens(ctx, "xl/_rels/workbook.xml.rels") {
		if err != nil {
			return err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "Relationship" && attribute(start, "TargetMode") != "External" {
			target := attribute(start, "Target")
			if !strings.HasPrefix(target, "/") {
				target = "/xl/" + target
			}
			id, kind := attribute(start, "Id"), path.Base(attribute(start, "Type"))
			targets[id], kinds[id] = path.Clean(target)[1:], kind
			read, ok := map[string]func(context.Context, string) error{"sharedStrings": w.readStrings, "styles": w.readStyles}[kind]
			if !ok {
				continue
			}
			// A small file can point many times to a part that takes long to read.
			if once[kind] {
				return refuse("invalid_file")
			}
			once[kind] = true
			if err := read(ctx, targets[id]); err != nil {
				return err
			}
		}
	}
	for token, err := range w.tokens(ctx, "xl/workbook.xml") {
		if err != nil {
			return err
		}
		start, ok := token.(xml.StartElement)
		switch {
		case !ok:
		case start.Name.Local == "workbookPr" && slices.Contains([]string{"1", "true"}, attribute(start, "date1904")):
			w.since = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		case start.Name.Local == "sheet":
			name, id := attribute(start, "name"), attribute(start, "id")
			if kinds[id] != "worksheet" {
				continue // a chart that has a sheet for itself
			}
			if w.names = append(w.names, name); len(w.names) > mostSheets {
				return refuse("too_many_sheets")
			}
			w.parts[name] = targets[id]
		}
	}

	return nil
}

// tokens reads a part. It does not trust the size that the file says.
func (p *packed) tokens(ctx context.Context, part string) iter.Seq2[xml.Token, error] {
	return func(yield func(xml.Token, error) bool) {
		file, err := p.archive.Open(part)
		if err != nil {
			yield(nil, refuse("invalid_file"))

			return
		}
		defer file.Close()
		limited := &io.LimitedReader{R: whileWanted{ctx, file}, N: p.expanded + 1}
		decoder := xml.NewDecoder(limited)
		for {
			token, err := decoder.Token()
			if err == io.EOF && limited.N > 0 {
				return
			}
			if _, isType := token.(xml.Directive); isType {
				err = errors.New("a document with a type of its own")
			}
			if ctx.Err() != nil {
				yield(nil, ctx.Err())

				return
			}
			if err != nil {
				reason := "invalid_file"
				if limited.N <= 0 {
					reason = "archive_too_large"
				}
				yield(nil, refuse(reason))

				return
			}
			if !yield(token, nil) {
				return
			}
		}
	}
}

// attribute ignores the namespace: the ID of a sheet has one that depends on who wrote it,
// and nothing else read here has two of the same name.
func attribute(start xml.StartElement, name string) string {
	value := ""
	for _, a := range start.Attr {
		if a.Name.Local == name && a.Name.Space != "xmlns" {
			value = a.Value
		}
	}

	return value
}

// content gathers the text of an element that has styles in the middle of it, without the
// guide to how it is pronounced.
type content struct {
	text       strings.Builder
	in, spoken bool
}

func (c *content) read(token xml.Token) {
	switch token := token.(type) {
	case xml.StartElement:
		c.in = token.Name.Local == "t"
		c.spoken = c.spoken || token.Name.Local == "rPh"
	case xml.EndElement:
		c.in = false
		if token.Name.Local == "rPh" {
			c.spoken = false
		}
	case xml.CharData:
		if c.in && !c.spoken {
			c.text.Write(token)
		}
	}
}

var escaped = regexp.MustCompile(`_x[0-9A-Fa-f]{4}_`)

// take gives the text and starts another one.
func (c *content) take() string {
	text := c.text.String()
	c.text.Reset()

	return unescape(text)
}

func unescape(text string) string {
	if !strings.Contains(text, "_x") {
		return text
	}

	return escaped.ReplaceAllStringFunc(text, func(code string) string {
		char, _ := strconv.ParseUint(code[2:6], 16, 16)

		return string(rune(char))
	})
}

func (w *workbook) readStrings(ctx context.Context, part string) error {
	var text content
	for token, err := range w.tokens(ctx, part) {
		if err != nil {
			return err
		}
		text.read(token)
		if end, ok := token.(xml.EndElement); ok && end.Name.Local == "si" {
			if len(w.strings) == mostStrings {
				return refuse("archive_too_large")
			}
			w.strings = append(w.strings, text.take())
		}
	}

	return nil
}

func (w *workbook) readStyles(ctx context.Context, part string) error {
	custom := map[string]shown{}
	inCells := false
	for token, err := range w.tokens(ctx, part) {
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.StartElement:
			switch token.Name.Local {
			case "numFmt":
				custom[attribute(token, "numFmtId")] = look(attribute(token, "formatCode"))
			case "cellXfs":
				inCells = true
			case "xf":
				if inCells {
					id := attribute(token, "numFmtId")
					how, ok := custom[id]
					if !ok {
						how = builtIn(id)
					}
					w.styles = append(w.styles, how)
				}
			}
		case xml.EndElement:
			inCells = inCells && token.Name.Local != "cellXfs"
		}
	}

	return nil
}

// builtIn is how the formats that no file describes look.
func builtIn(id string) shown {
	switch n, _ := strconv.Atoi(id); {
	case n >= 14 && n <= 17, n == 22, n >= 27 && n <= 31, n == 36, n >= 50 && n <= 54, n == 57, n == 58:
		return asDate
	case n >= 18 && n <= 21, n >= 32 && n <= 35, n >= 45 && n <= 47, n == 55, n == 56:
		return asTime
	}

	return asNumber
}

// What a format says in quotes, in brackets or after a bar is not about the number, but for
// the hours that go over a day.
var (
	said    = regexp.MustCompile(`"[^"]*"|\\.|_.|\*.`)
	elapsed = regexp.MustCompile(`(?i)\[(h+|m+|s+)\]`)
	aside   = regexp.MustCompile(`\[[^\]]*\]`)
)

func look(format string) shown {
	format, _, _ = strings.Cut(said.ReplaceAllString(format, ""), ";")
	format = aside.ReplaceAllString(elapsed.ReplaceAllString(format, "$1"), "")
	format = strings.ToLower(strings.ReplaceAll(format, "General", ""))
	switch {
	case strings.ContainsAny(format, "dy"):
		return asDate
	case strings.ContainsAny(format, "hs"):
		return asTime
	case strings.Contains(format, "m"):
		return asDate
	}

	return asNumber
}

// cell is one that is being read.
type cell struct {
	kind           string
	value          []byte
	style, column  int
	formula, saved bool
}

// rows reads a sheet. A blank cell is as if it were not there. One after the last of the
// columns that a table may have is refused at once: a few bytes would ask for thousands of
// cells before it.
func (w *workbook) rows(ctx context.Context, sheet string, columns int) iter.Seq2[line, error] {
	return func(yield func(line, error) bool) {
		var row line
		var c cell
		var inline content
		inValue := false
		fail := func(err error) { yield(line{}, err) }
		for token, err := range w.tokens(ctx, w.parts[sheet]) {
			if err != nil {
				fail(err)

				return
			}
			inline.read(token)
			switch token := token.(type) {
			case xml.StartElement:
				switch token.Name.Local {
				case "row":
					number := row.number + 1
					if said := attribute(token, "r"); said != "" {
						number, err = strconv.Atoi(said)
						if err != nil || number <= row.number {
							fail(refuse("invalid_file"))

							return
						}
					}
					row, c.column = line{number: number}, -1
				case "c":
					column, ok := columnOf(attribute(token, "r"), c.column)
					if !ok {
						fail(refuse("invalid_file"))

						return
					}
					style, _ := strconv.Atoi(attribute(token, "s"))
					c = cell{kind: attribute(token, "t"), style: style, column: column}
					inline.take()
				case "f":
					c.formula = true
				case "v":
					inValue, c.saved = true, true
				}
			case xml.CharData:
				if inValue {
					c.value = append(c.value, token...)
				}
			case xml.EndElement:
				switch token.Name.Local {
				case "v":
					inValue = false
				case "c":
					value, reason := w.value(c, &inline)
					if reason != "" {
						fail(refuse(reason, "row", row.number))

						return
					}
					if c.formula {
						row.formulas++
					}
					if value != "" && c.column >= columns {
						fail(refuse("too_many_columns", "columns", c.column+1, "limit", columns))

						return
					}
					if value != "" {
						for len(row.cells) <= c.column {
							row.cells = append(row.cells, "")
						}
						row.cells[c.column] = value
					}
				case "row":
					if len(row.cells) > 0 && !yield(row, nil) {
						return
					}
				}
			}
		}
	}
}

// columnOf reads the letters of a place such as AB12. A cell that does not say where it is
// comes after the one before.
func columnOf(place string, before int) (column int, ok bool) {
	if place == "" {
		return before + 1, before+1 < lastColumn
	}
	for i := 0; i < len(place) && place[i] >= 'A' && place[i] <= 'Z' && column <= lastColumn; i++ {
		column = column*26 + int(place[i]-'A') + 1
	}

	return column - 1, column > before+1 && column <= lastColumn
}

// value is the text of a cell, or the reason why it cannot be read.
func (w *workbook) value(c cell, inline *content) (value, reason string) {
	saved := string(c.value)
	if c.kind == "e" {
		return "", "cell_error"
	}
	// A formula can give a text with nothing in it. A number with nothing in it was never
	// calculated, and is not zero.
	if c.formula && (!c.saved || saved == "" && c.kind != "str") {
		return "", "formula_uncalculated"
	}
	switch c.kind {
	case "inlineStr":
		return inline.take(), ""
	case "str":
		return unescape(saved), ""
	}
	if saved == "" {
		return "", ""
	}
	switch c.kind {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(saved))
		if err != nil || i < 0 || i >= len(w.strings) {
			return "", "invalid_file"
		}

		return w.strings[i], ""
	case "b":
		return strconv.FormatBool(strings.TrimSpace(saved) == "1"), ""
	case "d":
		return strings.TrimSuffix(strings.Replace(strings.TrimSuffix(saved, "Z"), "T", " ", 1), " 00:00:00"), ""
	case "", "n":
		number, err := strconv.ParseFloat(strings.TrimSpace(saved), 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return "", "unsupported_cell"
		}
		how := asNumber
		if c.style >= 0 && c.style < len(w.styles) {
			how = w.styles[c.style]
		}

		return w.write(number, how), ""
	}

	return "", "unsupported_cell"
}

func (w *workbook) write(number float64, how shown) string { return written(number, how, w.since) }

// written is a number as its cell shows it. Since is the day 0 of the dates.
func written(number float64, how shown, since time.Time) string {
	const lastDay = 2958466 // the first one of the year 10000

	if how == asNumber || number < 0 || number >= lastDay {
		// A spreadsheet keeps 15 digits. The others are noise of how it keeps them.
		number, _ = strconv.ParseFloat(strconv.FormatFloat(number, 'g', 15, 64), 64)
		if size := math.Abs(number); size != 0 && (size < 1e-6 || size >= 1e15) {
			return strconv.FormatFloat(number, 'e', -1, 64)
		}

		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	seconds := int64(math.Round(number * 86400))
	if how == asTime {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	if since.Year() == 1899 && number < 60 {
		since = since.AddDate(0, 0, 1) // Excel has a February 29 in 1900
	}
	at := since.AddDate(0, 0, int(seconds/86400)).Add(time.Duration(seconds%86400) * time.Second)

	return strings.TrimSuffix(at.Format(time.DateTime), " 00:00:00")
}

func refuse(reason string, details ...any) error {
	return failure.New(failure.Invalid, "Review the spreadsheet before importing.", failure.Details(append([]any{"reason", reason}, details...)...))
}
