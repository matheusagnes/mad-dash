package connector

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/intake"
	"app/engine/network"
)

const secret = "k3y-that-nobody-may-see"

// fake is a server that answers like a service, and remembers what it was asked.
type fake struct {
	*httptest.Server
	asked []*http.Request
	slept []time.Duration
}

func serve(t *testing.T, answer http.HandlerFunc) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.asked = append(f.asked, r)
		answer(w, r)
	}))
	t.Cleanup(f.Close)

	return f
}

func (f *fake) session(fields map[string]string) *Session {
	return &Session{
		HTTP: network.ClientFor(&network.Guard{}, 5*time.Second, 1<<20), Secrets: network.ClientForSecrets(&network.Guard{}, 5*time.Second, 1<<20), Fields: fields, FileBytes: 1 << 20,
		Limits: intake.Limits{Rows: 1000, Columns: 50, Expanded: 1 << 20},
		Sleep: func(_ context.Context, d time.Duration) error {
			f.slept = append(f.slept, d)

			return nil
		},
	}
}

func TestAskingAgain(t *testing.T) {
	for what, one := range map[string]struct {
		answers []int
		after   string
		code    string
		slept   string
	}{
		"busy, and then not":       {[]int{429, 200}, "7", "", "[7s]"},
		"out for a moment":         {[]int{503, 500, 200}, "", "", "[1s 4s]"},
		"out":                      {[]int{503, 503, 503}, "", Unavailable, "[1s 4s]"},
		"busy for a long time":     {[]int{429}, "3600", Limited, "[]"},
		"a credential that is off": {[]int{401}, "", Unauthorized, "[]"},
		"not allowed":              {[]int{403}, "", Forbidden, "[]"},
		"not there":                {[]int{404}, "", Missing, "[]"},
		"wrong":                    {[]int{400}, "", Rejected, "[]"},
	} {
		turn := 0
		f := serve(t, func(w http.ResponseWriter, r *http.Request) {
			status := one.answers[min(turn, len(one.answers)-1)]
			turn++
			if one.after != "" {
				w.Header().Set("Retry-After", one.after)
			}
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error": {"code": %d, "status": "SOME_CODE", "message": "the key %s is wrong"}}`, status, r.URL.Query().Get("key"))
		})
		s := f.session(nil)
		_, err := s.Do(t.Context(), &Call{URL: f.URL + "/things?key=" + secret})
		if one.code == "" && err != nil || one.code != "" && !Is(err, one.code) {
			t.Errorf("%s: %v", what, err)
		}
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("%s tells the key: %v", what, err)
		}
		if got := fmt.Sprint(f.slept); got != one.slept {
			t.Errorf("%s: waited %s", what, got)
		}
		if turn != len(one.answers) {
			t.Errorf("%s: asked %d times", what, turn)
		}
		if failure, ok := errors.AsType[*Failure](err); ok && failure.Reason != "SOME_CODE" {
			t.Errorf("%s: %q", what, failure.Reason)
		}
	}
}

func TestAnAccessThatEndsIsRenewedOnce(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	renewals := 0
	s := f.session(nil)
	s.Token = "old"
	s.Renew = func(context.Context) (string, error) { renewals++; return "new", nil }
	if _, err := s.Do(t.Context(), &Call{URL: f.URL, Sign: s.Bearer}); err != nil || renewals != 1 {
		t.Error(err, renewals)
	}
	s.Renew = func(context.Context) (string, error) { renewals++; return "worse", nil }
	s.Token = "old"
	if _, err := s.Do(t.Context(), &Call{URL: f.URL, Sign: s.Bearer}); !Is(err, Unauthorized) || renewals != 2 {
		t.Error(err, renewals)
	}
}

func TestARedirectDoesNotTakeTheKeyAway(t *testing.T) {
	other := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	var to string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, to, http.StatusFound)
		}
	})
	s := f.session(nil)
	s.Token = secret
	for address, code := range map[string]string{
		other.URL + "/there": "", f.URL + "/here": "", f.URL + "/start": Refused, "ftp://example.com": Refused, "http://user:pass@example.com": Refused,
	} {
		to = address
		if _, err := s.Do(t.Context(), &Call{URL: f.URL + "/start", Sign: s.Bearer}); code == "" && err != nil || code != "" && !Is(err, code) {
			t.Errorf("%s: %v", address, err)
		}
	}
	if len(other.asked) != 1 || other.asked[0].Header.Get("Authorization") != "" {
		t.Error("the other server got the key")
	}
	if last := f.asked[len(f.asked)-1]; last.Header.Get("Authorization") == "" {
		t.Error("the same server did not get the key")
	}
}

