package intake_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/block"
	"app/engine/failure"
	"app/engine/intake"
	"app/engine/sheet"
)

var limits = intake.Limits{Rows: 1000, Columns: 50, Expanded: 1 << 20}

func review(content []byte, format intake.Format, name string, types ...intake.Type) (*intake.Review, error) {
	book, err := intake.Open(context.Background(), bytes.NewReader(content), int64(len(content)), format, limits)
	if err != nil {
		return nil, err
	}

	return book.Review(context.Background(), name, types)
}

func cells(t *testing.T, r *intake.Review) [][]any {
	t.Helper()
	all := [][]any{}
	for row, err := range r.Cells(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, row)
	}

	return all
}

func reason(err error) string {
	refused, ok := errors.AsType[*failure.Error](err)
	if !ok {
		return fmt.Sprint(err)
	}
	details, _ := json.Marshal(refused.Details)

	return string(details)
}

func TestCSV(t *testing.T) {
	for name, c := range map[string]struct{ text, headers, types, cells string }{
		"plain":           {"id,name\n1,Ana\n2,\n", "[id name]", "[integer text]", "[[1 Ana] [2 <nil>]]"},
		"mark and CRLF":   {"\ufeffid;name\r\n1;Ana\r\n", "[id name]", "[integer text]", "[[1 Ana]]"},
		"old Mac":         {"id\tname\r1\tAna\r", "[id name]", "[integer text]", "[[1 Ana]]"},
		"quotes":          {"a,b\n\"x, \"\"y\"\"\nz\", \"w\" \n", "[a b]", "[text text]", "[[x, \"y\"\nz w]]"},
		"quotes inside":   {"size,n\n5\" pipe,1\n", "[size n]", "[text integer]", "[[5\" pipe 1]]"},
		"quoted headers":  {"\"Smith, John\";b\n1;2\n", "[Smith, John b]", "[integer integer]", "[[1 2]]"},
		"blank lines":     {"\n\na,b\n\n1,2\n \n", "[a b]", "[integer integer]", "[[1 2]]"},
		"short and blank": {"a,b,c\n1\n,,\n1,2,3,,\n", "[a b c]", "[integer integer integer]", "[[1 <nil> <nil>] [<nil> <nil> <nil>] [1 2 3]]"},
		"no rows":         {"a,", "[a ]", "[text text]", "[]"},
		"no last line":    {"a\n1", "[a]", "[integer]", "[[1]]"},
	} {
		r, err := review([]byte(c.text), intake.CSV, "")
		if err != nil {
			t.Errorf("%s: %v", name, reason(err))
			continue
		}
		if got := fmt.Sprint(r.Headers); got != c.headers {
			t.Errorf("%s: headers %s", name, got)
		}
		if got := fmt.Sprint(r.Types); got != c.types {
			t.Errorf("%s: types %s", name, got)
		}
		if got := cells(t, r); fmt.Sprint(got) != c.cells || len(got) != r.Rows {
			t.Errorf("%s: %d rows, %v", name, r.Rows, got)
		}
	}
}

func TestTheTypeOfAColumnFitsAllOfIt(t *testing.T) {
	for values, want := range map[string]intake.Type{
		"1 -2 0":                 intake.Integer,
		"1 2.5 1e3 .5 -1.":       intake.Real,
		"001 2":                  intake.Text,
		"-01":                    intake.Text,
		"123456789012345678":     intake.Integer,
		"1234567890123456789":    intake.Text,
		"1e999":                  intake.Text,
		"NaN":                    intake.Text,
		"0x10":                   intake.Text,
		"1_000":                  intake.Text,
		"1.234.567":              intake.Text,
		"+5":                     intake.Text,
		"2026-01-31":             intake.Date,
		"2026-01-31T10:20":       intake.Date,
		"2026-01-31T10:20:30.5Z": intake.Date,
		"2026-02-30":             intake.Text,
		"2026-01-31T25:00":       intake.Text,
		"2026-01-31T9:00:00":     intake.Text,
		"2026-01-31 1":           intake.Text,
		"2026-01-31T":            intake.Text,
		"31/01/2026":             intake.Text,
		"1 -":                    intake.Text,
	} {
		column := strings.Fields(values)
		if values == "2026-01-31 1" {
			column = []string{"2026-01-31", "1"}
		}
		// The last value decides as much as the first ones.
		text := "v\n" + strings.Repeat(column[0]+"\n", 600) + strings.Join(column, "\n")
		r, err := review([]byte(text), intake.CSV, "")
		if err != nil || r.Types[0] != want {
			t.Errorf("%s: got %v, %v", values, r, reason(err))
		}
	}
}

