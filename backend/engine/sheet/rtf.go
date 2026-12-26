package sheet

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"

	"app/engine/locale"
)

// rich is a table in a text that any word processor opens.
type rich struct {
	out     *bufio.Writer
	reader  *locale.Locale
	columns int
}

// In twentieths of a point: a wide A4 without its margins, and the narrowest column.
const richWidth, richColumn = 15398, 700

// RichColumns is how many a table of a word processor may have.
const RichColumns = 63

func newRich(to io.Writer, name string, reader *locale.Locale) *rich {
	out := bufio.NewWriter(to)
	out.WriteString(`{\rtf1\ansi\ansicpg1252\deff0\uc1{\fonttbl{\f0\fswiss Arial;}}{\colortbl;\red100\green116\blue139;}` +
		`\paperw16838\paperh11906\margl720\margr720\margt720\margb720\landscape` + "\n" +
		`\pard\sa160\b\fs28 ` + richText(name) + `\b0\fs18\par` + "\n")

	return &rich{out: out, reader: reader}
}

// richText writes anything as text. What is not ASCII is written by its number.
func richText(text string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\\' || r == '{' || r == '}':
			b.WriteString(`\` + string(r))
		case r == '\n':
			b.WriteString(`\line `)
		case r == '\t':
			b.WriteString(`\tab `)
		case r < ' ':
		case r < 0x7f:
			b.WriteRune(r)
		default:
			for _, unit := range utf16.AppendRune(nil, r) {
				b.WriteString(`\u` + strconv.Itoa(int(int16(unit))) + `?`)
			}
		}
	}

	return b.String()
}

func (r *rich) Header(names []string) error {
	r.columns = len(names)
	cells := make([]Cell, len(names))
	for i, name := range names {
		cells[i].Value = name
	}

	return r.row(cells, `\trhdr`, `\b `)
}

func (r *rich) Row(cells []Cell) error    { return r.row(cells, "", "") }
func (r *rich) Strong(cells []Cell) error { return r.row(cells, "", `\b `) }

func (r *rich) row(cells []Cell, of, style string) error {
	columns := max(r.columns, len(cells), 1)
	r.out.WriteString(`\trowd\trgaph70\trkeep` + of)
	for i := range columns {
		r.out.WriteString(`\clbrdrb\brdrs\brdrw5\brdrcf1\cellx` + strconv.Itoa(max(richWidth/columns, richColumn)*(i+1)))
	}
	r.out.WriteString("\n")
	for i := range columns {
		var cell Cell
		if i < len(cells) {
			cell = cells[i]
		}
		side := `\ql`
		if isNumber(cell.Value) {
			side = `\qr`
		}
		text := cell.String()
		if r.reader != nil {
			text = cell.Read(r.reader)
		}
		r.out.WriteString(`\pard\intbl` + side + `\fs18` + style + ` {` + style + richText(text) + `}\b0\cell` + "\n")
	}
	_, err := r.out.WriteString(`\row` + "\n")

	return err
}

func (r *rich) Text(text string) error {
	_, err := r.out.WriteString(`\pard\sb80\sa80\cf1\fs18 ` + richText(text) + `\cf0\par` + "\n")

	return err
}

func (r *rich) Close() error {
	r.out.WriteString(`}`)

	return r.out.Flush()
}
