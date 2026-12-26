package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"app/engine/block"
	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

func draw(t *testing.T, kind widget.Type, columns string, rows ...[]any) block.Block {
	t.Helper()
	data := block.Data{Rows: rows}
	for name := range strings.FieldsSeq(columns) {
		name, of, typed := strings.Cut(name, ":")
		if !typed {
			of = "number"
		}
		data.Columns = append(data.Columns, block.Column{Name: name, Type: result.Type(of)})
	}
	b, err := block.Build(data, block.Spec{Type: kind})
	if err != nil {
		t.Fatal(err)
	}

	return b
}

// csv is shorter to read than cells.
func csv(table Table) string {
	return strings.TrimPrefix(string(Text(table)), "\ufeff")
}

func TestTabulate(t *testing.T) {
	list := &block.List{Items: []block.ListItem{{Title: "BR", Sub: "x", Right: "5"}, {Title: "DE"}}}
	gauge := &block.Gauge{Label: "Sales", Unit: "BRL", Value: 3, Max: 10}
	goal := *gauge
	goal.Goal = &widget.Goal{From: "2026-01-01", To: "2026-01-31", Target: 10}
	for name, c := range map[string]struct {
		block block.Block
		want  string
	}{
		"table":    {draw(t, widget.Table, "country:string n", []any{"BR", 200.5}, []any{"JP", nil}), "country,n\r\nBR,200.5\r\nJP,\r\n"},
		"kpis":     {draw(t, widget.KPIs, "a b", []any{int64(1200), nil}), "a,1200\r\nb,\r\n"},
		"compared": {&block.KPIs{Items: []block.KPI{{Label: "a", Value: "3", Comparisons: []block.Comparison{{Label: "last", Value: "2"}, {Label: "none"}}}}}, "a,3\r\na: last,2\r\na: none,\r\n"},
		"bar":      {draw(t, widget.Bar, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"donut":    {draw(t, widget.Donut, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"stages":   {draw(t, widget.Stages, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"progress": {&block.Progress{Items: []block.ProgressItem{{Label: "a", Value: 3, Max: new(10.0)}, {Label: "b", Value: 4}}}, ",,max\r\na,3,10\r\nb,4,\r\n"},
		"gauge":    {gauge, ",BRL,max\r\nSales,3,10\r\n"},
		"goal":     {&goal, ",BRL,max,from,to\r\nSales,3,10,2026-01-01,2026-01-31\r\n"},
		// PHP wrote zero where there was nothing.
		"line": {draw(t, widget.Line, "m:string a b", []any{"Jan", int64(10), int64(4)}, []any{"Feb", int64(20), nil}), ",a,b\r\nJan,10,4\r\nFeb,20,\r\n"},
		"bars": {draw(t, widget.Bars, "m:string a b", []any{"Jan", int64(10), int64(4)}), ",a,b\r\nJan,10,4\r\n"},
		// PHP had nothing for these three.
		"combo":   {draw(t, widget.Combo, "m:string a b", []any{"Jan", int64(10), nil}), ",a,b\r\nJan,10,\r\n"},
		"trend":   {draw(t, widget.Trend, "d:date n", []any{"2026-01-01", int64(10)}, []any{"2026-01-02", nil}), "2026-01-01,10\r\n2026-01-02,\r\n"},
		"scatter": {draw(t, widget.Scatter, "x y", []any{int64(1), 2.5}), ",x,y\r\n#1,1,2.5\r\n"},
		"list":    {list, "BR,x,5\r\nDE,,\r\n"},
	} {
		table, ok := Tabulate(c.block)
		if got := csv(table); !ok || got != c.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
	for _, b := range []block.Block{nil, block.NoResults()} {
		if table, ok := Tabulate(b); ok {
			t.Errorf("%T gave %+v", b, table)
		}
	}
}

func TestTabulatePivot(t *testing.T) {
	none := block.Cell(math.NaN())
	b := &block.Pivot{
		RowFields: []string{"Country", "City"}, RowHeaders: [][]string{{"BR", "SP"}, {"DE", ""}}, ColHeaders: [][]string{{"2026", "Q1"}, {"2026", "Q2"}},
		Measures: []block.Measure{{Label: "Sales"}}, Cells: [][]block.Cell{{10, 20}, {5, none}},
		RowTotals: [][]block.Cell{{30}, {5}}, ColTotals: []block.Cell{15, 20}, GrandTotal: []block.Cell{35},
		RowSubtotals: []block.Subtotal{{Path: []string{"BR"}, Cells: []block.Cell{10, 20}, Total: []block.Cell{30}}},
	}
	table, _ := Tabulate(b)
	if got := csv(table); got != "Country,City,2026 / Q1,2026 / Q2,Total\r\nBR,SP,10,20,30\r\nDE,,5,,5\r\nTotal,,15,20,35\r\n" {
		t.Errorf("got %q", got)
	}

	b = &block.Pivot{
		RowFields: []string{"Country"}, RowHeaders: [][]string{{"BR"}}, ColHeaders: [][]string{{"Q1"}},
		Measures: []block.Measure{{Label: "Sales"}, {Label: "Orders"}}, Cells: [][]block.Cell{{10, 2}}, RowTotals: [][]block.Cell{{10, 2}},
	}
	table, _ = Tabulate(b)
	if got := csv(table); got != "Country,Q1 — Sales,Q1 — Orders,Total — Sales,Total — Orders\r\nBR,10,2,10,2\r\n" {
		t.Errorf("got %q", got)
	}
}

func TestNumbersWrittenAsText(t *testing.T) {
	for value, want := range map[string]any{
		"1200": 1200.0, "-0.5": -0.5, "0": 0.0, "1e+20": 1e20, "": nil,
		"0123": "0123", "+5": "+5", "1E5": "1E5", " 1": " 1", "1.": "1.", "12345678901234567": "12345678901234567",
	} {
		if got := plain(value); got != want {
			t.Errorf("%q: got %v", value, got)
		}
	}
}

func TestText(t *testing.T) {
	table := Table{Headers: []string{"a", "=b"}, Rows: [][]Cell{
		{{Value: "x,y"}, {Value: `say "hi"`}},
		{{Value: "line\nbreak"}, {Value: int64(-5)}},
		{{Value: -0.5}, {Value: "-5"}},
		// PHP let these run on the machine of whoever opened the file.
		{{Value: "=1+1"}, {Value: "+55 11 5555"}},
		{{Value: "-1+cmd|' /C calc'!A0"}, {Value: "@SUM(A1)"}},
		{{Value: "\t=1"}, {Value: "\r=1"}},
		{{Value: "＝1+1"}, {Value: "a=1"}},
	}}
	want := "\ufeffa,'=b\r\n\"x,y\",\"say \"\"hi\"\"\"\r\n\"line\nbreak\",-5\r\n-0.5,-5\r\n'=1+1,'+55 11 5555\r\n" +
		"'-1+cmd|' /C calc'!A0,'@SUM(A1)\r\n'\t=1,\"'\r=1\"\r\n'＝1+1,a=1\r\n"
	if got := string(Text(table)); got != want {
		t.Errorf("got %q", got)
	}
}

// read gives the cells of each sheet by its name, with the type that Excel sees.
func read(t *testing.T, file []byte) (names []string, cells []map[string]string) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		content, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(content)
		if err != nil {
			t.Fatal(err)
		}
		var document struct {
			Sheets []struct {
				Name string `xml:"name,attr"`
			} `xml:"sheets>sheet"`
			Cells []struct {
				At     string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Number string `xml:"v"`
				Text   string `xml:"is>t"`
			} `xml:"sheetData>row>c"`
		}
		if err := xml.Unmarshal(data, &document); err != nil {
			t.Fatalf("%s: %v", entry.Name, err)
		}
		if bytes.Contains(data, []byte("<f>")) {
			t.Errorf("%s has a formula", entry.Name)
		}
		for _, sheet := range document.Sheets {
			names = append(names, sheet.Name)
		}
		if strings.Contains(entry.Name, "worksheets/") {
			sheet := map[string]string{}
			for _, cell := range document.Cells {
				sheet[cell.At] = cell.Type + ":" + cell.Number + cell.Text
			}
			cells = append(cells, sheet)
		}
	}

	return names, cells
}

func TestWorkbook(t *testing.T) {
	long := strings.Repeat("é", 32000) + strings.Repeat("😀", 1000)
	table := Table{Name: "Sales: 2026", Headers: []string{"a", "b"}, Rows: [][]Cell{
		{{Value: 1.5}, {Value: int64(7)}},
		{{Value: "=1+1"}, {Value: "0123"}},
		{{}, {Value: int64(12345678901234567)}},
		{{Value: "a\x00b\x0b<&>"}, {Value: "_x0041_"}},
		{{Value: long}, {Value: math.Inf(1)}},
	}}
	names, cells := read(t, Workbook([]Table{table, {Name: "sales  2026"}, {Name: "'History'"}, {}, {Name: strings.Repeat("😀", 40)}, {Name: strings.Repeat("😀", 40)}}))
	// PHP let the second pass, as the case is another, and Excel did not open the file.
	want := []string{"Sales 2026", "sales 2026 (2)", "History (2)", "Data", strings.Repeat("😀", 15), strings.Repeat("😀", 13) + " (2)"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("the sheets are %q", names)
	}
	for _, name := range names {
		if len(utf16.Encode([]rune(name))) > 31 {
			t.Errorf("%q is too long", name)
		}
	}
	sheet := cells[0]
	if n := len(utf16.Encode([]rune(sheet["A6"]))) - len("inlineStr:"); n > 32767 || n < 32760 || strings.Contains(sheet["A6"], "\ufffd") {
		t.Errorf("a long cell has %d", n)
	}
	delete(sheet, "A6")
	if want := map[string]string{
		"A1": "inlineStr:a", "B1": "inlineStr:b", "A2": ":1.5", "B2": ":7", "A3": "inlineStr:=1+1", "B3": "inlineStr:0123",
		"B4": "inlineStr:12345678901234567", "A5": "inlineStr:a\ufffdb\ufffd<&>", "B5": "inlineStr:_x005F_x0041_", "B6": "inlineStr:+Inf",
	}; !reflect.DeepEqual(sheet, want) {
		t.Errorf("the cells are %q", sheet)
	}
	if !bytes.Equal(Workbook([]Table{table}), Workbook([]Table{table})) {
		t.Error("it is another file each time")
	}
}

func TestColumnName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA"} {
		if got := columnName(i); got != want {
			t.Errorf("%d: got %s", i, got)
		}
	}
}

func TestFiles(t *testing.T) {
	day := time.Date(2026, 8, 16, 0, 0, 0, 0, time.UTC)
	row := [][]Cell{{{Value: "x"}}}
	tables := []Table{{Name: "A/B", Rows: row}, {Name: "a:b", Rows: row}, {Name: "Empty"}, {Rows: row}}
	files, tooLarge := Files(" Ação  / mês\r\n", tables, []Format{CSV, XLSX}, day, 1<<20)
	var names []string
	for _, file := range files {
		names = append(names, file.Name)
	}
	want := []string{"Ação-mês-2026-08-16.xlsx", "Ação-mês-A-B-2026-08-16.csv", "Ação-mês-a-b-2-2026-08-16.csv", "Ação-mês-widget-2026-08-16.csv"}
	if !reflect.DeepEqual(names, want) || tooLarge != nil {
		t.Errorf("got %q %v", names, tooLarge)
	}
	if name := fileName(strings.Repeat("x", 100), "", 60); len(name) != 60 {
		t.Errorf("got %q", name)
	}

	// Each file of six bytes, and the workbook does not fit.
	files, tooLarge = Files("d", tables, []Format{CSV, XLSX}, day, 13)
	if len(files) != 2 || len(tooLarge) != 2 || tooLarge[0].Name != "d-2026-08-16.xlsx" || tooLarge[0].Size < 1000 || tooLarge[1].Size != 6 {
		t.Errorf("got %d files, without %v", len(files), tooLarge)
	}
	if files, tooLarge := Files("d", []Table{{Name: "Empty"}}, []Format{CSV, XLSX}, day, 1<<20); files != nil || tooLarge != nil {
		t.Errorf("got %v %v", files, tooLarge)
	}
}

func TestFormatsStayWithTheirCells(t *testing.T) {
	money := &model.Format{Kind: "currency"}
	table, _ := Tabulate(&block.KPIs{Items: []block.KPI{{Label: "a", Value: "1", Format: money}, {Label: "b", Value: "2"}}})
	if table.Rows[0][1].Format != money || table.Rows[1][1].Format != nil {
		t.Errorf("got %+v", table.Rows)
	}
}
