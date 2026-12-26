package sheet_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"app/engine/intake"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/sheet"
)

func written(t *testing.T, format sheet.Format, reader *locale.Locale, headers []string, rows ...[]sheet.Cell) []byte {
	t.Helper()
	var b bytes.Buffer
	to := sheet.NewWriter(&b, format, "Sales: 1/2", reader)
	if err := to.Header(headers); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err := to.Row(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

func readAgain(t *testing.T, format sheet.Format, file []byte) (*intake.Review, [][]string) {
	t.Helper()
	book, err := intake.Open(t.Context(), bytes.NewReader(file), int64(len(file)), intake.Format(format), intake.Limits{Rows: 1e6, Columns: 300, Expanded: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	review, err := book.Review(t.Context(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for cells, err := range review.Cells(context.Background()) {
		if err != nil {
			t.Fatal(err)
		}
		row := make([]string, len(cells))
		for i, cell := range cells {
			row[i] = sheet.Cell{Value: cell}.String()
		}
		rows = append(rows, row)
	}

	return review, rows
}

// What is written in each kind of workbook is read again as it was.
func TestAWorkbookIsReadAsItWasWritten(t *testing.T) {
	long := strings.Repeat("ação 😀 ", 1500) + "end"
	money := &model.Format{Kind: "currency", Currency: "BRL"}
	rows := [][]sheet.Cell{
		{{Value: "=1+1"}, {Value: int64(7)}, {Value: 1234.56, Format: money}, {Value: "2026-12-31"}},
		{{Value: `<b>"a" & 'b'</b>`}, {Value: -2.5}, {}, {Value: "x\ny  z\tw"}},
		{{Value: long}, {Value: 0.1}, {Value: 1e10, Format: money}, {}},
	}
	want := [][]string{
		{"=1+1", "7", "1234.56", "2026-12-31"}, {`<b>"a" & 'b'</b>`, "-2.5", "", "x\ny  z\tw"}, {long, "0.1", "10000000000", ""},
	}
	reader := locale.Of("pt-BR")
	for _, format := range []sheet.Format{sheet.XLSX, sheet.XLS, sheet.ODS} {
		for _, who := range []*locale.Locale{nil, &reader} {
			review, got := readAgain(t, format, written(t, format, who, []string{"Name", "Número", "Total", "Day"}, rows...))
			if !reflect.DeepEqual(review.Headers, []string{"Name", "Número", "Total", "Day"}) || review.Sheet != "Sales 1 2" {
				t.Errorf("%s: %q in %q", format, review.Headers, review.Sheet)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s\ngot  %.300q\nwant %.300q", format, got, want)
			}
		}
	}
}

// The texts of an old workbook go on from one record to the next, and its list of sectors has a
// list of its own when the file is large.
func TestALargeOldWorkbook(t *testing.T) {
	var rows [][]sheet.Cell
	for i := range 60000 {
		rows = append(rows, []sheet.Cell{{Value: int64(i)}, {Value: strings.Repeat(string(rune('a'+i%26)), 1+i%90) + string(rune(0x4e00+i%5000))}})
	}
	file := written(t, sheet.XLS, nil, []string{"n", "text"}, rows...)
	if len(file) < 109*128*512 {
		t.Fatalf("%d bytes do not need a second list", len(file))
	}
	_, got := readAgain(t, sheet.XLS, file)
	if len(got) != len(rows) {
		t.Fatalf("%d rows", len(got))
	}
	for i, row := range got {
		if row[1] != rows[i][1].Value {
			t.Fatalf("row %d: %q", i, row)
		}
	}
}

func TestAnOldWorkbookGoesOnInAnotherSheet(t *testing.T) {
	rows := make([][]sheet.Cell, sheet.OldLines+10)
	for i := range rows {
		rows[i] = []sheet.Cell{{Value: int64(i)}}
	}
	file := written(t, sheet.XLS, nil, []string{"n"}, rows...)
	book, err := intake.Open(t.Context(), bytes.NewReader(file), int64(len(file)), intake.XLS, intake.Limits{Rows: 1e6, Columns: 300, Expanded: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if got := book.Sheets(); !reflect.DeepEqual(got, []string{"Sales 1 2", "Sales 1 2 (2)"}) {
		t.Errorf("%q", got)
	}
	if second, err := book.Review(t.Context(), "Sales 1 2 (2)", nil); err != nil || second.Rows != 11 || second.Headers[0] != "n" {
		t.Errorf("%+v, %v", second, err)
	}
	if sheet.NewWriter(io.Discard, sheet.XLS, "x", nil).Row(make([]sheet.Cell, sheet.OldColumns+1)) == nil {
		t.Error("a column that Excel does not open")
	}
}

func TestTheFirstPartOfADocumentSaysWhatItIs(t *testing.T) {
	file := written(t, sheet.ODS, nil, []string{"a"})
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	if first := archive.File[0]; first.Name != "mimetype" || first.Method != zip.Store {
		t.Errorf("%+v", first)
	}
	if !bytes.HasPrefix(file[30:], []byte("mimetypeapplication/vnd.oasis.opendocument.spreadsheet")) {
		t.Errorf("%q", file[:100])
	}
}

func TestNothingInARichTextIsAnOrder(t *testing.T) {
	reader := locale.Of("pt-BR")
	file := string(written(t, sheet.RTF, &reader, []string{"Nome", "Total"},
		[]sheet.Cell{{Value: `{\field{\*\fldinst INCLUDETEXT "/etc/passwd"}} ção 😀`}, {Value: 1234.5, Format: &model.Format{Kind: "currency", Currency: "BRL"}}}))
	if strings.Contains(file, `{\field`) || !strings.Contains(file, `\{\\field\{\\*\\fldinst`) {
		t.Error(file)
	}
	if !strings.Contains(file, `\u231?\u227?o \u-10179?\u-8704?`) || !strings.Contains(file, "1.234,50") {
		t.Error(file)
	}
	// The Mac has a program that reads it.
	program, err := exec.LookPath("textutil")
	if err != nil {
		t.Skip("needs textutil")
	}
	at := filepath.Join(t.TempDir(), "a.rtf")
	if err := os.WriteFile(at, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	text, err := exec.Command(program, "-convert", "txt", "-stdout", at).Output()
	if err != nil || !strings.Contains(string(text), `{\field{\*\fldinst INCLUDETEXT "/etc/passwd"}} ção 😀`) {
		t.Errorf("%s, %v", text, err)
	}
}
