package connector

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// given are rows to send, and where Keep wrote their place.
func given(titles []string, before map[string]Type, place Place, all ...[]any) *Rows {
	shape := &Shape{}
	for _, row := range all {
		shape.See(row)
	}
	rows := &Rows{Title: "Sales", Columns: shape.Columns(titles, before), Count: len(all), Place: place, Mark: "01abc"}
	rows.Each = func(row func([]any) error) error {
		for _, one := range all {
			if err := row(one); err != nil {
				return err
			}
		}

		return nil
	}
	rows.Keep = func(Place) error { return nil }

	return rows
}

func TestWhatTheColumnsOfSomeRowsAre(t *testing.T) {
	types := func(columns []Column) []Type {
		var found []Type
		for _, column := range columns {
			found = append(found, column.Type)
		}

		return found
	}
	titles := []string{"Dia", "Hora", "Total", "Média", "Nome", "Nome", "Vazia", "2ª"}
	first := given(titles, nil, nil,
		[]any{"2026-12-26", "2026-12-26 10:30:00", int64(1), 1.5, "Ana", int64(3), nil, "2026-02-30"},
		[]any{"2026-12-27", "2026-12-26", int64(2), int64(1), "=1+1", "x", nil, nil}).Columns
	if got, want := types(first), []Type{Date, Moment, Integer, Number, Text, Text, Text, Text}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if first[4].Name != "nome" || first[5].Name != "nome_2" || first[7].Name != "c_2a" || first[1].Label != "Hora" {
		t.Errorf("%+v", first)
	}
	// A day without rows, or with only whole numbers, does not change what the columns are.
	for what, rows := range map[string][][]any{
		"no rows": nil, "empty": {{nil, nil, nil, nil, nil, nil, nil, nil}}, "whole": {{"2026-12-26", "2026-12-26", int64(1), int64(1), "a", "b", nil, nil}},
	} {
		if got, want := types(given(titles, TypesOf(first), nil, rows...).Columns), types(first); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}
}

// book is a spreadsheet of Google that does what it is asked.
type book struct {
	t      *testing.T
	sheets map[int]*page
	made   int
	broken string // the kind of request that fails
}

type page struct {
	title         string
	rows, columns int
	cells         map[[2]int]any
	formats       map[int]string
}

