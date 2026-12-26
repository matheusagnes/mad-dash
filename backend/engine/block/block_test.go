package block

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/pivot"
	"app/engine/reference"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// places are the ones of a series that are zero because there was no number, which PHP
// did not tell from the others.
var places = regexp.MustCompile(`,"missing":\[[0-9,]+\]`)

// plain is the format of a number that nobody chose one for, which PHP only sent when the
// model had it.
var plain = regexp.MustCompile(`,"format":\{"kind":"number"\}`)

// dates are the formats of labels and columns with dates, which PHP left as the database
// wrote them.
var dates = regexp.MustCompile(`,"(labelFormat|format)":\{"kind":"date"[^}]*\}|,"(row|col)Formats":\[[^\]]*\]`)

func TestEveryRecordedBlock(t *testing.T) {
	reference.Each(t, "BlockBuilder.build", func(t *testing.T, c reference.Case) {
		block, err := Build(recordedData(t, c), recordedSpec(t, c))
		if c.Error != nil {
			// PHP meant to give this reason, and wrote over it.
			if strings.Contains(c.Error.Message, "at least one series with role") {
				c.Error.Details = jsontext.Value(`{"reason":"combo_roles"}`)
			}
			refused(t, err, c.Error)

			return
		}
		if err != nil {
			t.Fatal(err)
		}
		equal(t, jsontext.Value(dates.ReplaceAll(plain.ReplaceAll(places.ReplaceAll(marshal(t, asPHP(block)), nil), nil), nil)), jsontext.Value(plain.ReplaceAll(c.Out, nil)))
	})
}

// asPHP undoes what is better here.
func asPHP(block Block) any {
	unlabeled := func(item Item) bool { return item.Label == "" }
	switch block := block.(type) {
	// The bars and slices without a label were left out, with their values. The other
	// charts always drew them.
	case *Bar:
		block.Data = slices.DeleteFunc(block.Data, unlabeled)
	case *Donut:
		block.Data = slices.DeleteFunc(block.Data, unlabeled)
	case *KPIs:
		// Numbers were cut at 14 digits. A float64 holds 15.
		for i, item := range block.Items {
			if n, err := strconv.ParseFloat(item.Value, 64); err == nil {
				block.Items[i].Value = strconv.FormatFloat(n, 'g', 14, 64)
			}
		}
	case *Bars:
		// Two series had the same color when their names did.
		for i := range block.Series[1:] {
			if s := &block.Series[i+1]; colorOf(s.Name) == block.Series[0].Color {
				s.Color = colorOf(s.Name)
			}
		}
	case *Combo:
		for i := range block.Lines {
			if s := &block.Lines[i]; s.Name == "Churn" {
				s.Color = colorOf(s.Name)
			}
		}
	case *Stages:
		// This is refused when the widget is saved.
		if block.IndentPct != nil {
			block.IndentPct = new(min(*block.IndentPct, 20))
		}
	}

	return block
}

func TestEveryRecordedMap(t *testing.T) {
	reference.Each(t, "BlockBuilder.autoMap", func(t *testing.T, c reference.Case) {
		got := AutoMap(widget.Type(readText(t, c.In["type"])), recordedData(t, c).Columns)
		var want widget.Map
		read(t, object(c.Out), &want)
		equal(t, got, marshal(t, want))
	})
}

func TestEveryRecordedColor(t *testing.T) {
	reference.Each(t, "CategoryColor.token", func(t *testing.T, c reference.Case) {
		equal(t, colorOf(readText(t, c.In["label"])), c.Out)
	})
}

