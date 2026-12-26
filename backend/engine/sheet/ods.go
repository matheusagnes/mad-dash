package sheet

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"app/engine/locale"
	"app/engine/model"
)

const openDocument = "application/vnd.oasis.opendocument.spreadsheet"

// document is a spreadsheet of LibreOffice and others, written as the rows come. The looks of the
// numbers go in a part after them, when all are known.
type document struct {
	archive *zip.Writer
	out     *bufio.Writer
	reader  *locale.Locale
	name    string
	header  []Cell
	line    int
	tables  int
	formats []look
	err     error
}

const documentSpaces = `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" ` +
	`xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" ` +
	`xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" office:version="1.3"`

func newDocument(to io.Writer, name string, reader *locale.Locale) *document {
	d := &document{archive: zip.NewWriter(to), reader: reader, name: name}
	// Programs look for this one at the beginning, not compressed, to know what the file is.
	kind, err := d.archive.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err == nil {
		_, err = io.WriteString(kind, openDocument)
	}
	d.err = err
	d.part("content.xml", `<office:document-content `+documentSpaces+`><office:body><office:spreadsheet>`)
	d.open()

	return d
}

func (d *document) part(name, content string) {
	if d.err != nil {
		return
	}
	file, err := d.archive.Create(name)
	if d.err = err; err == nil {
		d.out = bufio.NewWriter(file)
		_, d.err = d.out.WriteString(xml.Header + content)
	}
}

func (d *document) finish(content string) {
	if d.err == nil {
		d.out.WriteString(content)
		d.err = d.out.Flush()
	}
}

func (d *document) open() {
	end := ""
	if d.tables++; d.tables > 1 {
		end = " (" + strconv.Itoa(d.tables) + ")"
	}
	if d.line = 0; d.err == nil {
		_, d.err = d.out.WriteString(`<table:table table:name="` + escape(sheetName(d.name, end)) + `">`)
	}
}

func (d *document) Header(names []string) error {
	d.header = make([]Cell, len(names))
	for i, name := range names {
		d.header[i].Value = name
	}

	return d.row(d.header, true)
}

func (d *document) Row(cells []Cell) error    { return d.next(cells, false) }
func (d *document) Strong(cells []Cell) error { return d.next(cells, true) }
func (d *document) Text(text string) error    { return d.next([]Cell{{Value: text}}, false) }

func (d *document) next(cells []Cell, bold bool) error {
	if d.line == mostLines && d.err == nil {
		d.out.WriteString(`</table:table>`)
		if d.open(); d.header != nil {
			d.row(d.header, true)
		}
	}

	return d.row(cells, bold)
}

func (d *document) row(cells []Cell, bold bool) error {
	if d.err != nil {
		return d.err
	}
	d.line++
	d.out.WriteString(`<table:table-row>`)
	for _, cell := range cells {
		said := cell.Said(d.reader)
		if d.reader != nil {
			cell = shown(cell)
		}
		value := cell.String()
		if value == "" {
			d.out.WriteString(`<table:table-cell/>`)

			continue
		}
		d.out.WriteString(`<table:table-cell` + d.style(cell, bold) + d.value(cell) + `>`)
		if said == "" || !isNumber(cell.Value) {
			said = value
		}
		d.out.WriteString(paragraphs(short(said)) + `</table:table-cell>`)
	}
	_, d.err = d.out.WriteString(`</table:table-row>`)

	return d.err
}

func (d *document) value(cell Cell) string {
	if !isNumber(cell.Value) {
		return ` office:value-type="string"`
	}
	kind := "float"
	if d.reader != nil && cell.Format != nil {
		switch days, isFraction := cell.Value.(float64); {
		case cell.Format.Kind == "percent":
			kind = "percentage"
		case cell.Format.Kind == "duration" && isFraction && days >= 0:
			seconds := int64(days*24*60*60 + 0.5)

			return fmt.Sprintf(` office:value-type="time" office:time-value="PT%02dH%02dM%02dS"`, seconds/3600, seconds/60%60, seconds%60)
		}
	}

	return ` office:value-type="` + kind + `" office:value="` + cell.String() + `"`
}