func TestAnAddressInsideIsRefused(t *testing.T) {
	inside := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Error("it was asked") })
	s := inside.session(nil)
	s.HTTP = network.ClientFor(&network.Guard{BlockPrivate: true}, 5*time.Second, 1<<20)
	for _, address := range []string{inside.URL, "http://localhost:1", "http://169.254.169.254/latest/meta-data", "http://[::1]:80", "http://10.0.0.1"} {
		if _, err := s.Do(t.Context(), &Call{URL: address}); !Is(err, Refused) || err.(*Failure).Reason != "private" {
			t.Errorf("%s: %v", address, err)
		}
	}
	// The guard looks at each jump, and not only at what somebody typed.
	hops := 0
	s.HTTP.Transport = through(func(r *http.Request) (*http.Response, error) {
		if hops++; hops == 1 {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {strings.Replace(inside.URL, "http:", "https:", 1)}}, Body: http.NoBody}, nil
		}

		return network.ClientFor(&network.Guard{BlockPrivate: true}, time.Second, 1<<20).Transport.RoundTrip(r)
	})
	if _, err := s.Do(t.Context(), &Call{URL: "https://public.example"}); !Is(err, Refused) || hops != 2 {
		t.Error(err, hops)
	}
}

func TestAKeyDoesNotGoInTheClear(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	s := f.session(map[string]string{"url": f.URL, "auth": BearerKey, "key": secret})
	if _, err := (rest{}).Check(t.Context(), s); err != nil {
		t.Error("a server of this network was refused:", err)
	}
	// It is refused before anybody is called.
	s.Fields["url"] = "http://8.8.8.8/"
	if _, err := (rest{}).Check(t.Context(), s); !Is(err, Refused) || err.(*Failure).Reason != "insecure" {
		t.Error(err)
	}
	s.Fields["url"], s.Secrets = f.URL, network.ClientForSecrets(&network.Guard{BlockPrivate: true}, 5*time.Second, 1<<20)
	if _, err := (rest{}).Check(t.Context(), s); !Is(err, Refused) || err.(*Failure).Reason != "private" {
		t.Error("the network is closed", err)
	}
	s.Fields = map[string]string{"url": f.URL}
	if _, err := (rest{}).Check(t.Context(), s); err != nil {
		t.Error("there is no key to protect:", err)
	}
}

type through func(*http.Request) (*http.Response, error)

func (f through) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func decoded(t *testing.T, text string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}

	return value
}

func read(t *testing.T, c Connector, s *Session, options map[string]any, change func(*Request)) ([]string, *Next, error) {
	t.Helper()
	account := &Account{ID: "1", Options: options}
	tables, err := c.Tables(account)
	if err != nil {
		return nil, nil, err
	}
	request := &Request{Account: account, Table: &tables[0], Columns: tables[0].Columns, Now: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)}
	if change != nil {
		change(request)
	}
	var rows []string
	next, err := c.Read(t.Context(), s, request, func(row []any) error {
		rows = append(rows, strings.TrimSuffix(fmt.Sprintln(row...), "\n"))

		return nil
	})

	return rows, next, err
}