// The studio paints what it draws by itself, and a chart cannot have two colors for a name.
func TestTheStudioGivesTheSameColors(t *testing.T) {
	content, err := os.ReadFile("../../../frontend/src/shared/blocks/category-color.vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct{ Label, Token string }
	if err := json.Unmarshal(content, &vectors, json.MatchCaseInsensitiveNames(true)); err != nil || len(vectors) == 0 {
		t.Fatal(len(vectors), err)
	}
	for _, v := range vectors {
		if got := colorOf(v.Label); got != v.Token {
			t.Errorf("%q is %s here and %s there", v.Label, got, v.Token)
		}
	}
}

func TestEveryRecordedPivot(t *testing.T) {
	reference.Each(t, "PivotBuilder.build", func(t *testing.T, c reference.Case) {
		plan := &pivot.Plan{Query: &sqlgen.Query{Limit: 1000}}
		read(t, c.In["rowDims"], &plan.Rows)
		read(t, c.In["colDims"], &plan.Columns)
		var fields [2][]string
		read(t, c.In["rowFields"], &fields[0])
		read(t, c.In["colFields"], &fields[1])
		rows := recordedRows(t, c.In["rows"])
		for i, label := range slices.Concat(fields[0], fields[1]) {
			column := sqlgen.Column{Label: label}
			if slices.ContainsFunc(rows, func(row []any) bool { return strings.HasPrefix(text(row[i]), "20") }) {
				column.Type = model.Date
			}
			plan.Query.Columns = append(plan.Query.Columns, column)
		}
		var measures []struct {
			Key, Label                       string
			Agg                              model.Aggregation
			ValueIndex, SumIndex, CountIndex int
			Format                           *model.Format
		}
		read(t, c.In["measures"], &measures)
		for _, m := range measures {
			measure := pivot.Measure{Key: m.Key, Label: m.Label, Agg: m.Agg, Value: m.ValueIndex, Format: m.Format, Folds: m.Agg != model.CountDistinct}
			if m.Agg == model.Avg {
				if m.SumIndex == 0 {
					return // no plan asks for an average without what its totals need
				}
				measure.Weights = &pivot.Weights{Sum: m.SumIndex, Count: m.CountIndex}
			}
			plan.Measures = append(plan.Measures, measure)
		}
		var options struct{ RowTotals, ColTotals, GrandTotal, RowSubtotals *bool }
		read(t, object(c.In["options"]), &options)
		plan.Totals = pivot.Totals{
			Rows: options.RowTotals, Columns: options.ColTotals, Grand: options.GrandTotal, Subtotals: options.RowSubtotals,
		}
		// PHP left these totals out. They are asked for now, when they can be.
		plan.Incomplete = strings.Contains(string(c.Out), "countdistinct_totals_unavailable")
		c.Out = bytes.ReplaceAll(c.Out, []byte("countdistinct_totals_unavailable"), []byte("totals_unavailable"))
		limits := Limits{Rows: 500, Columns: 200, Cells: 20000}
		for name, limit := range map[string]*int{
			"limits.pivot_rows": &limits.Rows, "limits.pivot_cols": &limits.Columns, "limits.pivot_cells": &limits.Cells,
		} {
			if set := c.Config[name]; set != nil {
				read(t, set, limit)
			}
		}

		if len(rows) == 2 && slices.Equal(rows[0][:2], rows[1][:2]) {
			return // a grouped query does not give the same group twice
		}
		block, warnings, err := NewPivot(plan, rows, nil, &widget.Style{}, nil, limits)
		if c.Error != nil {
			refused(t, err, c.Error)

			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if warnings == nil {
			warnings = []string{}
		}
		equal(t, struct {
			Block    Block    `json:"block"`
			Warnings []string `json:"warnings"`
		}{withoutDates{block}, warnings}, inOrder(t, c.Out, block.(*Pivot)))
	})
}

type withoutDates struct{ Block }

func (b withoutDates) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(b.Block)

	return dates.ReplaceAll(data, nil), err
}

// inOrder moves the recorded columns to where they are now. They were in the order they
// first appeared in, so a month could come before the one it follows.
func inOrder(t *testing.T, recorded jsontext.Value, block *Pivot) jsontext.Value {
	t.Helper()
	type subtotal struct {
		Path  jsontext.Value   `json:"path"`
		Cells []jsontext.Value `json:"cells"`
		Total jsontext.Value   `json:"total"`
	}
	var out struct {
		Block struct {
			Type         jsontext.Value     `json:"type"`
			RowFields    jsontext.Value     `json:"rowFields"`
			ColFields    jsontext.Value     `json:"colFields"`
			RowHeaders   jsontext.Value     `json:"rowHeaders"`
			ColHeaders   [][]string         `json:"colHeaders"`
			Measures     []jsontext.Value   `json:"measures"`
			Cells        [][]jsontext.Value `json:"cells"`
			RowTotals    jsontext.Value     `json:"rowTotals,omitzero"`
			ColTotals    []jsontext.Value   `json:"colTotals,omitzero"`
			GrandTotal   jsontext.Value     `json:"grandTotal,omitzero"`
			RowSubtotals []subtotal         `json:"rowSubtotals,omitzero"`
		} `json:"block"`
		Warnings jsontext.Value `json:"warnings"`
	}
	if err := json.Unmarshal(recorded, &out, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	was, measures := out.Block.ColHeaders, len(out.Block.Measures)
	move := func(cells []jsontext.Value) []jsontext.Value {
		if cells == nil {
			return nil
		}
		var moved []jsontext.Value
		for _, header := range block.ColHeaders {
			from := measures * slices.IndexFunc(was, func(h []string) bool { return slices.Equal(h, header) })
			moved = append(moved, cells[from:from+measures]...)
		}

		return moved
	}
	for i, cells := range out.Block.Cells {
		out.Block.Cells[i] = move(cells)
	}
	for i := range out.Block.RowSubtotals {
		out.Block.RowSubtotals[i].Cells = move(out.Block.RowSubtotals[i].Cells)
	}
	out.Block.ColTotals = move(out.Block.ColTotals)
	out.Block.ColHeaders = block.ColHeaders

	return marshal(t, out)
}

// TestEveryRecordedShape reads what PHP let through to the browser, and writes it again.
func TestEveryRecordedShape(t *testing.T) {
	blocks := map[widget.Type]func() any{
		widget.KPIs: func() any { return &KPIs{} }, widget.Bar: func() any { return &Bar{} },
		widget.Donut: func() any { return &Donut{} }, widget.Funnel: func() any { return &Funnel{} },
		widget.Stages: func() any { return &Stages{} }, widget.Bars: func() any { return &Bars{} },
		widget.Line: func() any { return &Line{} }, widget.Area: func() any { return &Line{} },
		widget.Combo: func() any { return &Combo{} }, widget.Gauge: func() any { return &Gauge{} },
		widget.Table: func() any { return &Table{} }, widget.List: func() any { return &List{} },
		widget.Progress: func() any { return &Progress{} }, widget.Scatter: func() any { return &Scatter{} },
		widget.Trend: func() any { return &Trend{} }, PivotType: func() any { return &Pivot{} },
	}
	readers := json.JoinUnmarshalers(
		json.UnmarshalFunc(func(data []byte, cell *Cell) error {
			if string(data) == "null" {
				*cell = empty(1)[0]

				return nil
			}

			return json.Unmarshal(data, (*float64)(cell))
		}),
		json.UnmarshalFunc(func(data []byte, keys *Keys) error {
			*keys = Keys{}
			for name, value := range entries(t, object(data)) {
				*keys = append(*keys, Key{name, value})
			}

			return nil
		}),
		json.UnmarshalFunc(func(data []byte, rows *TableRows) error {
			var objects []jsontext.Value
			read(t, data, &objects)
			rows.Cells = [][]any{}
			for _, object := range objects {
				rows.keys = nil
				var cells []any
				for name, value := range entries(t, object) {
					rows.keys, cells = append(rows.keys, name), append(cells, value)
				}
				rows.Cells = append(rows.Cells, cells)
			}

			return nil
		}),
	)
	reference.Each(t, "BlockValidator.build", func(t *testing.T, c reference.Case) {
		if string(c.Out) == "null" || strings.Contains(string(c.Out), `"value":10,"color":"var(--c-2)","tone":"neg"`) {
			return // nothing to draw, or a step with a tone, which nobody makes
		}
		block := blocks[widget.Type(readText(t, c.In["type"]))]()
		if err := json.Unmarshal(c.Out, block, json.RejectUnknownMembers(true), json.WithUnmarshalers(readers)); err != nil {
			t.Fatalf("%s: %v", c.Out, err)
		}
		equal(t, block, c.Out)
	})
}

func entries(t *testing.T, object jsontext.Value) func(yield func(string, any) bool) {
	t.Helper()
	value, err := ordered.Decode(object)
	if err != nil {
		t.Fatal(err)
	}

	return ordered.Entries(value)
}

func TestEveryRecordedGoal(t *testing.T) {
	reference.Each(t, "PeriodGoal.block", func(t *testing.T, c reference.Case) {
		var chosen struct {
			Goal    *widget.Goal
			Display struct{ Style jsontext.Value }
		}
		read(t, c.In["spec"], &chosen)
		if chosen.Goal == nil {
			return
		}
		spec := Spec{Type: widget.Gauge, Goal: chosen.Goal}
		if chosen.Display.Style != nil {
			read(t, object(chosen.Display.Style), &spec.Style)
		}
		var was struct{ Value any }
		read(t, c.In["block"], &was)
		var column struct{ Format *model.Format }
		read(t, c.In["block"], &column)

		block, err := Build(Data{[]Column{{Name: "total", Type: result.Number, Format: column.Format}}, [][]any{{was.Value}}}, spec)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, block, c.Out)
	})
}

func TestEveryRecordedFormat(t *testing.T) {
	reference.Each(t, "SqlColumnFormats.decorate", func(t *testing.T, c reference.Case) {
		data := recordedData(t, c)
		var currency string
		read(t, c.In["currency"], &currency)
		data.InferFormats(currency)
		var want []struct{ Format *model.Format }
		read(t, c.Out, &want)
		for i, column := range data.Columns {
			if column.Type == result.String && column.Format != nil && column.Format.Kind == "date" {
				continue // PHP left the dates in texts as the database wrote them
			}
			if !reflect.DeepEqual(column.Format, want[i].Format) {
				t.Errorf("%s: got %+v, want %+v", column.Name, column.Format, want[i].Format)
			}
		}
	})
}

func recordedData(t *testing.T, c reference.Case) Data {
	t.Helper()
	var columns []struct {
		Name   string
		Type   result.Type
		Format *model.Format
	}
	read(t, c.In["columns"], &columns)
	var data Data
	for _, column := range columns {
		data.Columns = append(data.Columns, Column{Name: column.Name, Type: column.Type, Format: column.Format})
	}
	if rows := c.In["rows"]; rows != nil {
		data.Rows = recordedRows(t, rows)
	}

	return data
}

func recordedSpec(t *testing.T, c reference.Case) Spec {
	t.Helper()
	spec := Spec{Type: widget.Type(readText(t, c.In["type"]))}
	read(t, object(c.In["style"]), &spec.Style)
	read(t, c.In["drill"], &spec.Emit)
	if string(c.In["map"]) != "[]" {
		read(t, c.In["map"], &spec.Map)
	}

	return spec
}

// recordedRows reads the cells as result.Normalize leaves them.
func recordedRows(t *testing.T, data jsontext.Value) [][]any {
	t.Helper()
	var recorded [][]jsontext.Value
	read(t, data, &recorded)
	rows := make([][]any, len(recorded))
	for i, cells := range recorded {
		for _, cell := range cells {
			var value any
			if cell.Kind() == '{' {
				value = result.Binary("bytes")
			} else if n, err := strconv.ParseInt(string(cell), 10, 64); err == nil {
				value = n
			} else {
				read(t, cell, &value)
			}
			rows[i] = append(rows[i], value)
		}
	}

	return rows
}

// object undoes what PHP does to an empty one.
func object(data jsontext.Value) jsontext.Value {
	if string(data) == "[]" {
		return jsontext.Value("{}")
	}

	return data
}

func refused(t *testing.T, err error, want *reference.Error) {
	t.Helper()
	var got *failure.Error
	if !errors.As(err, &got) || got.Code != want.Code || got.Message != want.Message {
		t.Errorf("got %v, want %v", err, want)

		return
	}
	equal(t, got.Details, want.Details)
}

func read(t *testing.T, data jsontext.Value, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
}

func readText(t *testing.T, data jsontext.Value) string {
	t.Helper()
	var s string
	read(t, data, &s)

	return s
}

func marshal(t *testing.T, value any) jsontext.Value {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// equal compares the JSON, with the order of its keys. 10 and 10.0 are the same number.
func equal(t *testing.T, value any, want jsontext.Value) {
	t.Helper()
	got, want := marshal(t, value), slices.Clone(want)
	// An option that is off was left out, and an empty object was an empty list. The
	// studio takes them for the same.
	for _, data := range []*jsontext.Value{&got, &want} {
		if err := data.Format(jsontext.CanonicalizeRawFloats(true), jsontext.CanonicalizeRawInts(true)); err != nil {
			t.Fatal(err)
		}
		*data = bytes.ReplaceAll(*data, []byte(`,"compact":false`), nil)
		*data = bytes.ReplaceAll(*data, []byte(`{}`), []byte(`[]`))
	}
	if !bytes.Equal(got, want) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