// paragraphs are the lines of a text. XML would put its spaces together.
func paragraphs(text string) string {
	var b strings.Builder
	for line := range strings.Lines(strings.ReplaceAll(text, "\r\n", "\n")) {
		b.WriteString(`<text:p>`)
		line, before := strings.TrimSuffix(line, "\n"), rune(' ')
		for _, r := range line {
			switch {
			case r == '\t':
				b.WriteString(`<text:tab/>`)
			case r == ' ' && before == ' ':
				b.WriteString(`<text:s/>`)
			case r == utf8.RuneError || r < ' ':
				b.WriteRune(utf8.RuneError)
			default:
				xml.EscapeText(&b, []byte(string(r)))
			}
			before = r
		}
		b.WriteString(`</text:p>`)
	}

	return b.String()
}

func (d *document) style(cell Cell, bold bool) string {
	wanted := look{bold: bold}
	if d.reader != nil && cell.Format != nil && isNumber(cell.Value) {
		wanted.format = documentFormat(cell.Format)
	}
	if wanted == (look{}) {
		return ""
	}
	at := slices.Index(d.formats, wanted)
	if at < 0 {
		at = len(d.formats)
		d.formats = append(d.formats, wanted)
	}

	return ` table:style-name="c` + strconv.Itoa(at) + `"`
}

// documentFormat is the inside of the look of a number, which has a part for each thing in it.
func documentFormat(format *model.Format) string {
	pattern := digits(format)
	if pattern == "" && format.Prefix == "" && format.Suffix == "" {
		return ""
	}
	said := func(text string) string {
		if text == "" {
			return ""
		}

		return `<number:text>` + escape(text) + `</number:text>`
	}
	if format.Kind == "duration" {
		return said(format.Prefix) + `<number:hours/><number:text>:</number:text><number:minutes number:style="long"/><number:text>:</number:text><number:seconds number:style="long"/>` + said(format.Suffix)
	}
	number := `<number:number number:min-integer-digits="1"/>`
	before := ""
	if at := strings.IndexAny(pattern, "#0"); at >= 0 {
		before = strings.ReplaceAll(pattern[:at], `"`, "")
		_, decimals, _ := strings.Cut(strings.TrimSuffix(pattern[at:], "%"), ".")
		number = fmt.Sprintf(`<number:number number:decimal-places="%d" number:min-decimal-places="%[1]d" number:min-integer-digits="1" number:grouping="%t"/>`,
			len(decimals), strings.Contains(pattern, ","))
	}
	if strings.HasSuffix(pattern, "%") {
		number += said("%")
	}

	return said(format.Prefix+before) + number + said(format.Suffix)
}

func (d *document) Close() error {
	d.finish(`</table:table></office:spreadsheet></office:body></office:document-content>`)
	var styles strings.Builder
	for i, one := range d.formats {
		id := strconv.Itoa(i)
		if one.format != "" {
			kind := "number:number-style"
			switch {
			case strings.Contains(one.format, "<number:hours"):
				kind = `number:time-style number:truncate-on-overflow="false"`
			case strings.Contains(one.format, "<number:text>%</number:text>"):
				kind = "number:percentage-style"
			}
			name, _, _ := strings.Cut(kind, " ")
			styles.WriteString(`<` + kind + ` style:name="n` + id + `">` + one.format + `</` + name + `>`)
		}
		styles.WriteString(`<style:style style:name="c` + id + `" style:family="table-cell"`)
		if one.format != "" {
			styles.WriteString(` style:data-style-name="n` + id + `"`)
		}
		styles.WriteString(`>`)
		if one.bold {
			styles.WriteString(`<style:text-properties fo:font-weight="bold"/>`)
		}
		styles.WriteString(`</style:style>`)
	}
	d.part("styles.xml", `<office:document-styles `+documentSpaces+`><office:styles>`)
	d.finish(styles.String() + `</office:styles></office:document-styles>`)
	entry := func(path, kind string) string {
		return `<manifest:file-entry manifest:full-path="` + path + `" manifest:media-type="` + kind + `"/>`
	}
	d.part("META-INF/manifest.xml", `<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.3">`)
	d.finish(entry("/", openDocument) + entry("content.xml", "text/xml") + entry("styles.xml", "text/xml") + `</manifest:manifest>`)

	return errors.Join(d.err, d.archive.Close())
}
