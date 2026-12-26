package sheet

import (
	"archive/zip"
	"bufio"
	"cmp"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"app/engine/locale"
	"app/engine/model"
	"app/engine/result"
)

const (
	JSON Format = "json" // a list with an object for each row
	PDF  Format = "pdf"  // package exports writes it, with a program
	HTML Format = "html" // only for a report: a page that needs nothing else
	ODS  Format = "ods"
	RTF  Format = "rtf"
	XLS  Format = "xls"  // of Excel 97 to 2003
	DOCX Format = "docx" // only with a template: package exports writes it
)

// Writer writes a table row by row, and keeps none.
type Writer interface {
	Header([]string) error
	Row([]Cell) error
	// Close ends the file, and leaves open what it was written to.
	Close() error
}

// NewWriter writes a file with one table. With a reader the numbers are written for them,
// as on the screen, and without one they are for a machine.
func NewWriter(to io.Writer, format Format, name string, reader *locale.Locale) Writer {
	switch format {
	case XLSX:
		book := newBook(to, reader != nil)
		book.open(name)

		return book
	case ODS:
		return newDocument(to, name, reader)
	case RTF:
		return newRich(to, name, reader)
	case XLS:
		return newOldBook(to, name, reader != nil)
	case JSON:
		return &list{out: bufio.NewWriter(to), reader: reader}
	}

	return newText(to, reader)
}

// Said is the cell as the reader sees it on the screen, and empty when there is nothing.
func (c Cell) Said(reader *locale.Locale) string {
	text, _ := said(c, reader)

	return text
}

// Read is Said with the dates in the words of the reader too, for pages and messages. A
// spreadsheet keeps the date that it knows.
func (c Cell) Read(reader *locale.Locale) string {
	if text, isText := c.Value.(string); isText && c.Format != nil && c.Format.Kind == "date" {
		return reader.Styled(text, c.Format.Date)
	}

	return c.Said(reader)
}

// said is the text of a cell for a reader, or nil for one that is a number or nothing.
func said(cell Cell, reader *locale.Locale) (string, bool) {
	if reader != nil {
		switch value := cell.Value.(type) {
		case int64:
			return reader.Number(float64(value), cell.Format), true
		case float64:
			return reader.Number(value, cell.Format), true
		}
	}
	value, isText := cell.Value.(string)

	return value, isText
}

type separated struct {
	out    *bufio.Writer
	reader *locale.Locale
}

func newText(to io.Writer, reader *locale.Locale) *separated {
	out := bufio.NewWriter(to)
	out.WriteString("\ufeff")

	return &separated{out, reader}
}

func (t *separated) Header(names []string) error {
	return t.line(len(names), func(i int) string { return harmless(names[i]) })
}

func (t *separated) Row(cells []Cell) error {
	return t.line(len(cells), func(i int) string {
		if value, ok := said(cells[i], t.reader); ok {
			if _, isText := cells[i].Value.(string); isText {
				return harmless(value)
			}

			return value
		}

		return cells[i].String()
	})
}

