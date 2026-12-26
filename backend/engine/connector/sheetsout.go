package connector

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// sheetsOut keeps rows in a spreadsheet that it makes. The permission is only for the files that
// the app makes, so it opens nothing else of the person.
type sheetsOut struct{ takesOnly }

const (
	sheetsBooks = "https://sheets.googleapis.com/v4/spreadsheets"
	// The rows are written in the next sheet, which nobody sees, and go to the other one at once.
	rowsSheet, nextSheet = 1, 2
	rowsTitle, nextTitle = "mad-dash", "mad_dash_next"
	// A spreadsheet has room for 10 million cells, and the rows are there twice for a moment.
	// People have other things in it too.
	mostSheetCells  = 4_000_000
	mostCellLetters = 50_000
	// Google recommends requests of 2 MB at most.
	sheetPart = 2_000_000
)

func (sheetsOut) Spec() *Spec {
	return &Spec{
		Name: "google_sheets_out", Title: "Google Sheets", Category: Files, Version: "v4",
		Docs: "https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets/batchUpdate",
		Auth: Auth{OAuth: google("https://www.googleapis.com/auth/drive.file"), Asks: []Ask{
			{http.MethodGet, googleUserinfo, ""}, {http.MethodPost, sheetsBooks, ""}, {http.MethodGet, sheetsBooks, "/*"},
			{http.MethodPost, sheetsBooks, "/*:batchUpdate"}, {http.MethodPut, sheetsBooks, "/*/values/*"},
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}},
	}
}

func (sheetsOut) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

type area struct{ rows, columns int }

func (o sheetsOut) Put(ctx context.Context, s *Session, rows *Rows) error {
	need := area{rows.Count + 1, len(rows.Columns)}
	if need.rows*need.columns > mostSheetCells {
		return fail(TooLarge, "cells")
	}
	if rows.Place["spreadsheet"] == "" {
		if err := o.make(ctx, s, rows, need); err != nil {
			return err
		}
	}
	sheets, err := o.sheets(ctx, s, rows.Place)
	if err != nil {
		return err
	}

	var requests []any
	if _, left := sheets[nextSheet]; left { // by a server that stopped in the middle
		requests = append(requests, change("deleteSheet", object{"sheetId": nextSheet}))
	}
	requests = append(requests, change("addSheet", object{"properties": object{
		"sheetId": nextSheet, "title": nextTitle, "hidden": true, "gridProperties": need.object(),
	}}))
	if err := o.change(ctx, s, rows.Place, requests); err != nil {
		return err
	}
	if err := o.fill(ctx, s, rows); err != nil {
		return err
	}

	had, err := strconv.Atoi(rows.Place["columns"])
	if err != nil {
		had = 0
	}
	// Next to the rows a person may have formulas of their own, so the sheet never gets smaller.
	now, there := sheets[rowsSheet]
	whole := area{max(now.rows, need.rows), max(now.columns, need.columns)}
	place := object{"properties": object{"sheetId": rowsSheet, "gridProperties": whole.object()}, "fields": "gridProperties(rowCount,columnCount)"}
	requests = []any{change("updateSheetProperties", place)}
	if !there {
		requests = []any{change("addSheet", object{"properties": object{"sheetId": rowsSheet, "title": rowsTitle, "gridProperties": whole.object()}})}
	}
	requests = append(requests,
		change("updateCells", object{"range": span(rowsSheet, 0, whole.rows, 0, min(max(had, need.columns), whole.columns)), "fields": "userEnteredValue"}),
		change("copyPaste", object{
			"source": span(nextSheet, 0, need.rows, 0, need.columns), "destination": span(rowsSheet, 0, need.rows, 0, need.columns), "pasteType": "PASTE_VALUES",
		}),
	)
	for i, column := range rows.Columns {
		if pattern := patterns[column.Type]; pattern != nil && rows.Count > 0 {
			requests = append(requests, change("repeatCell", object{
				"range": span(rowsSheet, 1, need.rows, i, i+1), "fields": "userEnteredFormat.numberFormat",
				"cell": object{"userEnteredFormat": object{"numberFormat": pattern}},
			}))
		}
	}
	if err := o.change(ctx, s, rows.Place, append(requests, change("deleteSheet", object{"sheetId": nextSheet}))); err != nil {
		return err
	}
	rows.Place["columns"] = strconv.Itoa(need.columns)

	return rows.Keep(rows.Place)
}

type object = map[string]any

var patterns = map[Type]object{
	Date:   {"type": "DATE", "pattern": "yyyy-mm-dd"},
	Moment: {"type": "DATE_TIME", "pattern": "yyyy-mm-dd hh:mm:ss"},
}

func (a area) object() object { return object{"rowCount": a.rows, "columnCount": a.columns} }

