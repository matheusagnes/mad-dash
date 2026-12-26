package sheet

import (
	"math"
	"strings"
	"testing"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

// The same cases as "numbers one under the other" in frontend/src/shared/blocks/format.test.ts:
// a file, a message and the screen must not write a number in two ways.
func TestTheNumbersOfAColumnHaveTheSameDecimals(t *testing.T) {
	format := func(kind string, options model.FormatOptions) *model.Format {
		return &model.Format{Kind: kind, FormatOptions: options}
	}
	reader := locale.Of("pt-BR")
	for _, c := range []struct {
		format *model.Format
		values []float64
		want   string
	}{
		{nil, []float64{4414.98, 3583, 0.5}, "4.414,98 3.583,00 0,50"},
		{nil, []float64{1379, 16}, "1.379 16"},
		{format("number", model.FormatOptions{}), []float64{7658.12, 4957}, "7.658,12 4.957,00"},
		{format("number", model.FormatOptions{Scale: new(0.01)}), []float64{100, 105}, "1,00 1,05"},
		{format("number", model.FormatOptions{Scale: new(0.01)}), []float64{100, 200}, "1 2"},
		{format("number", model.FormatOptions{Decimals: new(0)}), []float64{1.5, 2}, "2 2"},
		{format("number", model.FormatOptions{Suffix: " kg"}), []float64{1.5, 2}, "1,50 kg 2,00 kg"},
		{format("currency", model.FormatOptions{}), []float64{540, 216.58}, "540,00 216,58"},
		{format("currency", model.FormatOptions{Currency: "BRL"}), []float64{540, 216.58}, "R$ 540,00 R$ 216,58"},
		{format("currency", model.FormatOptions{Currency: "JPY"}), []float64{540, 216.58}, "JP¥ 540 JP¥ 217"},
		{format("percent", model.FormatOptions{}), []float64{0.42, 0.4267}, "42,0% 42,7%"},
		{format("percent", model.FormatOptions{}), []float64{0.42, 1}, "42% 100%"},
		{format("duration", model.FormatOptions{}), []float64{0.25, 60}, "250 ms 1 min"},
	} {
		table := Table{}
		for _, value := range c.values {
			table.Rows = append(table.Rows, []Cell{{value, c.format}})
		}
		table.even()
		var got []string
		for _, row := range table.Rows {
			got = append(got, strings.ReplaceAll(row[0].Said(&reader), "\u00a0", " "))
		}
		if got := strings.Join(got, " "); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.format, got, c.want)
		}
	}
}

func TestAColumnKeepsItsDecimalsInTheRowsThatFollow(t *testing.T) {
	reader := locale.Of("en")
	var all Decimals
	said := func(values ...any) string {
		row := make([]Cell, len(values))
		for i, value := range values {
			row[i].Value = value
		}
		all.See(row)
		all.Set(row)

		return row[0].Said(&reader) + " " + row[1].Said(&reader)
	}
	for _, c := range []struct{ got, want string }{
		{said(int64(5), int64(5)), "5 5"}, {said(1.5, int64(5)), "1.50 5"}, {said(int64(5), int64(5)), "5.00 5"}, {said("a", 2.25), "a 2.25"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// The totals are read with the rows, and all the numbers of a measure with the others of it.
func TestThePivotAndTheTotalsHaveTheirDecimals(t *testing.T) {
	reader, none := locale.Of("pt-BR"), block.Cell(math.NaN())
	table, _ := Tabulate(&block.Pivot{
		RowFields: []string{"Country"}, ColFields: []string{"Quarter"}, RowHeaders: [][]string{{"BR"}, {"US"}}, ColHeaders: [][]string{{"T1"}, {"T2"}},
		Measures: []block.Measure{{Key: "a", Label: "Revenue"}, {Key: "b", Label: "Orders"}},
		Cells:    [][]block.Cell{{4957, 3, none, none}, {7658.12, 4, 10, 1}},
	}, &reader)
	if got := table.Rows[0][1].Said(&reader) + " " + table.Rows[1][2].Said(&reader) + " " + table.Rows[1][3].Said(&reader); got != "4.957,00 4 10,00" {
		t.Errorf("the pivot has %q", got)
	}

	one := block.Table{Columns: []widget.Column{{Key: "a"}}, TotalRow: block.Keys{{Name: "a", Value: 2.5}}}
	one.Rows.Cells = [][]any{{int64(2)}, {int64(3)}}
	if table, _ = Tabulate(&one, &reader); table.Rows[0][0].Said(&reader) != "2,00" {
		t.Errorf("a row over a total of 2,50 is %q", table.Rows[0][0].Said(&reader))
	}

	cards, _ := Tabulate(&block.KPIs{Items: []block.KPI{{Label: "Invoice", Value: "13446.24"}, {Label: "Seats", Value: "1379"}}}, &reader)
	if got := cards.Rows[0][1].Said(&reader) + " " + cards.Rows[1][1].Said(&reader); got != "13.446,24 1.379" {
		t.Errorf("the cards have %q", got)
	}
}

// A person reads the date in their own words, and a spreadsheet gets the one that it knows.
func TestTheDatesOfAQueryAreReadByPeopleAndKeptInFiles(t *testing.T) {
	data := block.Data{
		Columns: []block.Column{{Name: "month", Type: result.String}, {Name: "day", Type: result.String}, {Name: "code", Type: result.String}, {Name: "version", Type: result.String}},
		Rows:    [][]any{{"2026-11", "2026-12-27", "2026-11", "2026-13"}, {nil, nil, "A-1", "2026-14"}},
	}
	data.InferFormats("")
	built, err := block.Build(data, &widget.Spec{Display: widget.Display{Type: widget.Table}})
	if err != nil {
		t.Fatal(err)
	}
	reader := locale.Of("pt-BR")
	table, _ := Tabulate(built, &reader)
	read, kept := make([]string, 4), make([]string, 4)
	for i, cell := range table.Rows[0] {
		read[i], kept[i] = cell.Read(&reader), cell.Said(nil)
	}
	if got := strings.Join(read, " | "); got != "nov 2026 | 27/12/2026 | 2026-11 | 2026-13" {
		t.Errorf("people read %q", got)
	}
	if got := strings.Join(kept, " | "); got != "2026-11 | 2026-12-27 | 2026-11 | 2026-13" {
		t.Errorf("a file has %q", got)
	}
}