func TestWhatACSVIsRefusedFor(t *testing.T) {
	for name, c := range map[string]struct {
		text, want string
		types      []intake.Type
	}{
		"nothing":        {text: " \n\n", want: `{"reason":"empty"}`},
		"wide":           {text: "a,b\n1,2\n\n1,2,3\n", want: `{"reason":"row_width","row":4}`},
		"other encoding": {text: "pre\xe7o\n1\n", want: `{"reason":"encoding"}`},
		"open quote":     {text: "a\n1\n\"2\n3\n4", want: `{"reason":"unclosed_quote","row":3}`},
		"rows":           {text: "a\n" + strings.Repeat("1\n", 1001), want: `{"reason":"too_many_rows","rows":1000,"limit":1000}`},
		"columns":        {text: strings.Repeat("a,", 50) + "a\n", want: `{"reason":"too_many_columns","columns":51,"limit":50}`},
		"type":           {"a,b\n1,2\n1,x\n", `{"reason":"type_mismatch","row":3,"column":"b","type":"integer"}`, []intake.Type{intake.Text, intake.Integer}},
		"types":          {"a,b\n1,2\n", `{"reason":"invalid_types"}`, []intake.Type{intake.Text}},
	} {
		if _, err := review([]byte(c.text), intake.CSV, "", c.types...); reason(err) != c.want {
			t.Errorf("%s: got %s", name, reason(err))
		}
	}
	r, err := review([]byte("a,b\n1,2\n"), intake.CSV, "", intake.Text, intake.Real)
	if err != nil || fmt.Sprintf("%#v", cells(t, r)[0]) != `[]interface {}{"1", 2}` {
		t.Errorf("with types: %v, %v", r, err)
	}
}

const (
	parts = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
		<Relationship Id="a" Type="x/worksheet" Target="worksheets/one.xml"/><Relationship Id="b" Type="x/worksheet" Target="/xl/worksheets/two.xml"/>
		<Relationship Id="c" Type="x/chartsheet" Target="chartsheets/c.xml"/>
		<Relationship Id="d" Type="x/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="e" Type="x/styles" Target="styles.xml"/></Relationships>`
	names = `<workbook xmlns="m" xmlns:r="x"><workbookPr/><sheets>
		<sheet name="One" sheetId="1" r:id="a"/><sheet name="Chart" sheetId="3" r:id="c"/><sheet name="Two" sheetId="2" r:id="b"/></sheets></workbook>`
	texts = `<sst><si><t>name</t></si><si><r><t>A</t></r><r><rPr/><t>na</t></r><rPh><t>said</t></rPh></si><si><t>one_x000A_two</t></si><si/></sst>`
	looks = `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="[$-416]dd/mm/yyyy;@"/><numFmt numFmtId="165" formatCode="[h]:mm"/>
		<numFmt numFmtId="166" formatCode="0.00&quot; days&quot;"/></numFmts><cellStyleXfs><xf numFmtId="14"/></cellStyleXfs>
		<cellXfs><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="164"/><xf numFmtId="165"/><xf numFmtId="166"/><xf numFmtId="22"/></cellXfs></styleSheet>`
)