func TestEachWayOfPaging(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") != secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		query := r.URL.Query()
		number := func(name string) (n int) { fmt.Sscan(query.Get(name), &n); return n }
		start := 0
		switch r.URL.Path {
		case "/v1/pages":
			start = (number("page") - 1) * 2
		case "/v1/offsets":
			start = number("offset")
		default:
			start = number("after")
		}
		items := []string{}
		for id := start + 1; id <= min(start+2, 5); id++ {
			items = append(items, fmt.Sprintf(`{"id": %d, "customer": {"name": "c%d"}}`, id, id))
		}
		next := "null"
		if start+2 < 5 {
			next = fmt.Sprintf(`"%d"`, start+2)
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/v1/links?after=%d>; rel="next", <http://%s/v1/links>; rel="first"`, r.Host, start+2, r.Host))
		}
		fmt.Fprintf(w, `{"data": {"items": [%s]}, "next": %s}`, strings.Join(items, ","), next)
	})
	s := f.session(map[string]string{"url": f.URL + "/v1/", "auth": HeaderKey, "keyName": "X-Key", "key": secret})
	for path, paging := range map[string]string{
		"pages":   `{"kind": "page", "param": "page"}`,
		"offsets": `{"kind": "offset", "param": "offset"}`,
		"cursors": `{"kind": "cursor", "param": "after", "next": "next"}`,
		"links":   `{"kind": "link"}`,
	} {
		rows, next, err := read(t, rest{}, s, decoded(t, `{"table": "t", "path": "`+path+`", "records": "data.items", "paging": `+paging+`, "known": ["id"],
			"columns": [{"name": "id", "from": "id", "type": "integer"}, {"name": "customer", "from": "customer.name", "type": "text"}, {"name": "gone", "from": "gone", "type": "number"}]}`), nil)
		if err != nil || strings.Join(rows, " ") != "1 c1 <nil> 2 c2 <nil> 3 c3 <nil> 4 c4 <nil> 5 c5 <nil>" {
			t.Errorf("%s: %q %v", path, rows, err)

			continue
		}
		if !slices.Equal(next.Missing, []string{"gone"}) || !slices.Equal(next.New, []string{"customer"}) {
			t.Errorf("%s: %+v", path, next)
		}
	}
}

func TestAListThatNeverEndsIsRefused(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"items": [{"id": 1}], "next": "same"}`) })
	options := `{"table": "t", "records": "items", "paging": %s, "columns": [{"name": "id", "from": "id", "type": "integer"}]}`
	_, _, err := read(t, rest{}, f.session(map[string]string{"url": f.URL}), decoded(t, fmt.Sprintf(options, `{"kind": "cursor", "param": "after", "next": "next"}`)), nil)
	if !Is(err, Unexpected) {
		t.Error(err)
	}
	// And an address in the answer does not take the key to another server.
	other := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("another server was asked") })
	f = serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"items": [{"id": 1}], "next": %q}`, other.URL)
	})
	_, _, err = read(t, rest{}, f.session(map[string]string{"url": f.URL}), decoded(t, fmt.Sprintf(options, `{"kind": "link", "next": "next"}`)), nil)
	if !Is(err, Refused) {
		t.Error(err)
	}
	for _, path := range []string{"//evil.example/x", "../../admin", "@evil.example"} {
		written := decoded(t, fmt.Sprintf(options, `null`))
		written["path"] = path
		s := f.session(map[string]string{"url": f.URL + "/api"})
		if call, _, err := (rest{}).call(s, written); err == nil {
			if to, _ := url.Parse(call.URL); "http://"+to.Host != f.URL || !strings.HasPrefix(to.Path, "/api/") {
				t.Errorf("%s goes to %s", path, call.URL)
			}
		}
	}
}

func TestTheRecordsHaveToBeThere(t *testing.T) {
	body := ""
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
	options := decoded(t, `{"table": "t", "records": "data.items", "columns": [{"name": "id", "from": "id", "type": "integer"}]}`)
	for answer, code := range map[string]string{
		`{"data": {"items": []}}`: "", `{"data": {}}`: "", `{"other": []}`: Unexpected, `{"data": {"items": "none"}}`: Unexpected, `<html>`: Unexpected,
		`{"data": {"items": [{"id": "one"}]}}`: Values,
	} {
		body = answer
		if _, _, err := read(t, rest{}, f.session(map[string]string{"url": f.URL}), options, nil); code == "" && err != nil || code != "" && !Is(err, code) {
			t.Errorf("%s: %v", answer, err)
		}
	}
}

