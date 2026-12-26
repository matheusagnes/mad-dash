package intake

import (
	"context"
	"encoding/xml"
	"io"
	"iter"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// document is a spreadsheet of LibreOffice and others. All of its sheets are in one part.
type document struct {
	*packed
	names []string
}

const documentRows = "content.xml"

func openDocument(ctx context.Context, file io.ReaderAt, size, expanded int64) (*document, error) {
	parts, err := unpack(file, size, expanded)
	if err != nil {
		return nil, err
	}
	d := &document{packed: parts}
	for token, err := range d.tokens(ctx, "META-INF/manifest.xml") {
		if err != nil {
			return nil, err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "encryption-data" {
			return nil, refuse("password")
		}
	}
	depth := 0
	for token, err := range d.tokens(ctx, documentRows) {
		if err != nil {
			return nil, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			if token.Name.Local != "table" {
				continue
			}
			if depth++; depth > 1 {
				continue // a table inside of a cell
			}
			if d.names = append(d.names, attribute(token, "name")); len(d.names) > mostSheets {
				return nil, refuse("too_many_sheets")
			}
		case xml.EndElement:
			if token.Name.Local == "table" {
				depth--
			}
		}
	}

	return d, nil
}

func (d *document) sheets() []string { return d.names }

// documentCell is one that is being read.
type documentCell struct {
	kind, value string
	times       int
	formula     bool
	text        strings.Builder
	paragraphs  int
}

func (d *document) rows(ctx context.Context, sheet string, columns int) iter.Seq2[line, error] {
	return func(yield func(line, error) bool) {
		at := slices.Index(d.names, sheet)
		seen, depth := -1, 0
		var row line
		var c *documentCell
		column, times, aside, inText := 0, 1, 0, 0
		number := 0 // of the last row
		fail := func(reason string, details ...any) { yield(line{}, refuse(reason, details...)) }
		for token, err := range d.tokens(ctx, documentRows) {
			if err != nil {
				yield(line{}, err)

				return
			}
			switch token := token.(type) {
			case xml.StartElement:
				if token.Name.Local == "table" {
					if depth++; depth == 1 {
						seen++
					}
				}
				if seen != at || depth != 1 {
					continue
				}
				switch token.Name.Local {
				case "table-row":
					row, column, times = line{number: number + 1}, 0, repeated(token, "number-rows-repeated")
				case "table-cell", "covered-table-cell":
					c = &documentCell{kind: attribute(token, "value-type"), times: repeated(token, "number-columns-repeated"), formula: attribute(token, "formula") != ""}
					// Some files say the kind twice, and only the one of LibreOffice tells an error.
					for _, a := range token.Attr {
						if a.Name.Local == "value-type" && a.Value == "error" {
							c.kind = "error"
						}
					}
					for _, name := range []string{"value", "date-value", "time-value", "boolean-value", "string-value"} {
						if value := attribute(token, name); value != "" {
							c.value = value
						}
					}
				case "annotation", "frame":
					aside++
				case "p":
					if c != nil && aside == 0 {
						if inText++; c.paragraphs > 0 {
							c.text.WriteByte('\n')
						}
						c.paragraphs++
					}
				case "s": // spaces, that XML would put together
					if c != nil && inText > 0 {
						c.text.WriteString(strings.Repeat(" ", min(repeated(token, "c"), 1000)))
					}
				case "tab":
					if c != nil && inText > 0 {
						c.text.WriteByte('\t')
					}
				case "line-break":
					if c != nil && inText > 0 {
						c.text.WriteByte('\n')
					}
				}
			case xml.CharData:
				if c != nil && inText > 0 && aside == 0 {
					c.text.Write(token)
				}
			case xml.EndElement:
				if token.Name.Local == "table" {
					depth--
					if depth == 0 && seen == at {
						return
					}
				}
				if seen != at || depth != 1 {
					continue
				}
				switch token.Name.Local {
				case "annotation", "frame":
					aside--
				case "p":
					if inText > 0 && aside == 0 {
						inText--
					}
				case "table-cell", "covered-table-cell":
					if c == nil {
						continue
					}
					value, reason := c.read()
					if reason != "" {
						fail(reason, "row", row.number)

						return
					}
					if c.formula {
						row.formulas += c.times
					}
					// The blank ones until the last column of the sheet are one cell, that repeats.
					if value != "" {
						if column+c.times > columns {
							fail("too_many_columns", "columns", column+c.times, "limit", columns)

							return
						}
						for len(row.cells) < column {
							row.cells = append(row.cells, "")
						}
						row.cells = append(row.cells, slices.Repeat([]string{value}, c.times)...)
					}
					column, c = column+c.times, nil
				case "table-row":
					if len(row.cells) == 0 {
						number += times

						continue
					}
					for range times {
						number++
						if !yield(line{number, slices.Clone(row.cells), row.formulas}, nil) {
							return
						}
					}
				}
			}
		}
	}
}

// repeated is how many times something is there, which a file says once.
func repeated(start xml.StartElement, name string) int {
	n, err := strconv.Atoi(attribute(start, name))
	if err != nil {
		return 1
	}

	return min(max(n, 1), mostOldRows)
}

// mostOldRows is more than any sheet has.
const mostOldRows = 1 << 24

var duration = regexp.MustCompile(`^PT(\d+)H(\d+)M(\d+)(?:[.,]\d+)?S$`)

// read is the text of the cell, or the reason why it cannot be read.
func (c *documentCell) read() (value, reason string) {
	switch c.kind {
	case "error":
		return "", "cell_error"
	case "float", "percentage", "currency":
		number, err := strconv.ParseFloat(c.value, 64)
		if err != nil || c.value == "" {
			return "", "unsupported_cell"
		}

		return written(number, asNumber, excelBegins), ""
	case "date":
		day, hour, _ := strings.Cut(c.value, "T")
		hour, _, _ = strings.Cut(hour, ".")

		return strings.TrimSuffix(strings.TrimSpace(day+" "+hour), " 00:00:00"), ""
	case "time":
		if parts := duration.FindStringSubmatch(c.value); parts != nil {
			return parts[1] + ":" + parts[2] + ":" + parts[3], ""
		}

		return "", "unsupported_cell"
	case "boolean":
		return c.value, ""
	}
	if c.kind == "" && c.formula {
		return "", "formula_uncalculated"
	}
	if c.kind == "string" && c.value != "" {
		return c.value, ""
	}

	return c.text.String(), ""
}