// packed is a workbook with these rows in its first sheet. A change replaces a part of it,
// and takes it away when it is empty.
func packed(t *testing.T, rows string, changes ...string) []byte {
	t.Helper()
	contents := map[string]string{
		"xl/_rels/workbook.xml.rels": parts, "xl/workbook.xml": names, "xl/sharedStrings.xml": texts, "xl/styles.xml": looks,
		"xl/worksheets/one.xml": "<worksheet><sheetData>" + rows + "</sheetData></worksheet>",
		"xl/worksheets/two.xml": `<worksheet><sheetData><row><c t="inlineStr"><is><t>other</t></is></c></row></sheetData></worksheet>`,
	}
	for i := 0; i+1 < len(changes); i += 2 {
		contents[changes[i]] = changes[i+1]
	}
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for name, content := range contents {
		if content == "" {
			continue
		}
		file, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		file.Write([]byte(content))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

const header = `<row r="2"><c r="A2" t="s"><v>0</v></c><c r="B2" t="inlineStr"><is><t>v</t></is></c><c r="D2" s="1"/></row>`

func TestTheCellsOfAWorkbook(t *testing.T) {
	for cell, want := range map[string]string{
		`t="s"><v>1</v>`:                   "Ana",
		`t="s"><v>2</v>`:                   "one\ntwo",
		`t="s"><v>3</v>`:                   "",
		`t="b"><v>1</v>`:                   "true",
		`t="b"><v>0</v>`:                   "false",
		`t="str"><f>A1</f><v>x</v>`:        "x",
		`t="str"><f>""</f><v></v>`:         "",
		`t="d"><v>2026-01-31T00:00:00</v>`: "2026-01-31",
		`><v>10.5</v>`:                     "10.5",
		`><f>1+1</f><v>2</v>`:              "2",
		`><v>0.30000000000000004</v>`:      "0.3",
		`><v>1.5E-9</v>`:                   "1.5e-09",
		`><v>123456789012</v>`:             "123456789012",
		`s="1"><v>46053</v>`:               "2026-01-31",
		`s="2"><v>46053</v>`:               "2026-01-31",
		`s="5"><v>46053.75</v>`:            "2026-01-31 18:00:00",
		`s="1"><v>1</v>`:                   "1900-01-01",
		`s="1"><v>61</v>`:                  "1900-03-01",
		`s="3"><v>1.5</v>`:                 "36:00:00",
		`s="3"><v>5.0208333333333</v>`:     "120:30:00",
		`s="4"><v>3</v>`:                   "3",
		`s="1"><v>-4</v>`:                  "-4",
		`s="1"/`:                           "",
	} {
		closing := "</c>"
		if strings.HasSuffix(cell, "/") {
			cell, closing = strings.TrimSuffix(cell, "/")+">", "</c>"
		}
		cell = strings.TrimSuffix(cell, ">>")
		r, err := review(packed(t, header+`<row r="5"><c r="A5"><v>1</v></c><c r="B5" `+cell+closing+`</row>`), intake.XLSX, "")
		if err != nil {
			t.Errorf("%s: %s", cell, reason(err))
			continue
		}
		if got := r.Sample[0][1]; got != want || fmt.Sprint(r.Headers) != "[name v]" {
			t.Errorf("%s: got %q under %q", cell, got, r.Headers)
		}
	}

	later := strings.Replace(names, "<workbookPr/>", `<workbookPr date1904="1"/>`, 1)
	r, err := review(packed(t, header+`<row><c/><c s="1"><v>44591</v></c></row>`, "xl/workbook.xml", later), intake.XLSX, "One")
	if err != nil || r.Sample[0][1] != "2026-01-31" {
		t.Errorf("since 1904: %v %v", r, reason(err))
	}
}

func TestTheSheetsOfAWorkbook(t *testing.T) {
	file := packed(t, header+`<row r="3"/><row r="4"><c r="B4"><f>1</f><v>7</v></c></row>`)
	book, err := intake.Open(context.Background(), bytes.NewReader(file), int64(len(file)), intake.XLSX, limits)
	if err != nil || !slices.Equal(book.Sheets(), []string{"One", "Two"}) {
		t.Fatalf("got %v, %v", book, err)
	}
	r, err := book.Review(context.Background(), "", nil)
	if err != nil || r.Sheet != "One" || r.Rows != 1 || r.Formulas != 1 || fmt.Sprint(cells(t, r)) != "[[<nil> 7]]" {
		t.Errorf("got %+v, %v", r, err)
	}
	if r, err = book.Review(context.Background(), "Two", nil); err != nil || r.Headers[0] != "other" || r.Rows != 0 {
		t.Errorf("got %+v, %v", r, err)
	}
	if _, err := book.Review(context.Background(), "Chart", nil); reason(err) != `{"reason":"sheet_missing"}` {
		t.Errorf("a chart: %v", reason(err))
	}
}

func TestWhatThisProductWritesCanBeReadBack(t *testing.T) {
	table, _ := sheet.Tabulate(&block.Table{}, nil)
	table.Name, table.Headers = "Sales", []string{"name", "total"}
	table.Rows = [][]sheet.Cell{{{Value: "=1+1"}, {Value: 10.5}}, {{Value: "a_x000A_b"}, {Value: int64(3)}}}
	r, err := review(sheet.Workbook([]sheet.Table{table}), intake.XLSX, "Sales")
	if err != nil || fmt.Sprint(cells(t, r)) != "[[=1+1 10.5] [a_x000A_b 3]]" {
		t.Errorf("got %v, %v", r, reason(err))
	}
}

func TestWhatAWorkbookIsRefusedFor(t *testing.T) {
	row := func(cell string) string { return header + `<row r="9"><c r="B9" ` + cell + `</c></row>` }
	many := `<workbook xmlns:r="x"><sheets>` + strings.Repeat(`<sheet name="n" r:id="a"/>`, 101) + "</sheets></workbook>"
	for name, c := range map[string]struct {
		file []byte
		want string
	}{
		"not a workbook":    {[]byte("a,b\n1,2\n"), `{"reason":"invalid_file"}`},
		"another archive":   {packed(t, "", "xl/workbook.xml", ""), `{"reason":"invalid_file"}`},
		"another place":     {packed(t, "", "../outside.xml", "a"), `{"reason":"invalid_file"}`},
		"no sheet":          {packed(t, "", "xl/worksheets/one.xml", ""), `{"reason":"invalid_file"}`},
		"cut":               {packed(t, "", "xl/worksheets/one.xml", "<worksheet><sheetData>"+header), `{"reason":"invalid_file"}`},
		"entities":          {packed(t, "", "xl/worksheets/one.xml", `<!DOCTYPE x [<!ENTITY a "b">]><worksheet/>`), `{"reason":"invalid_file"}`},
		"empty":             {packed(t, ""), `{"reason":"empty"}`},
		"error":             {packed(t, row(`t="e"><v>#DIV/0!</v>`)), `{"reason":"cell_error","row":9}`},
		"no result":         {packed(t, row(`><f>1+1</f>`)), `{"reason":"formula_uncalculated","row":9}`},
		"empty result":      {packed(t, row(`><f>1+1</f><v></v>`)), `{"reason":"formula_uncalculated","row":9}`},
		"text not worked":   {packed(t, row(`t="str"><f>A1</f>`)), `{"reason":"formula_uncalculated","row":9}`},
		"unknown kind":      {packed(t, row(`t="z"><v>1</v>`)), `{"reason":"unsupported_cell","row":9}`},
		"not a number":      {packed(t, row(`><v>NaN</v>`)), `{"reason":"unsupported_cell","row":9}`},
		"no such text":      {packed(t, row(`t="s"><v>99</v>`)), `{"reason":"invalid_file","row":9}`},
		"beyond the last":   {packed(t, header+`<row><c r="XFE3"><v>1</v></c></row>`), `{"reason":"invalid_file"}`},
		"twice":             {packed(t, header+`<row><c r="B3"><v>1</v></c><c r="B3"><v>1</v></c></row>`), `{"reason":"invalid_file"}`},
		"rows out of order": {packed(t, header+`<row r="2"/>`), `{"reason":"invalid_file"}`},
		"wide":              {packed(t, header+`<row r="3"><c r="C3"><v>1</v></c></row>`), `{"reason":"row_width","row":3}`},
		"far away":          {packed(t, header+`<row r="3"><c r="AY3" t="str"><v> </v></c></row>`), `{"reason":"too_many_columns","columns":51,"limit":50}`},
		"not so far":        {packed(t, header+`<row r="3"><c r="AX3" t="str"><v> </v></c></row>`), "<nil>"},
		"many sheets":       {packed(t, "", "xl/workbook.xml", many), `{"reason":"too_many_sheets"}`},
		"one text, often": {packed(t, header+strings.Repeat(`<row><c t="s"><v>0</v></c></row>`, 100),
			"xl/sharedStrings.xml", "<sst><si><t>"+strings.Repeat("a", 20<<10)+"</t></si></sst>"), `{"reason":"archive_too_large"}`},
		"texts linked twice": {packed(t, "", "xl/_rels/workbook.xml.rels", linked("sharedStrings", "sharedStrings.xml")), `{"reason":"invalid_file"}`},
		"looks linked twice": {packed(t, "", "xl/_rels/workbook.xml.rels", linked("styles", "/xl/styles.xml")), `{"reason":"invalid_file"}`},
		"large":              {packed(t, "", "xl/media/a", strings.Repeat("0", 1<<20)), `{"reason":"archive_too_large"}`},
	} {
		if _, err := review(c.file, intake.XLSX, ""); reason(err) != c.want {
			t.Errorf("%s: got %s", name, reason(err))
		}
	}
}

func linked(kind, target string) string {
	return strings.Replace(parts, "</Relationships>", `<Relationship Id="again" Type="x/`+kind+`" Target="`+target+`"/></Relationships>`, 1)
}

// Styles share a format, and the format can be long.
func TestAFormatIsReadOnce(t *testing.T) {
	styles := `<styleSheet><numFmts><numFmt numFmtId="170" formatCode="` + strings.Repeat("0", 300<<10) + `yyyy"/></numFmts><cellXfs>` +
		strings.Repeat(`<xf numFmtId="170"/>`, 10_000) + `</cellXfs></styleSheet>`
	file := packed(t, header+`<row r="3"><c r="B3" s="9999"><v>46053</v></c></row>`, "xl/styles.xml", styles)
	start := time.Now()
	r, err := review(file, intake.XLSX, "")
	if err != nil || r.Sample[0][1] != "2026-01-31" {
		t.Errorf("got %v, %v", r, reason(err))
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
}

// leaving is a file whose reader goes away after some reads.
type leaving struct {
	io.ReaderAt
	left  int
	leave func()
}

func (l *leaving) ReadAt(p []byte, at int64) (int, error) {
	if l.left--; l.left == 0 {
		l.leave()
	}

	return l.ReaderAt.ReadAt(p, at)
}

func TestNobodyIsWaiting(t *testing.T) {
	noise := make([]byte, 200<<10)
	random := rand.New(rand.NewPCG(1, 1))
	for i := range noise {
		noise[i] = 'a' + byte(random.IntN(26))
	}
	large := intake.Limits{Rows: 1 << 20, Columns: 50, Expanded: 1 << 24}
	rows := strings.Repeat(`<row><c t="str"><v>`+string(noise[:100])+`</v></c></row>`, 5000)
	for name, c := range map[string]struct {
		file   []byte
		format intake.Format
	}{
		"csv":   {bytes.Repeat([]byte("name,total\n"), 50_000), intake.CSV},
		"texts": {packed(t, header, "xl/sharedStrings.xml", "<sst><si><t>"+string(noise)+"</t></si></sst>"), intake.XLSX},
		"sheet": {packed(t, header+rows+"<row><c t=\"str\"><v>"+string(noise)+"</v></c></row>"), intake.XLSX},
	} {
		read := func(leaveAfter int) (int, error) {
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			file := &leaving{bytes.NewReader(c.file), leaveAfter, leave}
			book, err := intake.Open(ctx, file, int64(len(c.file)), c.format, large)
			if err != nil {
				return leaveAfter - file.left, err
			}
			r, err := book.Review(ctx, "", nil)
			if err != nil {
				return leaveAfter - file.left, err
			}
			for _, err = range r.Cells(ctx) {
			}

			return leaveAfter - file.left, err
		}
		all, err := read(1 << 30)
		if err != nil {
			t.Fatal(name, err)
		}
		for after := 1; after <= all; after += 1 + all/20 {
			reads, err := read(after)
			// The archive reads its list of files before anything else.
			if reads > after+8 || after < all-2 && !errors.Is(err, context.Canceled) {
				t.Errorf("%s: left after %d of %d reads, went on to %d: %v", name, after, all, reads, err)
			}
		}
	}
}

// The size of each part is written by whoever made the file.
func TestAWorkbookThatLiesAboutItsSize(t *testing.T) {
	file := packed(t, "", "xl/worksheets/one.xml", "<worksheet>"+strings.Repeat(" ", 3<<20)+"</worksheet>")
	size := []byte{0, 0, 0, 0}
	real := uint32(3<<20 + len("<worksheet></worksheet>"))
	for i := range size {
		size[i] = byte(real >> (8 * i))
	}
	if bytes.Count(file, size) == 0 {
		t.Fatal("the file does not say its size")
	}
	lying := bytes.ReplaceAll(file, size, []byte{1, 1, 0, 0})
	if _, err := review(lying, intake.XLSX, ""); !strings.Contains(reason(err), "invalid_file") && !strings.Contains(reason(err), "archive_too_large") {
		t.Errorf("got %s", reason(err))
	}
	if _, err := review(file, intake.XLSX, ""); reason(err) != `{"reason":"archive_too_large"}` {
		t.Errorf("honest: got %s", reason(err))
	}
}