// line tells the error of any line before it too: a buffer remembers.
func (t *separated) line(size int, field func(int) string) error {
	for i := range size {
		if i > 0 {
			t.out.WriteByte(',')
		}
		value := field(i)
		if strings.ContainsAny(value, "\",\r\n") {
			value = `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
		}
		t.out.WriteString(value)
	}
	_, err := t.out.WriteString("\r\n")

	return err
}

func (t *separated) Close() error { return t.out.Flush() }

type list struct {
	out    *bufio.Writer
	reader *locale.Locale
	names  []string
	begun  bool
}

func (l *list) Header(names []string) error {
	l.names = names

	return nil
}

func (l *list) Row(cells []Cell) error {
	before := "[\n"
	if l.begun {
		before = ",\n"
	}
	l.begun = true
	l.out.WriteString(before)
	line := []byte{'{'}
	for i, cell := range cells {
		if i > 0 {
			line = append(line, ',')
		}
		line = append(quoted(line, l.names[i]), ':')
		if value, ok := said(cell, l.reader); ok {
			line = quoted(line, value)
		} else {
			line = append(line, cmp.Or(cell.String(), "null")...)
		}
	}
	_, err := l.out.Write(append(line, '}'))

	return err
}

func quoted(line []byte, value string) []byte {
	line, _ = jsontext.AppendQuote(line, strings.ToValidUTF8(value, "\ufffd"))

	return line
}

func (l *list) Close() error {
	end := "\n]\n"
	if !l.begun {
		end = "[]\n"
	}
	l.out.WriteString(end)

	return l.out.Flush()
}

// mostLines is how many rows a sheet may have.
const mostLines = 1_048_576

// book writes the sheets as they come, and what lists them at the end.
type book struct {
	archive *zip.Writer
	sheet   *bufio.Writer // nil until the first one
	name    string
	header  []Cell
	line    int
	used    map[string]bool
	names   []string
	err     error

	styled  bool
	formats []look // the ones of the numbers, in the order of the styles after the first two
}

type look struct {
	format string
	bold   bool
}

func newBook(to io.Writer, styled bool) *book {
	return &book{archive: zip.NewWriter(to), styled: styled, used: map[string]bool{"history": true}} // Excel keeps that name for itself
}

// open begins another sheet.
func (b *book) open(name string) {
	b.finish()
	b.name, b.header, b.line = name, nil, 0
	b.names = append(b.names, unique(b.used, sheetName(name, ""), func(name string, n int) string {
		return sheetName(name, " ("+strconv.Itoa(n)+")")
	}))
	b.part("xl/worksheets/sheet"+strconv.Itoa(len(b.names))+".xml", `<worksheet xmlns="`+namespace+`"><sheetData>`)
}

// part begins a file of the archive, which the next one ends.
func (b *book) part(name, content string) {
	file, err := b.archive.Create(name)
	if b.err = errors.Join(b.err, err); b.err != nil {
		return
	}
	b.sheet = bufio.NewWriter(file)
	b.sheet.WriteString(xml.Header + content)
}

func (b *book) finish() {
	if len(b.names) > 0 && b.err == nil {
		b.sheet.WriteString(`</sheetData></worksheet>`)
		b.err = b.sheet.Flush()
	}
}

func (b *book) Header(names []string) error {
	b.header = make([]Cell, len(names))
	for i, name := range names {
		b.header[i].Value = name
	}

	return b.row(b.header, func(Cell) string { return ` s="1"` })
}

func (b *book) Row(cells []Cell) error { return b.next(cells, false) }

// Text is a row with only a text, as wide as it needs.
func (b *book) Text(text string) error { return b.next([]Cell{{Value: text}}, false) }

// Strong is a row in bold.
func (b *book) Strong(cells []Cell) error { return b.next(cells, true) }

func (b *book) next(cells []Cell, bold bool) error {
	if b.line == mostLines {
		header := b.header
		if b.open(b.name); header != nil {
			b.header = header
			b.row(header, func(Cell) string { return ` s="1"` })
		}
	}

	return b.row(cells, func(cell Cell) string { return b.style(cell, bold) })
}

func (b *book) row(cells []Cell, style func(Cell) string) error {
	if b.err != nil {
		return b.err
	}
	b.line++
	b.sheet.WriteString(`<row r="` + strconv.Itoa(b.line) + `">`)
	for i, cell := range cells {
		if b.styled {
			cell = shown(cell)
		}
		at := `<c r="` + columnName(i) + strconv.Itoa(b.line) + `"` + style(cell)
		if isNumber(cell.Value) {
			b.sheet.WriteString(at + `><v>` + cell.String() + `</v></c>`)
		} else if value := cell.String(); value != "" {
			// A text written this way is never read as a formula.
			b.sheet.WriteString(at + ` t="inlineStr"><is><t xml:space="preserve">` + escape(short(value)) + `</t></is></c>`)
		}
	}
	_, b.err = b.sheet.WriteString(`</row>`)

	return b.err
}

// shown has the number that a reader sees. A length of time is a part of a day, as in any
// spreadsheet, but for the negative ones, which Excel does not write.
func shown(cell Cell) Cell {
	n, isFraction := cell.Value.(float64)
	if whole, ok := cell.Value.(int64); ok {
		n = float64(whole)
	} else if !isFraction {
		return cell
	}
	if cell.Format == nil {
		return cell
	}
	format := *cell.Format
	if format.Scale != nil {
		n = result.Tidy(n * *format.Scale)
		cell.Value = n
	}
	if format.Kind == "duration" {
		if n < 0 {
			return Cell{Value: n}
		}
		cell.Value = n * format.Unit.Seconds() / (24 * 60 * 60)
	}

	return cell
}

// style keeps the numbers as numbers, and tells the spreadsheet how to show them.
func (b *book) style(cell Cell, bold bool) string {
	plain := ""
	if bold {
		plain = ` s="1"`
	}
	if !b.styled || cell.Format == nil || !isNumber(cell.Value) {
		return plain
	}
	wanted := look{numberFormat(cell.Format), bold}
	if wanted.format == "" {
		return plain
	}
	at := slices.Index(b.formats, wanted)
	if at < 0 {
		at = len(b.formats)
		b.formats = append(b.formats, wanted)
	}

	return ` s="` + strconv.Itoa(at+2) + `"`
}

// numberFormat is written as Excel stores it: it changes the comma and the point to the
// ones of who opens the file.
func numberFormat(format *model.Format) string {
	number := digits(format)
	if format.Prefix == "" && format.Suffix == "" {
		return number
	}

	return literal(format.Prefix) + cmp.Or(number, "General") + literal(format.Suffix)
}

func literal(text string) string {
	if text = strings.ReplaceAll(text, `"`, ""); text == "" {
		return ""
	}

	return `"` + text + `"`
}

func digits(format *model.Format) string {
	decimals := func(otherwise int) string {
		n := otherwise
		if format.Decimals != nil {
			n = *format.Decimals
		}
		if n == 0 {
			return ""
		}

		return "." + strings.Repeat("0", n)
	}
	switch format.Kind {
	case "percent":
		return "0" + decimals(0) + "%"
	case "currency":
		sign := map[string]string{"BRL": "R$", "USD": "US$", "EUR": "€"}[format.Currency]
		if sign = literal(cmp.Or(sign, format.Currency)); sign != "" {
			sign += " "
		}

		if format.Currency == "" {
			return "#,##0" + decimals(0)
		}

		return sign + "#,##0" + decimals(2)
	case "number":
		return "#,##0" + decimals(0)
	case "duration":
		return "[h]:mm:ss"
	}

	return ""
}

func (b *book) Close() error {
	b.finish()
	var types, sheets, links, formats, styles strings.Builder
	for i, name := range b.names {
		id := strconv.Itoa(i + 1)
		types.WriteString(`<Override PartName="/xl/worksheets/sheet` + id + `.xml" ContentType="` + contents + `worksheet+xml"/>`)
		sheets.WriteString(`<sheet name="` + escape(name) + `" sheetId="` + id + `" r:id="rId` + id + `"/>`)
		links.WriteString(`<Relationship Id="rId` + id + `" Type="` + relations + `/worksheet" Target="worksheets/sheet` + id + `.xml"/>`)
	}
	for i, format := range b.formats {
		id := strconv.Itoa(164 + i) // the ones before are of Excel
		formats.WriteString(`<numFmt numFmtId="` + id + `" formatCode="` + escape(format.format) + `"/>`)
		font := `fontId="0"`
		if format.bold {
			font = `fontId="1" applyFont="1"`
		}
		styles.WriteString(`<xf xfId="0" ` + font + ` numFmtId="` + id + `" applyNumberFormat="1"/>`)
	}
	if len(b.formats) > 0 {
		all := formats.String()
		formats.Reset()
		formats.WriteString(`<numFmts count="` + strconv.Itoa(len(b.formats)) + `">` + all + `</numFmts>`)
	}

	add := func(name, content string) {
		if b.part(name, content); b.err == nil {
			b.err = b.sheet.Flush()
		}
	}
	add("[Content_Types].xml", `<Types xmlns="`+packaged+`content-types">`+
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`+
		`<Default Extension="xml" ContentType="application/xml"/>`+
		`<Override PartName="/xl/workbook.xml" ContentType="`+contents+`sheet.main+xml"/>`+
		`<Override PartName="/xl/styles.xml" ContentType="`+contents+`styles+xml"/>`+types.String()+`</Types>`)
	add("_rels/.rels", `<Relationships xmlns="`+packaged+`relationships">`+
		`<Relationship Id="rId1" Type="`+relations+`/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	add("xl/workbook.xml", `<workbook xmlns="`+namespace+`" xmlns:r="`+relations+`"><sheets>`+sheets.String()+`</sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<Relationships xmlns="`+packaged+`relationships">`+links.String()+
		`<Relationship Id="styles" Type="`+relations+`/styles" Target="styles.xml"/></Relationships>`)
	// The second style is bold, for the names of the columns. Excel wants both fills.
	add("xl/styles.xml", `<styleSheet xmlns="`+namespace+`">`+formats.String()+
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>`+
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>`+
		`<borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs>`+
		`<cellXfs count="`+strconv.Itoa(2+len(b.formats))+`"><xf xfId="0" fontId="0"/><xf xfId="0" fontId="1" applyFont="1"/>`+styles.String()+`</cellXfs>`+
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`)

	return errors.Join(b.err, b.archive.Close())
}
