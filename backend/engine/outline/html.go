package outline

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"strings"

	"app/engine/locale"
)

// Page writes a report as a page that needs nothing else, line by line. Everything that
// people wrote is only text in it, and the page itself may run and bring nothing.
type Page struct {
	out    *bufio.Writer
	reader *locale.Locale
	width  int
}

// Look is what is around the lines of a Page. Accent is #rrggbb or nothing, and the texts of
// the bands are the ones that have something to say on a page without numbers.
type Look struct {
	Title, Note, Lang string
	About             string // the filters in effect, or nothing
	Accent, Ink       string
	Stripes           bool
	Logo              string // a PNG or JPEG as a data URI
	Header, Footer    []string
	Cover             []string
}

const style = `body{font:14px/1.45 system-ui,sans-serif;margin:2rem auto;max-width:72rem;padding:0 1rem;color:#1a1a1a}
h1{font-size:1.4rem;margin:0}.note,.band{color:#555}.band{display:flex;justify-content:space-between;gap:1rem}
.logo{display:block;max-height:3rem;max-width:16rem;margin-bottom:1rem}.cover{margin:3rem 0;white-space:pre-line}.scroll{overflow-x:auto}
table{border-collapse:collapse;width:100%;margin:1rem 0}th,td{padding:.35rem .6rem;border-bottom:1px solid #ddd;text-align:left;vertical-align:top}
.n{text-align:right;font-variant-numeric:tabular-nums}.g td{font-weight:600;background:#f1f3f5}.t td{font-weight:600}
@media print{body{margin:0;max-width:none}.b{break-before:page}tr{break-inside:avoid}}`

// NewPage writes until the lines begin.
func NewPage(to io.Writer, look Look, headers []string, right []bool, reader *locale.Locale) *Page {
	p := &Page{bufio.NewWriter(to), reader, len(headers)}
	extra := ""
	if look.Accent != "" {
		extra += "thead th{background:" + look.Accent + ";color:" + look.Ink + "}"
	}
	if look.Stripes {
		extra += "tr.r:nth-child(even) td{background:#fafafa}"
	}
	p.write(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">`+
		`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><title>%s</title>`, look.Lang, look.Title)
	p.out.WriteString("<style>" + style + extra + "</style></head><body>")
	if look.Logo != "" {
		p.write(`<img class="logo" alt="" src="%s">`, look.Logo)
	}
	p.band(look.Header)
	if len(look.Cover) > 0 {
		p.out.WriteString(`<div class="cover">`)
		for _, text := range look.Cover {
			p.write("<p>%s</p>", text)
		}
		p.out.WriteString("</div>")
	}
	p.write(`<h1>%s</h1><p class="note">%s</p>`, look.Title, look.Note)
	if look.About != "" {
		p.write(`<p class="note">%s</p>`, look.About)
	}
	p.out.WriteString(`<div class="scroll"><table><thead><tr>`)
	for i, header := range headers {
		class := ""
		if right[i] {
			class = ` class="n"`
		}
		p.write(`<th scope="col"`+class+`>%s</th>`, header)
	}
	p.out.WriteString("</tr></thead><tbody>")

	return p
}

// write escapes the texts.
func (p *Page) write(format string, texts ...any) {
	for i, text := range texts {
		texts[i] = html.EscapeString(strings.ToValidUTF8(text.(string), "\ufffd"))
	}
	fmt.Fprintf(p.out, format, texts...)
}

func (p *Page) band(texts []string) {
	if len(texts) == 0 {
		return
	}
	p.out.WriteString(`<div class="band">`)
	for _, text := range texts {
		p.write("<span>%s</span>", text)
	}
	p.out.WriteString("</div>")
}

// Line writes one with the text that a Group has, and with the cells of the others.
func (p *Page) Line(line Line, name string) error {
	if line.Kind == Group {
		class := "g"
		if line.Break {
			class += " b"
		}
		fmt.Fprintf(p.out, `<tr class="%s"><td colspan="%d" style="padding-left:%.1frem">`, class, p.width, 0.6+float64(line.Level))
		p.write("%s", name)
		_, err := p.out.WriteString("</td></tr>")

		return err
	}
	class := "r"
	if line.Kind != Row {
		class = "t"
	}
	p.out.WriteString(`<tr class="` + class + `">`)
	for _, cell := range line.Cells {
		switch cell.Value.(type) {
		case int64, float64:
			p.write(`<td class="n">%s</td>`, cell.Said(p.reader))
		default:
			p.write("<td>%s</td>", cell.Said(p.reader))
		}
	}
	_, err := p.out.WriteString("</tr>")

	return err
}

// Note is a text as wide as the table.
func (p *Page) Note(text string) {
	fmt.Fprintf(p.out, `<tr><td colspan="%d" class="note">`, p.width)
	p.write("%s</td></tr>", text)
}

func (p *Page) Close(footer []string) error {
	p.out.WriteString("</tbody></table></div>")
	p.band(footer)
	p.out.WriteString("</body></html>")

	return p.out.Flush()
}
