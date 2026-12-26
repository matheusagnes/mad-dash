package transport

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/engine/guard"
	"app/engine/sqltext"
)

// druid asks a router or a broker of Apache Druid over HTTP.
type druid struct {
	client    *http.Client
	source    Source
	address   string
	statement time.Duration
	answer    int
}

const druidSQL = "/druid/v2/sql"

func openDruid(source Source, settings Settings) (engine, error) {
	address := url.URL{Scheme: "https", Host: source.address(9088)}
	if source.PlainText {
		address.Scheme, address.Host = "http", source.address(8888)
		if source.Password != "" {
			return nil, &ConnectError{errors.New("a password only goes over HTTPS")}
		}
	}

	return &druid{newClient(settings), source, address.String(), settings.Statement, settings.Answer}, nil
}

type druidValue struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

func (d *druid) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	if d.source.ReadOnly {
		// This address only reads, and that includes files and addresses that the query names.
		if err := guard.Validate(strings.TrimPrefix(query, "EXPLAIN PLAN FOR "), Druid); err != nil {
			return nil, err
		}
	}
	values := make([]druidValue, len(args))
	for i, arg := range args {
		written, err := text(arg)
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		switch arg.(type) {
		case nil:
			values[i] = druidValue{"VARCHAR", nil}
		case bool:
			values[i] = druidValue{"BIGINT", map[any]int{true: 1}[arg]} // which is how it stores them
		case int64, int:
			values[i] = druidValue{"BIGINT", arg}
		case float64:
			values[i] = druidValue{"DOUBLE", arg}
		default:
			values[i] = druidValue{"VARCHAR", string(written)}
		}
	}
	id := rand.Text()
	body, err := json.Marshal(map[string]any{
		"query": query, "parameters": values,
		"resultFormat": "array", "header": true, "typesHeader": true, "sqlTypesHeader": true,
		"context": map[string]any{
			"sqlQueryId": id, "sqlTimeZone": "UTC", "timeout": d.statement.Milliseconds(),
			// Without these it counts and sorts by a guess.
			"useApproximateCountDistinct": false, "useApproximateTopN": false, "useGroupingSetForExactDistinct": true,
		},
	})
	if err != nil {
		return nil, err
	}

	// The server stops the query first, and says why.
	limited, cancel := context.WithTimeout(ctx, d.statement+time.Second)
	defer cancel()
	started := time.Now()
	result, whole, err := d.collect(limited, body, rows, to)
	if !whole {
		d.stop(id)
	}
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil && !gaveUp(err) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// collect also says whether the server has nothing left to do.
func (d *druid) collect(ctx context.Context, body []byte, rows int, to *sink) (result *Result, whole bool, err error) {
	request, err := d.request(ctx, http.MethodPost, druidSQL, bytes.NewReader(body))
	if err != nil {
		return nil, true, err
	}
	response, err := answered(d.client, request)
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		text, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))

		return nil, true, cmp.Or(err, druidError(response.StatusCode, text))
	}

	result = &Result{to: to}
	from := io.Reader(response.Body)
	if to == nil && d.answer > 0 {
		from = &limitedReader{from, 2*int64(d.answer) + 1<<20} // JSON takes more than its values
	}
	decoder := jsontext.NewDecoder(from)
	broken := func(err error) error {
		if ctx.Err() != nil || errors.Is(err, ErrTooLarge) {
			return err
		}

		return &ServerError{Druid, http.StatusOK, "", "the answer of Druid ended before its last row"}
	}
	if token, err := decoder.ReadToken(); err != nil || token.Kind() != '[' {
		return nil, false, broken(err)
	}
	// The names, the types that it keeps and the ones of SQL.
	var heads [3][]string
	for i := range heads {
		if err := json.UnmarshalDecode(decoder, &heads[i]); err != nil {
			return nil, false, broken(err)
		}
	}
	names, kinds := heads[0], heads[2]
	if len(names) != len(kinds) {
		return nil, false, broken(nil)
	}
	result.Columns = make([]Column, len(names))
	for i, name := range names {
		result.Columns[i] = Column{name, strings.ToUpper(kinds[i])}
	}
	if last := len(names) - 1; last >= 0 && names[last] == sqltext.PageRow {
		result.Columns = result.Columns[:last]
	}
	for decoder.PeekKind() == '[' {
		if rows > 0 && len(result.Rows) == rows {
			return result, false, nil
		}
		var cells []jsontext.Value
		if err := json.UnmarshalDecode(decoder, &cells); err != nil {
			return nil, false, broken(err)
		}
		row := make([]any, len(result.Columns))
		for i := range min(len(row), len(cells)) {
			if row[i], err = druidCell(kinds[i], cells[i]); err != nil {
				return nil, false, err
			}
		}
		if err := result.add(row, d.answer); err != nil {
			return nil, false, err
		}
	}
	if _, err := decoder.ReadToken(); err != nil { // the end of the list
		return nil, false, broken(err)
	}

	return result, true, nil
}

