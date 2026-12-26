package connector

import (
	"context"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	googleTokens   = "https://oauth2.googleapis.com/token"
	googleUserinfo = "https://openidconnect.googleapis.com/v1/userinfo"
	sheetsAPI      = "https://sheets.googleapis.com/v4/spreadsheets/"
)

// google is the login that every service of Google has in common. The person chooses the
// permissions of each one.
func google(scopes ...string) *OAuth {
	return &OAuth{
		App: "google", Authorize: "https://accounts.google.com/o/oauth2/v2/auth", Token: googleTokens,
		Revoke: "https://oauth2.googleapis.com/revoke", Scopes: append([]string{"openid", "email"}, scopes...), PKCE: true, Granular: true,
		// Without "consent" the second time that somebody connects gives no way to renew.
		Params: map[string]string{"access_type": "offline", "prompt": "consent select_account"},
	}
}

func googleIdentity(ctx context.Context, s *Session) (*Identity, error) {
	answer, err := s.Ask(ctx, &Call{URL: s.Base(googleUserinfo), Sign: s.Bearer})
	if err != nil {
		return nil, err
	}

	return &Identity{ID: plain(At(answer, "sub")), Name: plain(At(answer, "email"))}, nil
}

type googleSheets struct{}

func (googleSheets) Spec() *Spec {
	return &Spec{
		Name: "google_sheets", Title: "Google Sheets", Category: Files, Version: "v4",
		Docs: "https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets.values/get",
		Auth: Auth{OAuth: google("https://www.googleapis.com/auth/spreadsheets.readonly")}, Hours: 1,
		Limits: []Limit{{Requests: 60, Per: time.Minute}},
	}
}

func (googleSheets) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

func (googleSheets) Accounts(context.Context, *Session) ([]Account, error) { return nil, nil }

func (googleSheets) Tables(account *Account) ([]Table, error) { return file{}.Tables(account) }

var (
	workbookAddress = regexp.MustCompile(`^https://docs\.google\.com/spreadsheets/(?:u/[0-9]+/)?d/([A-Za-z0-9_-]{20,100})(?:[/?#]|$)`)
	workbookID      = regexp.MustCompile(`^[A-Za-z0-9_-]{20,100}$`)
)

// workbook takes the address that people copy from the browser.
func workbook(text string) (string, error) {
	text = strings.TrimSpace(text)
	if found := workbookAddress.FindStringSubmatch(text); found != nil {
		return found[1], nil
	}
	if workbookID.MatchString(text) {
		return text, nil
	}

	return "", fail(Rejected, "spreadsheet")
}

type sheetPlace struct {
	id    string
	title string
	rows  int
	first int // the row with the titles
	zone  *time.Location
	names []string // of every sheet
}

func (googleSheets) find(ctx context.Context, s *Session, options map[string]any) (*sheetPlace, error) {
	id, err := workbook(plain(options["spreadsheet"]))
	if err != nil {
		return nil, err
	}
	answer, err := s.Ask(ctx, &Call{
		URL: s.Base(sheetsAPI) + id, Sign: s.Bearer,
		Query: url.Values{"fields": {"properties(title,timeZone),sheets.properties(title,sheetType,gridProperties(rowCount))"}},
	})
	if err != nil {
		return nil, err
	}
	place := &sheetPlace{id: id, title: plain(options["sheet"]), first: 1, zone: (&Account{Timezone: plain(At(answer, "properties.timeZone"))}).Zone(), names: []string{}}
	if row, err := strconv.Atoi(plain(options["header"])); err == nil && row > 0 && row < 1000 {
		place.first = row
	}
	sheets, _ := List(answer, "sheets")
	for _, sheet := range sheets {
		count, err := strconv.Atoi(plain(At(sheet, "properties.gridProperties.rowCount")))
		if err != nil {
			continue // a chart alone, or a table of BigQuery
		}
		name := plain(At(sheet, "properties.title"))
		place.names = append(place.names, name)
		if place.title == "" {
			place.title = name
		}
		if name == place.title {
			place.rows = count
		}
	}
	if !slices.Contains(place.names, place.title) {
		return nil, fail(Missing, "sheet")
	}

	return place, nil
}

// values reads some rows. The last ones that are empty do not come.
func (googleSheets) values(ctx context.Context, s *Session, place *sheetPlace, from, to int) ([]any, error) {
	area := "'" + strings.ReplaceAll(place.title, "'", "''") + "'!" + strconv.Itoa(from) + ":" + strconv.Itoa(to)
	answer, err := s.Ask(ctx, &Call{
		URL: s.Base(sheetsAPI) + place.id + "/values/" + url.PathEscape(area), Sign: s.Bearer,
		Query: url.Values{"majorDimension": {"ROWS"}, "valueRenderOption": {"UNFORMATTED_VALUE"}, "dateTimeRenderOption": {"SERIAL_NUMBER"}},
	})
	if err != nil {
		return nil, err
	}
	rows, _ := At(answer, "values").([]any)

	return rows, nil
}