func TestOnlyWhatChangedIsAskedFor(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[{"id": 1}]`) })
	options := decoded(t, `{"table": "t", "sinceParam": "updated_min", "sinceFormat": "date", "key": ["id"], "query": [{"name": "status", "value": "any"}], "columns": [{"name": "id", "from": "id", "type": "integer"}]}`)
	_, _, err := read(t, rest{}, f.session(map[string]string{"url": f.URL}), options, func(r *Request) { r.Since = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) })
	if err != nil || f.asked[0].URL.RawQuery != "status=any&updated_min=2026-01-05" {
		t.Error(err, f.asked[0].URL.RawQuery)
	}
	delete(options, "key")
	if _, err := (rest{}).Tables(&Account{Options: options}); !Is(err, Rejected) {
		t.Error("changes without a key were accepted", err)
	}
}

func TestWhatIsInAnAnswerIsGuessed(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"total": 2, "result": {"orders": [
			{"id": 7, "Valor Total": "1.234,56", "when": "2026-01-02", "at": "2026-01-02T10:00:00Z", "customer": {"email": "ana@example.com", "city": "Recife"}, "tags": ["a", "b"], "ok": true, "zip": "01001"},
			{"id": 8, "Valor Total": "10,00", "when": "2026-01-03", "at": null, "customer": {"email": null, "city": "Natal"}, "tags": [], "ok": false, "zip": "50000"}]}}`)
	})
	s := f.session(map[string]string{"url": f.URL})
	preview, err := (rest{}).Explore(t.Context(), s, map[string]any{})
	if err != nil || !slices.Equal(preview.Places, []string{"result.orders"}) {
		t.Fatal(preview, err)
	}
	if preview, err = (rest{}).Explore(t.Context(), s, map[string]any{"records": "result.orders"}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, column := range preview.Columns {
		text := column.Name + ":" + string(column.Type)
		if column.Personal {
			text += "!"
		}
		got = append(got, text)
	}
	if want := "id:integer valor_total:number when:date at:moment customer_email:text! customer_city:text tags:text ok:boolean zip:text"; strings.Join(got, " ") != want {
		t.Errorf("%s\nand not\n%s", got, want)
	}
	if !slices.Equal(preview.Key, []string{"id"}) || preview.Rows[0][6] != `["a","b"]` {
		t.Errorf("%+v", preview)
	}
	if columns := preview.Columns; !columns[1].Comma {
		t.Error("the comma was not seen")
	}
}

func TestValuesAsTheirColumnsKeepThem(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		value any
		to    Type
		want  string
	}{
		{"", Number, "<nil>"}, {nil, Integer, "<nil>"}, {"12.50", Number, "12.5"}, {int64(9007199254740993), Integer, "9007199254740993"}, {int64(9007199254740993), Text, "9007199254740993"},
		{"NaN", Number, "no"}, {"1e999", Number, "no"}, {1.5, Integer, "no"}, {"abc", Integer, "no"}, {"2026-13-40", Date, "no"},
		{"2026-01-02T01:00:00Z", Date, "2026-01-01"}, {"2026-01-02", Date, "2026-01-02"}, {"20260102", Date, "2026-01-02"}, {int64(20260102), Date, "2026-01-02"}, {"31/12/2025", Date, "2025-12-31"},
		{"2026-01-02 10:00:00", Moment, "2026-01-02 13:00:00"}, {"2026-01-02T10:00:00+0000", Moment, "2026-01-02 10:00:00"}, {int64(1767348000), Moment, "2026-01-02 10:00:00"}, {int64(1767348000000), Moment, "2026-01-02 10:00:00"},
		{"true", Boolean, "true"}, {int64(0), Boolean, "false"}, {"maybe", Boolean, "no"}, {"", Text, ""},
	} {
		got := "no"
		if value, ok := Cast(one.value, one.to, zone); ok {
			got = fmt.Sprint(value)
		}
		if got != one.want {
			t.Errorf("%#v as %s is %s, and not %s", one.value, one.to, got, one.want)
		}
	}
	if text := unComma("R$ 1.234,56"); text != "1234.56" {
		t.Error(text)
	}
}

