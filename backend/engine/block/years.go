package block

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

// years puts each year of a series over time in a series of its own, so that the same months
// of all of them are together. The labels lose their year: 03, 03-15, Q1 or W07.
func (b *builder) years(label string, chosen []widget.Series) []widget.Series {
	x := b.find(label)
	// The years of an area would be stacked, and nobody reads the sum of two Januaries.
	if x < 0 || !b.style.ByYear || b.header.Type == widget.Area ||
		slices.Contains([]string{"hour", "year"}, b.Columns[x].Bucket) || b.Columns[x].Format.IsName() {
		return chosen
	}
	bucket := b.Columns[x].Bucket
	if bucket == "" && !slices.ContainsFunc(b.Rows, func(row []any) bool {
		date, ok := dayOf(text(row[x]))

		return ok && date[8:] != "01"
	}) {
		bucket = "month"
	}
	var labels, years []string
	type place struct{ row, year string }
	rows := map[place][]any{}
	for _, row := range b.Rows {
		date, ok := dayOf(text(row[x]))
		if !ok {
			b.notice(NoDates, text(row[x]))
			continue
		}
		at := place{date[5:], date[:4]}
		switch bucket {
		case "month":
			at.row = date[5:7]
		case "quarter":
			at.row = map[string]string{"01": "Q1", "04": "Q2", "07": "Q3", "10": "Q4"}[date[5:7]]
		case "week":
			day, _ := time.Parse(time.DateOnly, date)
			for day.Weekday() != time.Monday { // the weeks of the calendar have a number from it
				day = day.AddDate(0, 0, 1)
			}
			year, week := day.ISOWeek()
			at = place{fmt.Sprintf("W%02d", week), strconv.Itoa(year)}
		}
		labels, years = append(labels, at.row), append(years, at.year)
		rows[at] = row
	}
	if len(rows) == 0 {
		return chosen
	}
	slices.Sort(labels)
	slices.Sort(years)
	labels, years = slices.Compact(labels), slices.Compact(years)

	columns := []Column{{Name: label, Type: result.Date, Format: cmp.Or(b.format(x), &model.Format{Kind: "date"})}}
	var split []widget.Series
	var from []int
	for _, s := range chosen {
		column := b.find(s.Col)
		if column < 0 {
			continue
		}
		for _, year := range years {
			name := year
			if len(chosen) > 1 {
				name = cmp.Or(s.Name, b.Columns[column].Label, s.Col) + " · " + year
			}
			own := b.Columns[column]
			own.Name, own.Label, own.Format = s.Col+" "+year, name, b.format(column)
			columns, from = append(columns, own), append(from, column)
			split = append(split, widget.Series{Name: name, Col: own.Name, Dashed: s.Dashed, Area: s.Area})
		}
	}
	table := make([][]any, len(labels))
	for i, at := range labels {
		table[i] = []any{at}
		for j, column := range from {
			var value any
			if row := rows[place{at, years[j%len(years)]}]; row != nil {
				value = row[column]
			}
			table[i] = append(table[i], value)
		}
	}
	// A label is of many rows now: there is no one date for a click to filter by.
	b.Columns, b.Rows, b.emit = columns, table, nil

	return split
}