// limitedReader refuses to go on after its limit, instead of saying that it is the end.
type limitedReader struct {
	from io.Reader
	left int64
}

func (r *limitedReader) Read(p []byte) (int, error) {
	n, err := r.from.Read(p)
	if r.left -= int64(n); r.left < 0 {
		return 0, ErrTooLarge
	}

	return n, err
}

func (d *druid) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, d.address+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if d.source.Username != "" {
		request.SetBasicAuth(d.source.Username, d.source.Password)
	}

	return request, nil
}

// druidError reads both ways that its versions have of saying what is wrong.
func druidError(status int, body []byte) error {
	var answer struct {
		Error    string `json:"error"`
		Category string `json:"category"`
		Message  string `json:"errorMessage"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.Error == "" && answer.Message == "" {
		// Whoever answers may be a proxy, with a page.
		return &ConnectError{&ServerError{Druid, status, strconv.Itoa(status), http.StatusText(status)}}
	}
	if answer.Error == "druidException" {
		answer.Error = ""
	}
	err := error(&ServerError{Druid, status, cmp.Or(answer.Category, answer.Error, strconv.Itoa(status)), cmp.Or(answer.Message, answer.Error)})
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden && answer.Category == "":
		return &ConnectError{err}
	case status == http.StatusGatewayTimeout, answer.Category == "TIMEOUT", answer.Error == "Query timeout":
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	}

	return err
}

// stop ends a query that nobody waits for.
func (d *druid) stop(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if request, err := d.request(ctx, http.MethodDelete, druidSQL+"/"+id, nil); err == nil {
		send(d.client, request, 1<<20)
	}
}

func (d *druid) version(ctx context.Context) (string, error) {
	// It says its version to whoever asks, so this only tells whether the login is good.
	if _, err := d.run(ctx, "SELECT 1", nil, 0, nil); err != nil {
		return "", err
	}
	request, err := d.request(ctx, http.MethodGet, "/status", nil)
	if err != nil {
		return "", err
	}
	status, _, body, err := send(d.client, request, 1<<20)
	if err != nil {
		return "", err
	}
	var answer struct {
		Version string `json:"version"`
	}
	if status == http.StatusOK {
		json.Unmarshal(body, &answer) // a login may be good for the queries alone
	}

	return cmp.Or(answer.Version, "Druid"), nil
}

func (d *druid) close() { d.client.CloseIdleConnections() }

func druidCell(kind string, cell jsontext.Value) (any, error) {
	switch cell.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return cell.Kind() == 't', nil
	case '0':
		if number, err := strconv.ParseInt(string(cell), 10, 64); err == nil && !druidFraction(kind) {
			return number, nil
		}

		return strconv.ParseFloat(string(cell), 64)
	case '"':
	default: // an array or a document
		cell = cell.Clone()
		if err := cell.Compact(); err != nil {
			return nil, err
		}

		return string(cell), nil
	}
	var text string
	if err := json.Unmarshal(cell, &text); err != nil {
		return nil, err
	}
	switch {
	case kind == "TIMESTAMP" || kind == "DATE":
		if at, err := time.Parse(time.RFC3339, text); err == nil {
			if kind == "DATE" {
				return at.Format(time.DateOnly), nil
			}

			return at.Format("2006-01-02 15:04:05.999"), nil
		}
	case druidFraction(kind): // the ones that JSON does not have
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return plain(kind, number), nil
		}
	}

	return text, nil
}

func druidFraction(kind string) bool {
	return kind == "DOUBLE" || kind == "FLOAT" || kind == "REAL" || kind == "DECIMAL"
}