func TestASheetAtAnAddress(t *testing.T) {
	body := "Cidade,Valor,Data\nSão Paulo,\"1.234,50\",31/12/2025\nRecife,\"20,00\",01/01/2026\n"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
	s := f.session(map[string]string{"url": f.URL + "/sales.csv"})
	preview, err := (file{}).Explore(t.Context(), s, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var columns []any
	for _, column := range preview.Columns {
		columns = append(columns, map[string]any{"name": column.Name, "from": column.From, "type": string(column.Type), "comma": column.Comma})
	}
	options := map[string]any{"table": "sales", "columns": columns, "known": []any{"Cidade", "Valor", "Data"}}
	rows, _, err := read(t, file{}, s, options, nil)
	if want := "São Paulo 1234.5 2025-12-31|Recife 20 2026-01-01"; err != nil || strings.Join(rows, "|") != want {
		t.Errorf("%q %v", rows, err)
	}
	// Somebody moves the columns, and puts another one.
	body = "Data,Valor,Vendedor,Cidade\n,\"5,00\",Ana,Natal\n"
	rows, next, err := read(t, file{}, s, options, nil)
	if err != nil || strings.Join(rows, "|") != "Natal 5 <nil>" || len(next.Missing) != 0 || !slices.Equal(next.New, []string{"Vendedor"}) {
		t.Errorf("%q %+v %v", rows, next, err)
	}
	for text, code := range map[string]string{
		"<!DOCTYPE html><title>Sign in</title>": Unexpected, "a,b\n1,2\n": Unexpected, "Cidade,Valor,Data\nx,y,z\n": Values, "PK\x03\x04 not really": Unexpected,
	} {
		body = text
		if _, _, err := read(t, file{}, s, options, nil); !Is(err, code) {
			t.Errorf("%q: %v", text, err)
		}
	}
	s.FileBytes, body = 10, "Cidade,Valor,Data\n"
	if _, _, err := read(t, file{}, s, options, nil); !Is(err, TooLarge) {
		t.Error(err)
	}
}

func TestTheKindsOfASheetAtAnAddress(t *testing.T) {
	old, err := os.ReadFile("../intake/testdata/old.xls")
	if err != nil {
		t.Fatal(err)
	}
	var document bytes.Buffer
	archive := zip.NewWriter(&document)
	for _, part := range [][2]string{
		{"mimetype", "application/vnd.oasis.opendocument.spreadsheet"},
		{"META-INF/manifest.xml", `<m:manifest xmlns:m="urn:m"/>`},
		{"content.xml", `<o:d xmlns:o="urn:o" xmlns:t="urn:t" xmlns:x="urn:x"><t:table t:name="One">` +
			`<t:table-row><t:table-cell o:value-type="string"><x:p>Cidade</x:p></t:table-cell></t:table-row>` +
			`<t:table-row><t:table-cell o:value-type="string"><x:p>Recife</x:p></t:table-cell></t:table-row></t:table></o:d>`},
	} {
		file, err := archive.CreateHeader(&zip.FileHeader{Name: part[0], Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		file.Write([]byte(part[1]))
	}
	archive.Close()

	var body []byte
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(body) })
	s := f.session(map[string]string{"url": f.URL + "/sales"}) // its name says nothing
	for _, one := range []struct {
		file          []byte
		column, first string
	}{{old, "Produto", "Café"}, {document.Bytes(), "Cidade", "Recife"}} {
		body = one.file
		options := map[string]any{"table": "sales", "columns": []any{map[string]any{"name": "a", "from": one.column, "type": "text"}}}
		if rows, _, err := read(t, file{}, s, options, nil); err != nil || len(rows) == 0 || rows[0] != one.first {
			t.Errorf("%s: %q %v", one.column, rows, err)
		}
	}
}

const workbookKey = "1AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"

func TestAGoogleSheet(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch {
		case r.Header.Get("Authorization") != "Bearer "+secret:
			w.WriteHeader(http.StatusUnauthorized)
		case strings.HasPrefix(r.URL.Path, "/v4/"+workbookKey+"/values/"):
			if query.Get("valueRenderOption") != "UNFORMATTED_VALUE" || query.Get("dateTimeRenderOption") != "SERIAL_NUMBER" {
				t.Error(query)
			}
			area := strings.TrimPrefix(r.URL.Path, "/v4/"+workbookKey+"/values/")
			switch {
			case area == "'Vendas ''26'!2:2":
				fmt.Fprint(w, `{"range": "x", "majorDimension": "ROWS", "values": [["Dia", "Valor", "Quando", "Obs"]]}`)
			case strings.HasSuffix(area, "!2:502"):
				fmt.Fprint(w, `{"values": [["Dia", "Valor", "Quando", "Obs"], [46023, 10.5, 46023.5, "a"], [46024, 1234567, 46024.25]]}`)
			case strings.HasSuffix(area, "!3:5002"):
				fmt.Fprint(w, `{"values": [[46023, 10.5, 46023.5, "a"], [], [46024, "#DIV/0!", 46024.25]]}`)
			case strings.HasSuffix(area, "!5003:6000"):
				fmt.Fprint(w, `{"range": "x", "majorDimension": "ROWS"}`)
			default:
				t.Error(area)
			}
		case query.Get("ranges") != "":
			fmt.Fprint(w, `{"sheets": [{"data": [{"rowData": [{"values": [{"effectiveFormat": {"numberFormat": {"type": "DATE"}}}, {"effectiveFormat": {"numberFormat": {"type": "CURRENCY"}}}, {"effectiveFormat": {"numberFormat": {"type": "DATE_TIME"}}}]}]}]}]}`)
		default:
			fmt.Fprint(w, `{"properties": {"title": "Loja", "timeZone": "America/Sao_Paulo"}, "sheets": [{"properties": {"title": "Capa", "sheetType": "GRID", "gridProperties": {"rowCount": 10}}},
				{"properties": {"title": "Gráfico", "sheetType": "OBJECT"}}, {"properties": {"title": "Vendas '26", "sheetType": "GRID", "gridProperties": {"rowCount": 6000}}}]}`)
		}
	})
	s := f.session(nil)
	s.Token, s.Bases = secret, map[string]string{sheetsAPI: f.URL + "/v4/"}
	options := map[string]any{"spreadsheet": "https://docs.google.com/spreadsheets/d/" + workbookKey + "/edit#gid=0", "sheet": "Vendas '26", "header": int64(2), "table": "sales"}
	preview, err := (googleSheets{}).Explore(t.Context(), s, options)
	if err != nil || !slices.Equal(preview.Places, []string{"Capa", "Vendas '26"}) {
		t.Fatal(preview, err)
	}
	var columns []any
	var got []string
	for _, column := range preview.Columns {
		got = append(got, fmt.Sprint(column.Name, ":", column.Type, column.Money))
		columns = append(columns, map[string]any{"name": column.Name, "from": column.From, "type": string(column.Type)})
	}
	if strings.Join(got, " ") != "dia:datefalse valor:numbertrue quando:momentfalse obs:textfalse" {
		t.Error(got)
	}
	options["columns"] = columns
	rows, _, err := read(t, googleSheets{}, s, options, nil)
	// The day 46023 is the first of 2026, and the hours are the ones of the workbook.
	if want := "2026-01-01 10.5 2026-01-01 15:00:00 a|2026-01-02 <nil> 2026-01-02 09:00:00 <nil>"; err != nil || strings.Join(rows, "|") != want {
		t.Errorf("%q %v", rows, err)
	}
	for _, address := range []string{"https://evil.example/spreadsheets/d/" + workbookKey, "../" + workbookKey, "short", "https://docs.google.com.evil.example/spreadsheets/d/" + workbookKey} {
		if _, err := workbook(address); err == nil {
			t.Errorf("%s was accepted", address)
		}
	}
}

