package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

type Format string

const (
	CSV  Format = "csv"  // one file for each table
	XLSX Format = "xlsx" // one file, with a sheet for each table
)

type File struct {
	Name, Type string
	Content    []byte
}

// Files writes the tables that have rows, in every format. A file that does not fit in
// what is left of limit is given back without its content, only to say its name and size.
func Files(name string, tables []Table, formats []Format, day time.Time, limit int) (files []File, tooLarge []Skipped) {
	tables = slices.DeleteFunc(slices.Clone(tables), func(t Table) bool { return len(t.Rows) == 0 })
	add := func(name, kind string, content []byte) {
		if len(content) > limit {
			tooLarge = append(tooLarge, Skipped{name, len(content)})

			return
		}
		limit -= len(content)
		files = append(files, File{name, kind, content})
	}
	suffix := "-" + day.Format(time.DateOnly)
	name = fileName(name, "dashboard", 60)
	if slices.Contains(formats, XLSX) && len(tables) > 0 {
		add(name+suffix+".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Workbook(tables))
	}
	if slices.Contains(formats, CSV) {
		used := map[string]bool{}
		for _, table := range tables {
			part := unique(used, fileName(table.Name, "widget", 40), func(name string, n int) string {
				return name + "-" + strconv.Itoa(n)
			})
			add(name+"-"+part+suffix+".csv", "text/csv", Text(table))
		}
	}

	return files, tooLarge
}

// Skipped is a file that was too large.
type Skipped struct {
	Name string
	Size int
}

func fileName(name, otherwise string, length int) string {
	words := strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|-`, r)
	})
	short := []rune(strings.Join(words, "-"))
	if len(short) == 0 {
		return otherwise
	}

	return strings.TrimRight(string(short[:min(len(short), length)]), "-")
}

// unique does not tell upper from lower case, as files and sheets do not.
func unique(used map[string]bool, name string, numbered func(string, int) string) string {
	candidate := name
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = numbered(name, n)
	}
	used[strings.ToLower(candidate)] = true

	return candidate
}

// hasHeader is false for charts whose columns have no names.
func (t *Table) hasHeader() bool {
	return slices.ContainsFunc(t.Headers, func(header string) bool { return header != "" })
}

// Text is the CSV of a table. It starts with a mark that makes Excel read UTF-8.
func Text(table Table) []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	line := func(size int, field func(int) string) {
		for i := range size {
			if i > 0 {
				b.WriteByte(',')
			}
			value := field(i)
			if strings.ContainsAny(value, "\",\r\n") {
				value = `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
			}
			b.WriteString(value)
		}
		b.WriteString("\r\n")
	}
	if table.hasHeader() {
		line(len(table.Headers), func(i int) string { return harmless(table.Headers[i]) })
	}
	for _, row := range table.Rows {
		line(len(row), func(i int) string {
			if value, ok := row[i].Value.(string); ok {
				return harmless(value)
			}

			return row[i].String()
		})
	}

	return b.Bytes()
}

// harmless keeps a spreadsheet from running a text as a formula: whoever writes in the
// database of a customer does not get to run something on the machine of who reads.
func harmless(value string) string {
	first := strings.IndexAny(value, "=+-@\t\r\n＝＋－＠")
	if first == 0 && !number.MatchString(value) {
		return "'" + value
	}

	return value
}

const (
	namespace = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relations = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packaged  = "http://schemas.openxmlformats.org/package/2006/"
	contents  = "application/vnd.openxmlformats-officedocument.spreadsheetml."
)

// Workbook is the XLSX of the tables. The same tables always give the same file.
func Workbook(tables []Table) []byte {
	var types, sheets, links strings.Builder
	used := map[string]bool{"history": true} // Excel keeps that name for itself
	for i, table := range tables {
		id := strconv.Itoa(i + 1)
		types.WriteString(`<Override PartName="/xl/worksheets/sheet` + id + `.xml" ContentType="` + contents + `worksheet+xml"/>`)
		sheets.WriteString(`<sheet name="` + escape(unique(used, sheetName(table.Name, ""), func(name string, n int) string {
			return sheetName(name, " ("+strconv.Itoa(n)+")")
		})) + `" sheetId="` + id + `" r:id="rId` + id + `"/>`)
		links.WriteString(`<Relationship Id="rId` + id + `" Type="` + relations + `/worksheet" Target="worksheets/sheet` + id + `.xml"/>`)
	}

	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	add := func(name, content string) {
		// Nothing fails when it is written to memory.
		file, _ := archive.Create(name)
		file.Write([]byte(xml.Header + content))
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
	add("xl/styles.xml", `<styleSheet xmlns="`+namespace+`">`+
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>`+
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>`+
		`<borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs>`+
		`<cellXfs count="2"><xf xfId="0" fontId="0"/><xf xfId="0" fontId="1" applyFont="1"/></cellXfs>`+
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`)
	for i, table := range tables {
		add("xl/worksheets/sheet"+strconv.Itoa(i+1)+".xml", worksheet(table))
	}
	archive.Close()

	return b.Bytes()
}

func worksheet(table Table) string {
	var b strings.Builder
	b.WriteString(`<worksheet xmlns="` + namespace + `"><sheetData>`)
	line, style := 0, ` s="1"`
	add := func(cells []Cell) {
		line++
		b.WriteString(`<row r="` + strconv.Itoa(line) + `">`)
		for i, cell := range cells {
			at := `<c r="` + columnName(i) + strconv.Itoa(line) + `"` + style
			if isNumber(cell.Value) {
				b.WriteString(at + `><v>` + cell.String() + `</v></c>`)
			} else if value := cell.String(); value != "" {
				// A text written this way is never read as a formula.
				b.WriteString(at + ` t="inlineStr"><is><t xml:space="preserve">` + escape(short(value)) + `</t></is></c>`)
			}
		}
		b.WriteString(`</row>`)
	}
	if table.hasHeader() {
		names := make([]Cell, len(table.Headers))
		for i, header := range table.Headers {
			names[i].Value = header
		}
		add(names)
	}
	style = ""
	for _, row := range table.Rows {
		add(row)
	}
	b.WriteString(`</sheetData></worksheet>`)

	return b.String()
}

// isNumber leaves out the integers that Excel would round, since it keeps 15 digits.
func isNumber(value any) bool {
	switch value := value.(type) {
	case int64:
		return value > -1e15 && value < 1e15
	case float64:
		return !math.IsNaN(value) && !math.IsInf(value, 0)
	}

	return false
}

// short cuts at the most that a cell can hold. Excel does not open a file with more.
func short(value string) string {
	const most = 32767
	if len(value) <= most {
		return value
	}
	units := utf16.Encode([]rune(value))
	if len(units) <= most {
		return value
	}

	return strings.TrimRight(string(utf16.Decode(units[:most-1])), "\ufffd") + "…"
}

// sheetName follows the rules of Excel, that does not open a workbook that breaks one.
func sheetName(name, end string) string {
	const most = 31
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`\/?*[]:`, r)
	}), " ")
	name = strings.Trim(name, "' ")
	units := utf16.Encode([]rune(name))
	if room := most - len(end); len(units) > room {
		name = strings.TrimRight(string(utf16.Decode(units[:room])), "\ufffd' ")
	}
	if name == "" {
		name = "Data"
	}

	return name + end
}

func columnName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}

	return name
}

// escaped is how these files write a character that XML does not have. A text that looks
// like one is not.
var escaped = regexp.MustCompile(`_(x[0-9A-Fa-f]{4}_)`)

func escape(text string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(escaped.ReplaceAllString(text, "_x005F_$1"))) // to memory

	return b.String()
}
