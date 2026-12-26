package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"app/engine/block"
	"app/engine/locale"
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
		"table":     {draw(t, widget.Table, "country:string n", []any{"BR", 200.5}, []any{"JP", nil}), "country,n\r\nBR,200.5\r\nJP,\r\n"},
		"kpis":      {draw(t, widget.KPIs, "a b", []any{int64(1200), nil}), "a,1200\r\nb,\r\n"},
		"waterfall": {draw(t, widget.Waterfall, "c:string n", []any{"In", 5.0}, []any{"Out", -2.0}), "In,5\r\nOut,-2\r\nTotal,3\r\n"},
		"heatmap":   {draw(t, widget.Heatmap, "a:string b:string n", []any{"x", "1", 5.0}, []any{"y", "2", 0.0}), ",x,y\r\n1,5,\r\n2,,0\r\n"},
		"calendar":  {draw(t, widget.Calendar, "d:date n", []any{"2026-01-01", 5.0}), "2026-01-01,5\r\n"},
		"brazil":    {draw(t, widget.Brazil, "uf:string n", []any{"Bahia", 5.0}), "UF,\r\nBA,5\r\n"},
		"radar":     {draw(t, widget.Radar, "c:string a", []any{"x", 5.0}), ",a\r\nx,5\r\n"},
		"treemap":   {draw(t, widget.Treemap, "a:string b:string n", []any{"x", "1", 5.0}, []any{"x", "2", 4.0}), "x,1,5\r\nx,2,4\r\n"},
		"sankey":    {draw(t, widget.Sankey, "a:string b:string n", []any{"x", "y", 5.0}), "x,y,5\r\n"},
		"boxplot":   {draw(t, widget.BoxPlot, "a:string n", []any{"x", 1.0}, []any{"x", 3.0}), ",count,low,q1,median,q3,high\r\nx,2,1,1.5,2,2.5,3\r\n"},
		"gantt":     {draw(t, widget.Gantt, "a:string s:date e:date", []any{"x", "2026-01-01", "2026-01-05"}), ",,start,end\r\nx,,2026-01-01,2026-01-05\r\n"},
		"compared":  {&block.KPIs{Items: []block.KPI{{Label: "a", Value: "3", Comparisons: []block.Comparison{{Label: "last", Value: "2"}, {Label: "none"}}}}}, "a,3\r\na: last,2\r\na: none,\r\n"},
		"bar":       {draw(t, widget.Bar, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"donut":     {draw(t, widget.Donut, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"stages":    {draw(t, widget.Stages, "c:string n", []any{"BR", int64(1)}), "BR,1\r\n"},
		"progress":  {&block.Progress{Items: []block.ProgressItem{{Label: "a", Value: 3, Max: new(10.0)}, {Label: "b", Value: 4}}}, ",,max\r\na,3,10\r\nb,4,\r\n"},
		"gauge":     {gauge, ",BRL,max\r\nSales,3,10\r\n"},
		"goal":      {&goal, ",BRL,max,from,to\r\nSales,3,10,2026-01-01,2026-01-31\r\n"},
		// PHP wrote zero where there was nothing.
		"line": {draw(t, widget.Line, "m:string a b", []any{"Jan", int64(10), int64(4)}, []any{"Feb", int64(20), nil}), ",a,b\r\nJan,10,4\r\nFeb,20,\r\n"},
		"bars": {draw(t, widget.Bars, "m:string a b", []any{"Jan", int64(10), int64(4)}), ",a,b\r\nJan,10,4\r\n"},
		// PHP had nothing for these three.
		"combo":   {draw(t, widget.Combo, "m:string a b", []any{"Jan", int64(10), nil}), ",a,b\r\nJan,10,\r\n"},
		"trend":   {draw(t, widget.Trend, "d:date n", []any{"2026-01-01", int64(10)}, []any{"2026-01-02", nil}), "2026-01-01,10\r\n2026-01-02,\r\n"},
		"scatter": {draw(t, widget.Scatter, "x y", []any{int64(1), 2.5}), ",x,y\r\n#1,1,2.5\r\n"},
		"list":    {list, "BR,x,5\r\nDE,,\r\n"},
	} {
		table, ok := Tabulate(c.block, nil)
		if got := csv(table); !ok || got != c.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
	for _, b := range []block.Block{nil, block.NoResults()} {
		if table, ok := Tabulate(b, nil); ok {
			t.Errorf("%T gave %+v", b, table)
		}
	}
}

func TestNamesAreWrittenForTheReader(t *testing.T) {
	english, weekday := locale.Of("en"), &model.Format{Kind: model.Weekday}
	for name, c := range map[string]struct {
		block           block.Block
		machine, reader string
	}{
		"chart": {
			&block.Line{Header: block.Header{LabelFormat: weekday}, XLabels: []string{"1", ""}, Series: []block.PointSeries{{Name: "n", Points: []float64{5, 6}}}},
			",n\r\n1,5\r\n,6\r\n", ",n\r\nMonday,5\r\n,6\r\n",
		},
		"table": {
			&block.Table{Columns: []widget.Column{{Key: "n"}, {Key: "day", Format: weekday}}, Rows: block.TableRows{Cells: [][]any{{int64(1), int64(2)}}}},
			"n,day\r\n1,2\r\n", "n,day\r\n1,Tuesday\r\n",
		},
		"pivot": {
			&block.Pivot{
				RowFields: []string{"State"}, RowHeaders: [][]string{{"1"}}, ColHeaders: [][]string{{"3"}, {"∅"}}, ColFormats: []*model.Format{weekday},
				Measures: []block.Measure{{Label: "Sales"}}, Cells: [][]block.Cell{{5, 6}},
			},
			"State,3,∅\r\n1,5,6\r\n", "State,Wednesday,∅\r\n1,5,6\r\n",
		},
		"heat map": {
			&block.Heatmap{
				Header: block.Header{LabelFormat: &model.Format{Kind: model.Hour}}, YFormat: weekday,
				XLabels: []string{"9"}, YLabels: []string{"1"}, Values: [][]block.Cell{{5}},
			},
			",9\r\n1,5\r\n", ",09:00\r\nMonday,5\r\n",
		},
		"levels": {
			&block.Tree{LevelFormats: []*model.Format{weekday}, Nodes: []*block.Node{{Label: "1", Children: []*block.Node{{Label: "1", Value: 5}}}}},
			"1,1,5\r\n", "1,Monday,5\r\n",
		},
		"flows": {
			&block.Sankey{ToFormat: weekday, Links: []block.Link{{From: "1", To: "1", Value: 5}}},
			"1,1,5\r\n", "1,Monday,5\r\n",
		},
	} {
		if table, _ := Tabulate(c.block, nil); csv(table) != c.machine {
			t.Errorf("%s for a machine: got %q", name, csv(table))
		}
		if table, _ := Tabulate(c.block, &english); csv(table) != c.reader {
			t.Errorf("%s for a reader: got %q", name, csv(table))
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
	table, _ := Tabulate(b, nil)
	if got := csv(table); got != "Country,City,2026 / Q1,2026 / Q2,Total\r\nBR,SP,10,20,30\r\nDE,,5,,5\r\nTotal,,15,20,35\r\n" {
		t.Errorf("got %q", got)
	}

	b = &block.Pivot{
		RowFields: []string{"Country"}, RowHeaders: [][]string{{"BR"}}, ColHeaders: [][]string{{"Q1"}},
		Measures: []block.Measure{{Label: "Sales"}, {Label: "Orders"}}, Cells: [][]block.Cell{{10, 2}}, RowTotals: [][]block.Cell{{10, 2}},
	}
	table, _ = Tabulate(b, nil)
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
	table, _ := Tabulate(&block.KPIs{Items: []block.KPI{{Label: "a", Value: "1", Format: money}, {Label: "b", Value: "2"}}}, nil)
	if table.Rows[0][1].Format != money || table.Rows[1][1].Format != nil {
		t.Errorf("got %+v", table.Rows)
	}
}

func TestAFileForAReader(t *testing.T) {
	money := &model.Format{Kind: "currency", Currency: "BRL"}
	rate := &model.Format{Kind: "percent"}
	row := []Cell{{Value: "a\tb"}, {Value: 1234.5, Format: money}, {Value: 0.427, Format: rate}, {}}
	to := func(format Format, reader *locale.Locale) string {
		var b bytes.Buffer
		w := NewWriter(&b, format, "Sales", reader)
		if err := errors.Join(w.Header([]string{"name", "total", "rate", "none"}), w.Row(row), w.Close()); err != nil {
			t.Fatal(err)
		}

		return b.String()
	}
	portuguese := locale.Of("pt-BR")

	for name, c := range map[string]struct {
		got, want string
	}{
		"csv raw":  {to(CSV, nil), "\ufeffname,total,rate,none\r\na\tb,1234.5,0.427,\r\n"},
		"csv":      {to(CSV, &portuguese), "\ufeffname,total,rate,none\r\na\tb,\"R$\u00a01.234,50\",\"42,7%\",\r\n"},
		"json raw": {to(JSON, nil), "[\n{\"name\":\"a\\tb\",\"total\":1234.5,\"rate\":0.427,\"none\":null}\n]\n"},
		"json":     {to(JSON, &portuguese), "[\n{\"name\":\"a\\tb\",\"total\":\"R$\u00a01.234,50\",\"rate\":\"42,7%\",\"none\":null}\n]\n"},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %q", name, c.got)
		}
	}

	book := []byte(to(XLSX, &portuguese))
	names, cells := read(t, book)
	if names[0] != "Sales" || !strings.Contains(cells[0]["B2"], "1234.5") {
		t.Errorf("got %v %v", names, cells)
	}
	styles := inside(t, book, "xl/styles.xml")
	if !strings.Contains(styles, `formatCode="&#34;R$&#34; #,##0.00"`) || !strings.Contains(styles, `formatCode="0.0%"`) {
		t.Errorf("the numbers have no format in %s", styles)
	}
	if sheet := inside(t, book, "xl/worksheets/sheet1.xml"); !strings.Contains(sheet, `<c r="B2" s="2"><v>1234.5</v>`) {
		t.Errorf("got %s", sheet)
	}
	if styles := inside(t, []byte(to(XLSX, nil)), "xl/styles.xml"); strings.Contains(styles, "numFmts") {
		t.Errorf("a machine got formats: %s", styles)
	}

	var none bytes.Buffer
	if err := NewWriter(&none, JSON, "", nil).Close(); err != nil || none.String() != "[]\n" {
		t.Errorf("no rows gave %q", none.String())
	}
}

// A spreadsheet keeps a number to calculate with, and shows what the screen does.
func TestAWorkbookWritesNumbersAsTheScreen(t *testing.T) {
	format := func(kind string, options model.FormatOptions) *model.Format {
		return &model.Format{Kind: kind, FormatOptions: options}
	}
	cells := []Cell{
		{1500.0, format("number", model.FormatOptions{Prefix: `"≈ `, Suffix: " kg", Scale: new(0.001), Decimals: new(1)})},
		{int64(90), format("duration", model.FormatOptions{Unit: "minutes"})},
		{-90.0, format("duration", model.FormatOptions{Unit: "minutes"})},
	}
	write := func(reader *locale.Locale) []byte {
		var b bytes.Buffer
		to := NewWriter(&b, XLSX, "Sales", reader)
		if err := errors.Join(to.Header([]string{"a", "b", "c"}), to.Row(cells), to.Close()); err != nil {
			t.Fatal(err)
		}

		return b.Bytes()
	}
	book := write(new(locale.Of("pt-BR")))
	if sheet := inside(t, book, "xl/worksheets/sheet1.xml"); !strings.Contains(sheet, `<v>1.5</v></c><c r="B2" s="3"><v>0.0625</v></c><c r="C2"><v>-90</v>`) {
		t.Errorf("got %s", sheet)
	}
	styles := inside(t, book, "xl/styles.xml")
	if !strings.Contains(styles, `formatCode="&#34;≈ &#34;#,##0.0&#34; kg&#34;"`) || !strings.Contains(styles, `formatCode="[h]:mm:ss"`) {
		t.Errorf("got %s", styles)
	}
	if sheet := inside(t, write(nil), "xl/worksheets/sheet1.xml"); !strings.Contains(sheet, `<v>1500</v></c><c r="B2"><v>90</v>`) {
		t.Errorf("a machine got %s", sheet)
	}
}

func TestAWorkbookGoesOnInAnotherSheet(t *testing.T) {
	var b bytes.Buffer
	book := newBook(&b, false)
	book.open("Sales")
	book.Header([]string{"n"})
	book.line = mostLines - 1
	for i := range 2 {
		if err := book.Row([]Cell{{Value: int64(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	names, cells := read(t, b.Bytes())
	if len(names) != 2 || names[1] != "Sales (2)" || len(cells[1]) != 2 {
		t.Errorf("got %v %v", names, cells)
	}
}

func TestAWriterTellsThatTheDiskIsFull(t *testing.T) {
	for _, format := range []Format{CSV, XLSX, JSON} {
		w := NewWriter(full{}, format, "Sales", nil)
		w.Header([]string{"n"})
		var err error
		for i := 0; i < 1_000_000 && err == nil; i++ {
			err = w.Row([]Cell{{Value: strings.Repeat(strconv.Itoa(i), 100)}})
		}
		if !errors.Is(err, errFull) || w.Close() == nil {
			t.Errorf("%s: %v", format, err)
		}
	}
}

var errFull = errors.New("no space left")

type full struct{}

func (full) Write([]byte) (int, error) { return 0, errFull }

func inside(t *testing.T, file []byte, name string) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := archive.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	content, err := io.ReadAll(opened)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}