func TestSigningInToAService(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	answer, status := `{"access_token": "a1", "refresh_token": "r1", "expires_in": 3600, "scope": "one two"}`, 200
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	})
	login := &OAuth{App: "x", Authorize: "https://service.example/authorize", Token: "https://service.example/token", Scopes: []string{"one", "two"}, PKCE: true, Params: map[string]string{"prompt": "consent"}}
	s := f.session(nil)
	s.Bases = map[string]string{login.Token: f.URL}
	app := &App{ClientID: "client", ClientSecret: secret}
	address, err := url.Parse(login.Start(s, app, "https://studio.example/connectors/callback", "state", "verifier"))
	if err != nil {
		t.Fatal(err)
	}
	// The challenge of "verifier", as RFC 7636 makes it.
	if got := address.Query().Encode(); address.Host != "service.example" || strings.Contains(got, secret) ||
		got != "client_id=client&code_challenge=iMnq5o6zALKXGivsnlom_0F5_WYda32GHkxlV7mq7hQ&code_challenge_method=S256&prompt=consent&redirect_uri=https%3A%2F%2Fstudio.example%2Fconnectors%2Fcallback&response_type=code&scope=one+two&state=state" {
		t.Error(address)
	}
	tokens, err := login.Finish(t.Context(), s, app, "https://studio.example/connectors/callback", "code", "verifier", now)
	if err != nil || tokens.Access != "a1" || tokens.Refresh != "r1" || !tokens.Until.Equal(now.Add(time.Hour)) || !slices.Equal(tokens.Scopes, []string{"one", "two"}) {
		t.Fatal(tokens, err)
	}
	if form := f.asked[0].PostForm; form.Get("code_verifier") != "verifier" || form.Get("client_secret") != secret || form.Get("grant_type") != "authorization_code" {
		t.Error(form)
	}
	// Some services give another way to renew each time, and some keep the one from before.
	answer = `{"access_token": "a2", "expires_in": 3600}`
	if tokens, err = login.Renew(t.Context(), s, app, tokens, now); err != nil || tokens.Access != "a2" || tokens.Refresh != "r1" {
		t.Error(tokens, err)
	}
	answer = `{"access_token": "a3", "refresh_token": "r3", "expires_in": "3600"}`
	if tokens, err = login.Renew(t.Context(), s, app, tokens, now); err != nil || tokens.Refresh != "r3" || tokens.Until.IsZero() {
		t.Error(tokens, err)
	}
	status = 400
	for text, code := range map[string]string{
		`{"error": "invalid_grant", "error_description": "Token ` + secret + ` has been revoked."}`: Unauthorized, `{"error": "invalid_client"}`: Rejected,
	} {
		answer = text
		if _, err := login.Renew(t.Context(), s, app, tokens, now); !Is(err, code) || strings.Contains(err.Error(), secret) {
			t.Error(err)
		}
	}
	if _, err := login.Renew(t.Context(), s, app, &Tokens{Access: "a"}, now); !Is(err, Unauthorized) {
		t.Error(err)
	}
}