func change(name string, what object) object { return object{name: what} }

func span(sheet, fromRow, toRow, fromColumn, toColumn int) object {
	return object{"sheetId": sheet, "startRowIndex": fromRow, "endRowIndex": toRow, "startColumnIndex": fromColumn, "endColumnIndex": toColumn}
}

func (sheetsOut) make(ctx context.Context, s *Session, rows *Rows, need area) error {
	size := need.object()
	size["frozenRowCount"] = min(1, need.rows-1) // Google does not freeze every row of a sheet
	made, err := s.Ask(ctx, &Call{URL: s.Base(sheetsBooks), Sign: s.Bearer, Once: true, JSON: object{
		"properties": object{"title": rows.Title},
		"sheets":     []any{object{"properties": object{"sheetId": rowsSheet, "title": rowsTitle, "gridProperties": size}}},
	}})
	if err != nil {
		return err
	}
	id := plain(At(made, "spreadsheetId"))
	if !workbookID.MatchString(id) {
		return fail(Unexpected, "spreadsheetId")
	}
	rows.Place["spreadsheet"], rows.Place[PlaceURL] = id, "https://docs.google.com/spreadsheets/d/"+id+"/edit"

	return rows.Keep(rows.Place)
}

func (sheetsOut) book(s *Session, place Place) string {
	return s.Base(sheetsBooks) + "/" + url.PathEscape(place["spreadsheet"])
}

func (o sheetsOut) sheets(ctx context.Context, s *Session, place Place) (map[int]area, error) {
	answer, err := s.Ask(ctx, &Call{URL: o.book(s, place), Sign: s.Bearer, Query: url.Values{"fields": {"sheets.properties(sheetId,gridProperties(rowCount,columnCount))"}}})
	if Is(err, Missing) {
		return nil, fail(Missing, "spreadsheet")
	}
	if err != nil {
		return nil, err
	}
	list, _ := List(answer, "sheets")
	sheets := map[int]area{}
	for _, one := range list {
		number := func(path string) int {
			value, err := strconv.Atoi(plain(At(one, "properties."+path)))
			if err != nil {
				return 0 // the first sheet of a spreadsheet has no number in the answer
			}

			return value
		}
		sheets[number("sheetId")] = area{number("gridProperties.rowCount"), number("gridProperties.columnCount")}
	}

	return sheets, nil
}

// change does all of the requests, or none.
func (o sheetsOut) change(ctx context.Context, s *Session, place Place, requests []any) error {
	_, err := s.Do(ctx, &Call{URL: o.book(s, place) + ":batchUpdate", Sign: s.Bearer, Once: true, JSON: object{"requests": requests}})

	return err
}

// fill writes the next sheet. RAW is for a text that begins with "=" to be a text, and never a formula.
func (o sheetsOut) fill(ctx context.Context, s *Session, rows *Rows) error {
	titles := make([]any, len(rows.Columns))
	for i, column := range rows.Columns {
		titles[i] = cutTo(column.Label, mostCellLetters)
	}
	part, size, first := []any{titles}, 0, 1
	send := func() error {
		if len(part) == 0 {
			return nil
		}
		where := fmt.Sprintf("%s!A%d", nextTitle, first)
		_, err := s.Do(ctx, &Call{
			Method: http.MethodPut, URL: o.book(s, rows.Place) + "/values/" + url.PathEscape(where), Sign: s.Bearer,
			Query: url.Values{"valueInputOption": {"RAW"}}, JSON: object{"range": where, "majorDimension": "ROWS", "values": part},
		})
		first += len(part)
		part, size = nil, 0

		return err
	}
	err := rows.Each(func(row []any) error {
		cells := make([]any, len(row))
		for i, value := range row {
			cells[i] = cellOf(value, rows.Columns[i].Type)
		}
		text, err := json.Marshal(cells)
		if err != nil {
			return err
		}
		if size += len(text); size > sheetPart {
			if err := send(); err != nil {
				return err
			}
			size = len(text)
		}
		part = append(part, cells)

		return nil
	})
	if err != nil {
		return err
	}

	return send()
}

// cellOf is a value as a spreadsheet keeps it, where a day is how many went by since 1899-12-30.
func cellOf(value any, kind Type) any {
	switch value := value.(type) {
	case nil:
		return nil
	case int64:
		if kind == Text || value > exactly || value < -exactly {
			return strconv.FormatInt(value, 10)
		}

		return value
	case float64:
		if kind == Text {
			return written(value)
		}

		return value
	case string:
		if kind == Date || kind == Moment {
			if at, ok := clockOf(value); ok {
				return at.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24
			}
		}

		return cutTo(value, mostCellLetters)
	}

	return nil
}