func (googleSheets) titles(rows []any) ([]string, error) {
	if len(rows) == 0 {
		return nil, fail(Unexpected, "empty")
	}
	cells, _ := rows[0].([]any)
	if len(cells) == 0 {
		return nil, fail(Unexpected, "empty")
	}
	if len(cells) > 200 {
		return nil, fail(TooLarge, "too_many_columns")
	}
	titles := make([]string, len(cells))
	for i, cell := range cells {
		titles[i] = strings.TrimSpace(plain(cell))
	}

	return titles, nil
}

func (g googleSheets) Explore(ctx context.Context, s *Session, options map[string]any) (*Preview, error) {
	place, err := g.find(ctx, s, options)
	if err != nil {
		return nil, err
	}
	const looked = 500
	rows, err := g.values(ctx, s, place, place.first, place.first+looked)
	if err != nil {
		return nil, err
	}
	titles, err := g.titles(rows)
	if err != nil {
		return nil, err
	}
	formats, err := g.formats(ctx, s, place)
	if err != nil {
		return nil, err
	}
	grid := &grid{}
	_ = grid.title(titles)
	for _, row := range rows[1:] {
		cells, _ := row.([]any)
		_ = grid.see(tidyCells(cells, func(i int) Type { return formats[i].is }))
	}
	preview := grid.preview()
	preview.Places = place.names
	for i := range preview.Columns {
		column := &preview.Columns[i]
		if column.Type == Number || column.Type == Integer {
			column.Money, column.Percent = formats[i].money, formats[i].percent
		}
	}

	return preview, nil
}

type cellFormat struct {
	is             Type
	money, percent bool
}

// formats tells the dates from the numbers: the values of both are numbers.
func (googleSheets) formats(ctx context.Context, s *Session, place *sheetPlace) (map[int]cellFormat, error) {
	area := "'" + strings.ReplaceAll(place.title, "'", "''") + "'!" + strconv.Itoa(place.first+1) + ":" + strconv.Itoa(place.first+20)
	answer, err := s.Ask(ctx, &Call{
		URL: s.Base(sheetsAPI) + place.id, Sign: s.Bearer,
		Query: url.Values{"ranges": {area}, "fields": {"sheets.data.rowData.values.effectiveFormat.numberFormat.type"}},
	})
	if err != nil {
		return nil, err
	}
	formats := map[int]cellFormat{}
	rows, _ := List(answer, "sheets.0.data.0.rowData")
	for _, row := range rows {
		cells, _ := At(row, "values").([]any)
		for i, cell := range cells {
			switch plain(At(cell, "effectiveFormat.numberFormat.type")) {
			case "DATE":
				formats[i] = cellFormat{is: Date}
			case "DATE_TIME":
				formats[i] = cellFormat{is: Moment}
			case "CURRENCY":
				formats[i] = cellFormat{money: true}
			case "PERCENT":
				formats[i] = cellFormat{percent: true}
			}
		}
	}

	return formats, nil
}

// tidyCells writes the dates, which come as the days since the end of 1899, and leaves out
// the errors of the formulas.
func tidyCells(cells []any, typeOf func(int) Type) []any {
	tidy := make([]any, len(cells))
	for i, cell := range cells {
		if text, ok := cell.(string); ok && strings.HasPrefix(text, "#") && slices.Contains(sheetErrors, text) {
			continue
		}
		tidy[i] = cell
		is := typeOf(i)
		if is != Date && is != Moment {
			continue
		}
		days := 0.0
		switch cell := cell.(type) {
		case int64:
			days = float64(cell)
		case float64:
			days = cell
		default:
			continue
		}
		if days < 1 || days > 3e6 {
			continue
		}
		whole, part := math.Modf(days)
		at := time.Date(1899, 12, 30, 0, 0, int(math.Round(part*86400)), 0, time.UTC).AddDate(0, 0, int(whole))
		if is == Date {
			tidy[i] = at.Format(dayText)
		} else {
			tidy[i] = at.Format(momentText)
		}
	}

	return tidy
}

var sheetErrors = []string{"#N/A", "#REF!", "#DIV/0!", "#VALUE!", "#NAME?", "#NUM!", "#NULL!", "#ERROR!"}

func (g googleSheets) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	const block = 5000

	place, err := g.find(ctx, s, r.Account.Options)
	if err != nil {
		return nil, err
	}
	head, err := g.values(ctx, s, place, place.first, place.first)
	if err != nil {
		return nil, err
	}
	titles, err := g.titles(head)
	if err != nil {
		return nil, err
	}
	placed := &placed{mapper: Mapper{Columns: r.Columns, Zone: place.zone}, row: row}
	if err := placed.title(titles); err != nil {
		return nil, err
	}
	types := make([]Type, len(titles))
	for _, column := range r.Columns {
		if i, ok := placed.at[column.From]; ok {
			types[i] = column.Type
		}
	}
	for from := place.first + 1; from <= place.rows; from += block {
		rows, err := g.values(ctx, s, place, from, min(from+block-1, place.rows))
		if err != nil {
			return nil, err
		}
		for _, line := range rows {
			cells, _ := line.([]any)
			cells = tidyCells(cells, func(i int) Type {
				if i < len(types) {
					return types[i]
				}

				return ""
			})
			if !slices.ContainsFunc(cells, func(cell any) bool { return cell != nil && cell != "" }) {
				continue
			}
			if err := placed.put(cells); err != nil {
				return nil, err
			}
		}
	}

	return placed.next(r.Account), nil
}