func TestWhatIsTypedInAConnection(t *testing.T) {
	spec := rest{}.Spec()
	for _, one := range []struct{ wrong, url, auth, keyName, key string }{
		{"", "https://api.example.com/v1", "none", "", ""}, {"", "https://api.example.com", "header", "X-Api-Key", "k"},
		{"url", "", "none", "", ""}, {"url", "ftp://x", "none", "", ""}, {"url", "https://user:pass@example.com", "none", "", ""}, {"auth", "https://x.example", "magic", "", ""},
		{"keyName", "https://x.example", "header", "X Key", "k"}, {"keyName", "https://x.example", "query", "", "k"}, {"key", "https://x.example", "bearer", "", ""},
		{"key", "https://x.example", "bearer", "", "a\r\nX-Other: 1"},
	} {
		if got := Valid(spec, map[string]string{"url": one.url, "auth": one.auth, "keyName": one.keyName, "key": one.key}); got != one.wrong {
			t.Errorf("%+v: %q", one, got)
		}
	}
}

func TestEveryConnectorSaysWhatItIs(t *testing.T) {
	names := map[string]bool{}
	for _, service := range All {
		spec := service.Spec()
		if names[spec.Name] || SafeName(spec.Name) != spec.Name || spec.Title == "" || !strings.HasPrefix(spec.Docs, "https://") || spec.Category == "" || spec.Hours < 1 {
			t.Errorf("%+v", spec)
		}
		names[spec.Name] = true
		if login := spec.Auth.OAuth; login != nil && (OAuthOf(login.App) == nil || !strings.HasPrefix(login.Token, "https://") || !strings.HasPrefix(login.Authorize, "https://")) {
			t.Errorf("%s: %+v", spec.Name, login)
		}
		if _, ok := service.(Explorer); ok {
			continue
		}
		tables, err := Tables(service, &Account{ID: "1", Options: map[string]any{}})
		if err != nil || len(tables) == 0 {
			t.Errorf("%s: %v", spec.Name, err)
		}
		for _, table := range tables {
			if table.Mode == Changed && len(table.Key) == 0 || (table.Mode == Window || table.Mode == Daily) && table.Column(table.Date) == nil {
				t.Errorf("%s.%s cannot be delivered", spec.Name, table.Name)
			}
			for _, column := range table.Columns {
				if Title(column.Name, "en") == "" || Title(column.Name, "pt-BR") == "" || Title(column.Name, "es") == "" || Title(column.Name, "fr") == "" || SafeName(column.Name) != column.Name {
					t.Errorf("%s.%s.%s has no title in words.go", spec.Name, table.Name, column.Name)
				}
				if number := column.Type == Integer || column.Type == Number; !column.Adds() && (!number || column.Money || Note(column.Name, "pt-BR") == "" || Note(column.Name, "es") == "" || Note(column.Name, "fr") == "") {
					t.Errorf("%s.%s.%s says that it does not add up", spec.Name, table.Name, column.Name)
				}
			}
			if Title(table.Name, "en") == "" {
				t.Errorf("%s.%s has no title in words.go", spec.Name, table.Name)
			}
		}
	}
}
