package intake_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"app/engine/intake"
)

// The file was made by another program, with Python and xlwt.
func TestAnOldWorkbook(t *testing.T) {
	file, err := os.ReadFile("testdata/old.xls")
	if err != nil {
		t.Fatal(err)
	}
	r, err := review(file, intake.XLS, "")
	if err != nil {
		t.Fatal(reason(err))
	}
	if got := fmt.Sprint(r.Headers); got != "[Produto Qtd Preço Dia Hora Momento Pago]" {
		t.Errorf("headers %s", got)
	}
	if got := fmt.Sprint(r.Types); got != "[text integer real date text date text]" {
		t.Errorf("types %s", got)
	}
	if got := fmt.Sprint(cells(t, r)); got != "[[Café 12 1234.56 2026-12-31 10:20:30 2026-01-05 23:59:00 true] [日本 😀 -3 0.01 <nil> <nil> <nil> false]]" {
		t.Errorf("cells %s", got)
	}
	if other, err := review(file, intake.XLS, "Outra"); err != nil || other.Headers[0] != "só" {
		t.Errorf("%v, %v", other, err)
	}
	if _, err := review(file, intake.XLS, "Erro"); reason(err) != `{"reason":"cell_error","row":2}` {
		t.Error(reason(err))
	}
}

// Whatever a file says about where things are, reading it ends, and with a refusal.
func TestABrokenOldWorkbook(t *testing.T) {
	file, err := os.ReadFile("testdata/old.xls")
	if err != nil {
		t.Fatal(err)
	}
	read := func(content []byte) error {
		r, err := review(content, intake.XLS, "")
		if err != nil {
			return err
		}
		for _, err := range r.Cells(t.Context()) {
			if err != nil {
				return err
			}
		}

		return nil
	}
	for size := 0; size < len(file); size += 97 {
		if read(file[:size]) == nil {
			t.Errorf("it was read with %d bytes", size)
		}
	}
	for at := 0; at < len(file); at++ {
		for _, value := range []byte{0, 1, 0x7f, 0xff} {
			changed := slices.Clone(file)
			changed[at] = value
			read(changed)
		}
	}
	// A chain of sectors that goes back to its beginning.
	loop := slices.Clone(file)
	first := binary.LittleEndian.Uint32(loop[0x4c:])
	for i := range 128 {
		binary.LittleEndian.PutUint32(loop[int(first+1)*512+4*i:], uint32(i))
	}
	if read(loop) == nil {
		t.Error("a chain without an end was read")
	}
}