func (b *book) answer(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer token" {
		w.WriteHeader(http.StatusUnauthorized)

		return
	}
	body, _ := io.ReadAll(r.Body)
	var sent struct {
		Sheets   []struct{ Properties property }
		Values   [][]any
		Range    string
		Requests []request
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &sent, json.MatchCaseInsensitiveNames(true)); err != nil {
			b.t.Error(err, string(body))
		}
	}
	add := func(p property) {
		if b.sheets[p.SheetID] != nil {
			b.t.Errorf("there is a sheet %d already", p.SheetID)
		}
		b.sheets[p.SheetID] = &page{p.Title, p.GridProperties.RowCount, p.GridProperties.ColumnCount, map[[2]int]any{}, map[int]string{}}
	}
	path := strings.TrimPrefix(r.URL.Path, "/books")
	const id = "/spreadsheet-of-the-tests"
	switch {
	case r.Method == http.MethodPost && path == "":
		b.made++
		b.sheets = map[int]*page{}
		add(sent.Sheets[0].Properties)
		fmt.Fprint(w, `{"spreadsheetId": "spreadsheet-of-the-tests"}`)
	case b.sheets == nil:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error": {"status": "NOT_FOUND"}}`)
	case r.Method == http.MethodGet && path == id:
		list := []any{}
		for number, sheet := range b.sheets {
			list = append(list, object{"properties": object{"sheetId": number, "gridProperties": object{"rowCount": sheet.rows, "columnCount": sheet.columns}}})
		}
		_ = json.MarshalWrite(w, object{"sheets": list})
	case r.Method == http.MethodPut && strings.HasPrefix(path, id+"/values/"):
		if b.broken == "values" {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}
		if r.URL.Query().Get("valueInputOption") != "RAW" || path != id+"/values/"+sent.Range {
			b.t.Error(r.URL)
		}
		first := 0
		fmt.Sscanf(sent.Range, "mad_dash_next!A%d", &first)
		sheet := b.sheets[nextSheet]
		for i, row := range sent.Values {
			for j, value := range row {
				if first+i > sheet.rows || j >= sheet.columns {
					b.t.Errorf("row %d and column %d do not fit in %d by %d", first+i, j, sheet.rows, sheet.columns)
				}
				if value != nil {
					sheet.cells[[2]int{first - 1 + i, j}] = value
				}
			}
		}
		fmt.Fprint(w, `{}`)
	case r.Method == http.MethodPost && path == id+":batchUpdate":
		if b.broken == "copyPaste" && slices.ContainsFunc(sent.Requests, func(r request) bool { return r.CopyPaste != nil }) {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}
		for _, one := range sent.Requests {
			switch {
			case one.DeleteSheet != nil:
				delete(b.sheets, one.DeleteSheet.SheetID)
			case one.AddSheet != nil:
				add(one.AddSheet.Properties)
			case one.UpdateSheetProperties != nil:
				sheet := b.sheets[one.UpdateSheetProperties.Properties.SheetID]
				sheet.rows, sheet.columns = one.UpdateSheetProperties.Properties.GridProperties.RowCount, one.UpdateSheetProperties.Properties.GridProperties.ColumnCount
			case one.UpdateCells != nil:
				sheet := b.sheets[one.UpdateCells.Range.SheetID]
				for at := range sheet.cells {
					if at[0] < one.UpdateCells.Range.EndRowIndex && at[1] < one.UpdateCells.Range.EndColumnIndex {
						delete(sheet.cells, at)
					}
				}
			case one.CopyPaste != nil:
				for at, value := range b.sheets[one.CopyPaste.Source.SheetID].cells {
					b.sheets[one.CopyPaste.Destination.SheetID].cells[at] = value
				}
			case one.RepeatCell != nil:
				b.sheets[one.RepeatCell.Range.SheetID].formats[one.RepeatCell.Range.StartColumnIndex] = one.RepeatCell.Cell.UserEnteredFormat.NumberFormat.Type
			}
		}
		fmt.Fprint(w, `{}`)
	default:
		b.t.Error(r.Method, r.URL)
	}
}

type request struct {
	DeleteSheet *struct {
		SheetID int `json:"sheetId"`
	}
	AddSheet, UpdateSheetProperties *struct{ Properties property }
	UpdateCells                     *struct {
		Range  where
		Fields string
	}
	CopyPaste *struct {
		Source, Destination where
		PasteType           string
	}
	RepeatCell *struct {
		Range where
		Cell  struct {
			UserEnteredFormat struct{ NumberFormat struct{ Type string } }
		}
	}
}

type property struct {
	SheetID        int `json:"sheetId"`
	Title          string
	GridProperties struct{ RowCount, ColumnCount int }
}

type where struct {
	SheetID                                                      int `json:"sheetId"`
	StartRowIndex, EndRowIndex, StartColumnIndex, EndColumnIndex int
}

func (p *page) row(number int) []any {
	row := make([]any, p.columns)
	for i := range row {
		row[i] = p.cells[[2]int{number, i}]
	}

	return row
}

func TestRowsInASpreadsheet(t *testing.T) {
	b := &book{t: t}
	f := serve(t, b.answer)
	s := f.session(nil)
	s.Token, s.Bases = "token", map[string]string{sheetsBooks: f.URL + "/books"}
	s.Lock(sheetsOut{}.Spec())
	place, titles := Place{}, []string{"Day", "Name", "Total"}
	rows := given(titles, nil, place, []any{"2026-12-26", "=1+1", 1.5}, []any{"1900-01-01", nil, int64(2)})
	kept := 0
	rows.Keep = func(Place) error { kept++; return nil }
	if err := (sheetsOut{}).Put(t.Context(), s, rows); err != nil {
		t.Fatal(err)
	}
	is := func(what string, number int, want ...any) {
		t.Helper()
		if got := b.sheets[rowsSheet].row(number); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	is("the titles", 0, "Day", "Name", "Total")
	is("a row", 1, 46382.0, "=1+1", 1.5)
	is("another", 2, 2.0, nil, 2.0)
	if kept != 2 || len(b.sheets) != 1 || b.sheets[rowsSheet].formats[0] != "DATE" || place[PlaceURL] != "https://docs.google.com/spreadsheets/d/spreadsheet-of-the-tests/edit" {
		t.Errorf("kept %d times, %d sheets, %v, %v", kept, len(b.sheets), b.sheets[rowsSheet].formats, place)
	}

	// A formula beside the rows stays, and a row that is gone goes.
	b.sheets[rowsSheet].columns, b.sheets[rowsSheet].cells[[2]int{1, 3}] = 4, "theirs"
	again := given([]string{"Name"}, nil, place, []any{"Ana"})
	if err := (sheetsOut{}).Put(t.Context(), s, again); err != nil {
		t.Fatal(err)
	}
	is("the only column", 0, "Name", nil, nil, nil)
	is("the only row", 1, "Ana", nil, nil, "theirs")
	is("no more rows", 2, nil, nil, nil, nil)

	// Whatever fails in the middle, who reads it has the rows from before, and nothing is made twice.
	for _, broken := range []string{"values", "copyPaste"} {
		b.broken = broken
		if err := (sheetsOut{}).Put(t.Context(), s, given([]string{"Name"}, nil, place, []any{"Bia"})); !Is(err, Unavailable) {
			t.Errorf("%s: %v", broken, err)
		}
		is(broken, 1, "Ana", nil, nil, "theirs")
	}
	b.broken = ""
	if err := (sheetsOut{}).Put(t.Context(), s, given([]string{"Name"}, nil, place, []any{"Bia"})); err != nil {
		t.Fatal(err)
	}
	is("after it is well", 1, "Bia", nil, nil, "theirs")
	delete(b.sheets, rowsSheet)
	if err := (sheetsOut{}).Put(t.Context(), s, given([]string{"Name"}, nil, place)); err != nil {
		t.Fatal(err)
	}
	is("after the sheet was deleted", 0, "Name")

	b.sheets = nil
	if err := (sheetsOut{}).Put(t.Context(), s, again); !Is(err, Missing) || err.(*Failure).Reason != "spreadsheet" || b.made != 1 {
		t.Errorf("after the spreadsheet was deleted: %v, made %d times", err, b.made)
	}
	if err := (sheetsOut{}).Put(t.Context(), s, &Rows{Count: mostSheetCells, Columns: again.Columns, Place: place}); !Is(err, TooLarge) {
		t.Error(err)
	}
}

func TestManyRowsGoInParts(t *testing.T) {
	b := &book{t: t}
	f := serve(t, b.answer)
	s := f.session(nil)
	s.Token, s.Bases = "token", map[string]string{sheetsBooks: f.URL + "/books"}
	var all [][]any
	for i := range 90 {
		all = append(all, []any{int64(i), strings.Repeat("a", 49_000)})
	}
	if err := (sheetsOut{}).Put(t.Context(), s, given([]string{"N", "Text"}, nil, Place{}, all...)); err != nil {
		t.Fatal(err)
	}
	parts := 0
	for _, r := range f.asked {
		if r.Method == http.MethodPut {
			parts++
		}
	}
	for i := range all {
		if got := b.sheets[rowsSheet].cells[[2]int{i + 1, 0}]; got != float64(i) {
			t.Fatalf("row %d has %v", i, got)
		}
	}
	if parts != 3 {
		t.Errorf("%d parts", parts)
	}
}

// warehouse is a dataset of BigQuery.
type warehouse struct {
	t      *testing.T
	url    string
	tables map[string]*loadedTable
	job    struct {
		Configuration struct {
			Load struct {
				Schema           struct{ Fields []struct{ Name, Type string } }
				DestinationTable struct {
					TableID string `json:"tableId"`
				}
				WriteDisposition           string
				DestinationTableProperties struct{ Labels map[string]string }
			}
		}
	}
	bytes  string
	refuse string
}

type loadedTable struct {
	labels  map[string]string
	columns []string
	lines   []string
}

func (h *warehouse) answer(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/token" {
		if r.PostForm.Get("assertion") == "" {
			h.t.Error("no assertion")
		}
		fmt.Fprint(w, `{"access_token": "token", "expires_in": 3599}`)

		return
	}
	if r.Header.Get("Authorization") != "Bearer token" {
		w.WriteHeader(http.StatusUnauthorized)

		return
	}
	table, isTable := strings.CutPrefix(r.URL.Path, "/api/acme-data/datasets/sales/tables/")
	switch {
	case r.URL.Path == "/api/acme-data/datasets/sales":
		fmt.Fprint(w, `{"id": "acme-data:sales"}`)
	case isTable && h.tables[table] != nil:
		_ = json.MarshalWrite(w, object{"labels": h.tables[table].labels})
	case r.Method == http.MethodPost && r.URL.Path == "/upload/acme-data/jobs" && r.URL.Query().Get("uploadType") == "resumable":
		h.bytes = ""
		if err := json.Unmarshal(body, &h.job, json.MatchCaseInsensitiveNames(true)); err != nil {
			h.t.Error(err)
		}
		w.Header().Set("Location", h.url+"/upload/acme-data/jobs?uploadType=resumable&upload_id=u1")
	case r.Method == http.MethodPut && r.URL.Query().Get("upload_id") == "u1":
		span, total, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Content-Range"), "bytes "), "/")
		if want := fmt.Sprintf("%d-%d", len(h.bytes), len(h.bytes)+len(body)-1); span != want && len(body) > 0 {
			h.t.Errorf("got the bytes %s, want %s", span, want)
		}
		h.bytes += string(body)
		if total == "*" {
			if len(body)%(256<<10) != 0 {
				h.t.Errorf("a part has %d bytes", len(body))
			}
			w.WriteHeader(http.StatusPermanentRedirect)

			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"jobReference": {"jobId": "job_1", "location": "southamerica-east1"}, "status": {"state": "RUNNING"}}`)
	case r.URL.Path == "/api/acme-data/jobs/job_1" && r.URL.Query().Get("location") == "southamerica-east1":
		if h.refuse != "" {
			fmt.Fprintf(w, `{"status": {"state": "DONE", "errorResult": {"reason": %q}}}`, h.refuse)

			return
		}
		load := h.job.Configuration.Load
		if load.WriteDisposition != "WRITE_TRUNCATE" {
			h.t.Error(load.WriteDisposition)
		}
		made := &loadedTable{labels: load.DestinationTableProperties.Labels, lines: strings.Split(strings.TrimSuffix(h.bytes, "\n"), "\n")}
		for _, field := range load.Schema.Fields {
			made.columns = append(made.columns, field.Name+" "+field.Type)
		}
		h.tables[load.DestinationTable.TableID] = made
		fmt.Fprint(w, `{"status": {"state": "DONE"}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error": {"errors": [{"reason": "notFound"}]}}`)
	}
}

// keyFile is the one of a service account that nobody has.
func keyFile(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	written, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(object{
		"type": "service_account", "project_id": "acme-data", "client_email": "mad-dash@acme-data.iam.gserviceaccount.com", "private_key_id": "1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: written})),
	})
	if err != nil {
		t.Fatal(err)
	}

	return string(file)
}

func TestRowsInBigQuery(t *testing.T) {
	h := &warehouse{t: t, tables: map[string]*loadedTable{"theirs": {}}}
	f := serve(t, h.answer)
	h.url = f.URL
	s := f.session(map[string]string{"keyFile": keyFile(t), "dataset": "sales"})
	s.Bases = map[string]string{googleTokens: f.URL + "/token", bigQueryAPI: f.URL + "/api", bigQueryUpload: f.URL + "/upload"}
	s.Lock(bigQueryOut{}.Spec())
	if wrong := Valid(bigQueryOut{}.Spec(), s.Fields); wrong != "" {
		t.Error(wrong)
	}
	entered(t, bigQueryOut{}, s)
	if who, err := (bigQueryOut{}).Check(t.Context(), s); err != nil || who.Name != "acme-data.sales" {
		t.Error(who, err)
	}
	place := Place{"table": "daily"}
	titles := []string{"Day", "At", "Total", "Mean", "Name"}
	big := int64(9_007_199_254_740_993)
	rows := given(titles, nil, place, []any{"2026-12-26", "2026-12-26 10:30", big, 1.5, "Ana \"1\"\n"}, []any{"2026-12-27", "2026-12-26T10:30:01.25", int64(2), int64(1), nil})
	if err := (bigQueryOut{}).Put(t.Context(), s, rows); err != nil {
		t.Fatal(err)
	}
	made := h.tables["daily"]
	equal(t, made.columns, nil, "day DATE", "at DATETIME", "total INT64", "mean FLOAT64", "name STRING")
	equal(t, made.lines, nil,
		`{"at":"2026-12-26T10:30:00","day":"2026-12-26","mean":1.5,"name":"Ana \"1\"\n","total":"9007199254740993"}`,
		`{"at":"2026-12-26T10:30:01.25","day":"2026-12-27","mean":1,"total":"2"}`)
	if to, err := url.Parse(place[PlaceURL]); err != nil || to.Query().Get("t") != "daily" || made.labels[bigQueryLabel] != "01abc" {
		t.Error(place, made.labels)
	}

	// The table is theirs, or of other rows.
	other := given(titles, nil, Place{"table": "daily"})
	other.Mark = "01xyz"
	for what, rows := range map[string]*Rows{"theirs": given(titles, nil, Place{"table": "theirs"}), "of other rows": other} {
		if err := (bigQueryOut{}).Put(t.Context(), s, rows); !Is(err, Rejected) || err.(*Failure).Reason != "table_taken" {
			t.Errorf("%s: %v", what, err)
		}
	}
	h.refuse = "accessDenied"
	if err := (bigQueryOut{}).Put(t.Context(), s, rows); !Is(err, Forbidden) {
		t.Error(err)
	}
	h.refuse = ""

	var all [][]any
	for i := range 300 {
		all = append(all, []any{int64(i), strings.Repeat("a", 40_000)})
	}
	if err := (bigQueryOut{}).Put(t.Context(), s, given([]string{"N", "Text"}, nil, Place{"table": "large"}, all...)); err != nil {
		t.Fatal(err)
	}
	if lines := h.tables["large"].lines; len(lines) != 300 || !strings.HasPrefix(lines[299], `{"n":"299"`) {
		t.Errorf("%d lines", len(lines))
	}
	for _, name := range []string{"", "a-b", "x`; DROP", "../jobs"} {
		if err := (bigQueryOut{}).Put(t.Context(), s, given(titles, nil, Place{"table": name})); !Is(err, Rejected) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestADestinationGivesNoRows(t *testing.T) {
	for _, service := range Destinations {
		spec := service.Spec()
		if _, ok := service.(Destination); !ok || Find(spec.Name) == nil || slices.ContainsFunc(All, func(c Connector) bool { return c.Spec().Name == spec.Name }) {
			t.Errorf("%s is not a destination", spec.Name)
		}
		if len(spec.Auth.Asks) == 0 || !strings.HasPrefix(spec.Docs, "https://") || SafeName(spec.Name) != spec.Name {
			t.Errorf("%+v", spec)
		}
		if tables, err := service.Tables(&Account{}); len(tables) != 0 || err != nil {
			t.Errorf("%s has %d tables, %v", spec.Name, len(tables), err)
		}
	}
}