func openDocument(t testing.TB, rows string, more ...string) []byte {
	t.Helper()
	parts := []string{
		"META-INF/manifest.xml", `<m:manifest xmlns:m="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"/>`,
		"content.xml", `<o:document-content xmlns:o="urn:o" xmlns:t="urn:t" xmlns:x="urn:x"><o:body><o:spreadsheet>` + rows + `</o:spreadsheet></o:body></o:document-content>`,
	}
	for i := 0; i < len(more); i += 2 {
		if at := slices.Index(parts, more[i]); at >= 0 {
			parts[at+1] = more[i+1]
		} else {
			parts = append(parts, more[i], more[i+1])
		}
	}
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		file, err := archive.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		file.Write([]byte(parts[i+1]))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

const documentHeader = `<t:table t:name="One"><t:table-row><t:table-cell o:value-type="string"><x:p>a</x:p></t:table-cell>` +
	`<t:table-cell o:value-type="string"><x:p>b</x:p></t:table-cell></t:table-row>`

func TestTheCellsOfAnOpenDocument(t *testing.T) {
	for name, c := range map[string]struct{ row, cells string }{
		"kinds": {`<t:table-cell o:value-type="currency" o:value="1234.5"><x:p>R$ 1.234,50</x:p></t:table-cell><t:table-cell o:value-type="date" o:date-value="2026-12-31T10:20:30.5"/>`,
			"[[1234.5 2026-12-31 10:20:30]]"},
		"a day, and hours": {`<t:table-cell o:value-type="date" o:date-value="2026-12-31"/><t:table-cell o:value-type="time" o:time-value="PT26H03M04S"/>`,
			"[[2026-12-31 26:03:04]]"},
		"spaces and lines": {`<t:table-cell o:value-type="string"><x:p>x<x:s x:c="3"/>y</x:p><x:p><x:span>z</x:span></x:p></t:table-cell><t:table-cell/>`,
			"[[x   y\nz <nil>]]"},
		"the note of a cell is not in it": {`<t:table-cell o:value-type="string"><o:annotation><x:p>a note</x:p></o:annotation><x:p>x</x:p></t:table-cell><t:table-cell/>`,
			"[[x <nil>]]"},
		"the same twice":            {`<t:table-cell t:number-columns-repeated="2" o:value-type="float" o:value="7"/>`, "[[7 7]]"},
		"blank until the end":       {`<t:table-cell o:value-type="float" o:value="1"/><t:table-cell t:number-columns-repeated="16383"/>`, "[[1 <nil>]]"},
		"a cell under a merged one": {`<t:table-cell o:value-type="float" o:value="1"/><t:covered-table-cell/>`, "[[1 <nil>]]"},
	} {
		r, err := review(openDocument(t, documentHeader+`<t:table-row>`+c.row+`</t:table-row></t:table>`), intake.ODS, "")
		if err != nil {
			t.Errorf("%s: %s", name, reason(err))

			continue
		}
		if got := fmt.Sprint(cells(t, r)); got != c.cells {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTheRowsOfAnOpenDocument(t *testing.T) {
	one := `<t:table-cell o:value-type="float" o:value="1"/>`
	file := openDocument(t, documentHeader+
		`<t:table-row t:number-rows-repeated="2"><t:table-cell/></t:table-row>`+
		`<t:table-row t:number-rows-repeated="3">`+one+`</t:table-row>`+
		`<t:table-row t:number-rows-repeated="1048000"><t:table-cell t:number-columns-repeated="16384"/></t:table-row></t:table>`+
		`<t:table t:name="Two"><t:table-row><t:table-cell o:value-type="string"><x:p>c</x:p></t:table-cell></t:table-row></t:table>`)
	r, err := review(file, intake.ODS, "")
	if err != nil {
		t.Fatal(reason(err))
	}
	if got := fmt.Sprint(cells(t, r)); got != "[[1 <nil>] [1 <nil>] [1 <nil>]]" {
		t.Error(got)
	}
	if two, err := review(file, intake.ODS, "Two"); err != nil || fmt.Sprint(two.Headers) != "[c]" {
		t.Errorf("%v, %v", two, err)
	}
}

func TestWhatAnOpenDocumentIsRefusedFor(t *testing.T) {
	many := func(attributes string) string {
		return documentHeader + `<t:table-row ` + attributes + `><t:table-cell o:value-type="float" o:value="1"/></t:table-row></t:table>`
	}
	for name, c := range map[string]struct {
		file   []byte
		reason string
	}{
		"password": {openDocument(t, "", "META-INF/manifest.xml", `<m:manifest xmlns:m="urn:m"><m:file-entry><m:encryption-data/></m:file-entry></m:manifest>`), `{"reason":"password"}`},
		// One line of the file would be a million of the table.
		"many rows": {openDocument(t, many(`t:number-rows-repeated="1000000"`)), `{"reason":"too_many_rows","rows":1000,"limit":1000}`},
		"many columns": {openDocument(t, documentHeader+`<t:table-row><t:table-cell t:number-columns-repeated="1000000" o:value-type="float" o:value="1"/></t:table-row></t:table>`),
			`{"reason":"too_many_columns","columns":1000000,"limit":50}`},
		"an error": {openDocument(t, documentHeader+`<t:table-row><t:table-cell xmlns:c="urn:c" o:value-type="string" c:value-type="error"><x:p>#DIV/0!</x:p></t:table-cell></t:table-row></t:table>`),
			`{"reason":"cell_error","row":2}`},
		"a type of its own": {openDocument(t, "", "content.xml", `<!DOCTYPE a [<!ENTITY b "c">]><a>&b;</a>`), `{"reason":"invalid_file"}`},
		"too large":         {openDocument(t, strings.Repeat(" ", 2<<20)), `{"reason":"archive_too_large"}`},
		"no sheets":         {openDocument(t, ""), `{"reason":"sheet_missing"}`},
		"not an archive":    {[]byte("a,b\n1,2"), `{"reason":"invalid_file"}`},
	} {
		if _, err := review(c.file, intake.ODS, ""); reason(err) != c.reason {
			t.Errorf("%s: %s", name, reason(err))
		}
	}
}

// The list of sectors has a list of its own, and here it says the same ones without end. Reading them
// all would take gigabytes.
func TestAWorkbookThatRepeatsItself(t *testing.T) {
	const size = 4096
	file := make([]byte, 8<<20)
	for i := range file {
		file[i] = 0xff
	}
	binary.LittleEndian.PutUint64(file, 0xe11ab1a1e011cfd0)
	binary.LittleEndian.PutUint16(file[0x1e:], 12)
	binary.LittleEndian.PutUint32(file[0x44:], 0)
	for sector := range len(file)/size - 2 {
		at := (sector + 1) * size
		for i := range size/4 - 1 {
			binary.LittleEndian.PutUint32(file[at+4*i:], uint32(1000))
		}
		binary.LittleEndian.PutUint32(file[at+size-4:], uint32(sector+1))
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := review(file, intake.XLS, "")
	runtime.ReadMemStats(&after)
	if reason(err) != `{"reason":"invalid_file"}` {
		t.Error(reason(err))
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 4*uint64(len(file)) {
		t.Errorf("it took %d bytes for a file of %d", took, len(file))
	}
}

func readAll(t *testing.T, content []byte, format intake.Format) {
	r, err := review(content, format, "")
	if err != nil {
		return
	}
	for _, err := range r.Cells(t.Context()) {
		if err != nil {
			return
		}
	}
}

func FuzzOldBook(f *testing.F) {
	file, err := os.ReadFile("testdata/old.xls")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(file)
	f.Fuzz(func(t *testing.T, content []byte) { readAll(t, content, intake.XLS) })
}

// The content is what is random: an archive has a sum of each part, which random bytes never get right.
func FuzzDocument(f *testing.F) {
	f.Add(documentHeader + `<t:table-row t:number-rows-repeated="2"><t:table-cell o:value-type="date" o:date-value="2026-12-31"/><t:covered-table-cell/></t:table-row></t:table>`)
	f.Add(documentHeader + `<t:table-row><t:table-cell o:value-type="string" t:number-columns-repeated="3"><x:p>x<x:s x:c="3"/>y</x:p></t:table-cell></t:table-row></t:table>`)
	f.Fuzz(func(t *testing.T, content string) { readAll(t, openDocument(t, content), intake.ODS) })
}
