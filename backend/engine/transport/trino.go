package transport

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/engine/guard"
	"app/engine/sqltext"
)

// trino asks a coordinator of Trino, or of Starburst, over HTTP.
type trino struct {
	client    *http.Client
	source    Source
	address   url.URL
	statement time.Duration
	answer    int
}

func openTrino(source Source, settings Settings) (engine, error) {
	address := url.URL{Scheme: "https", Host: source.address(8443)}
	if source.PlainText {
		address.Scheme, address.Host = "http", source.address(8080)
		if source.Password != "" {
			return nil, &ConnectError{errors.New("a password only goes over HTTPS")}
		}
	}

	return &trino{newClient(settings), source, address, settings.Statement, settings.Answer}, nil
}

// trinoSchema is where the tables without a schema are, in lower case as Trino keeps it.
func (s Source) trinoSchema() string { return strings.ToLower(cmp.Or(s.Schema, "default")) }

type trinoAnswer struct {
	Next    string `json:"nextUri"`
	Columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"columns"`
	Data  [][]jsontext.Value `json:"data"`
	Error *struct {
		Message string `json:"message"`
		Name    string `json:"errorName"`
	} `json:"error"`
}

func (t *trino) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	if t.source.ReadOnly {
		// It has no session that only reads.
		if err := guard.Validate(strings.TrimPrefix(query, "EXPLAIN "), Trino); err != nil {
			return nil, err
		}
	}
	query, err := sqltext.TrimSemicolon(query, Trino) // which it refuses
	if err != nil {
		return nil, err
	}
	if len(args) > 0 {
		values := make([]string, len(args))
		for i, arg := range args {
			if values[i], err = trinoLiteral(arg); err != nil {
				return nil, fmt.Errorf("parameter %d: %w", i+1, err)
			}
		}
		query = "EXECUTE IMMEDIATE " + trinoText(query) + " USING " + strings.Join(values, ", ")
	}

	limited, cancel := context.WithTimeout(ctx, t.statement)
	defer cancel()
	started := time.Now()
	result, next, err := t.collect(limited, query, rows, to)
	if next != "" {
		t.stop(next)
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

// trinoLiteral writes a value where the values go, which is not in the text of the query. A
// quote is the only character with a meaning in a text.
func trinoLiteral(value any) (string, error) {
	written, err := text(value)
	switch value.(type) {
	case nil:
		return "NULL", nil
	case string:
		return trinoText(string(written)), nil
	case float64:
		return "DOUBLE " + trinoText(string(written)), nil
	}

	return string(written), err
}

func trinoText(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

// collect also says where the query goes on, when somebody has to stop it.
func (t *trino) collect(ctx context.Context, query string, rows int, to *sink) (result *Result, next string, err error) {
	result = &Result{to: to}
	answer, err := t.call(ctx, http.MethodPost, "/v1/statement", query)
	for {
		if err != nil {
			return nil, next, err
		}
		if answer.Error != nil {
			err := error(&ServerError{Trino, http.StatusOK, answer.Error.Name, answer.Error.Message})
			if answer.Error.Name == "EXCEEDED_TIME_LIMIT" {
				err = fmt.Errorf("%w: %w", ErrTimeout, err)
			}

			return nil, "", err
		}
		next = ""
		if answer.Next != "" {
			// The server writes the address that it knows itself by, which may be another one.
			address, err := url.Parse(answer.Next)
			if err != nil || !strings.HasPrefix(address.Path, "/v1/statement/") {
				return nil, "", &ServerError{Trino, http.StatusOK, "", "this is not an answer of Trino"}
			}
			next = address.RequestURI()
		}
		if result.Columns == nil && answer.Columns != nil {
			result.Columns = make([]Column, len(answer.Columns))
			for i, column := range answer.Columns {
				result.Columns[i] = Column{column.Name, strings.ToUpper(column.Type)}
			}
		}
		for _, cells := range answer.Data {
			if rows > 0 && len(result.Rows) == rows {
				return result, next, nil
			}
			row := make([]any, len(result.Columns))
			for i := range min(len(row), len(cells)) {
				if row[i], err = trinoValue(result.Columns[i].Type, cells[i]); err != nil {
					return nil, next, err
				}
			}
			if err := result.add(row, t.answer); err != nil {
				return nil, next, err
			}
		}
		if next == "" {
			return result, "", nil
		}
		answer, err = t.call(ctx, http.MethodGet, next, "")
	}
}

// call asks again when the server says that it is busy, which is part of its protocol.
func (t *trino) call(ctx context.Context, method, path, body string) (*trinoAnswer, error) {
	for wait := 50 * time.Millisecond; ; wait *= 2 {
		request, err := http.NewRequestWithContext(ctx, method, t.address.Scheme+"://"+t.address.Host+path, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		for name, value := range map[string]string{
			"User": t.source.Username, "Source": "mad-dash", "Catalog": url.QueryEscape(t.source.Database), "Schema": url.QueryEscape(t.source.trinoSchema()),
			"Time-Zone": "UTC", "Client-Capabilities": "PARAMETRIC_DATETIME",
		} {
			request.Header.Set("X-Trino-"+name, value)
		}
		if t.source.Password != "" {
			request.SetBasicAuth(t.source.Username, t.source.Password)
		}
		most := t.answer
		if most > 0 {
			most = max(most, 16<<20) // it answers in parts of up to this size
		}
		status, _, text, err := send(t.client, request, most)
		if err != nil {
			return nil, err
		}
		switch status {
		case http.StatusOK:
			answer := &trinoAnswer{}
			if err := json.Unmarshal(text, answer); err != nil {
				return nil, &ServerError{Trino, status, "", "this is not an answer of Trino"}
			}

			return answer, nil
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, http.StatusTooManyRequests:
			if wait < 2*time.Second {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(wait):
				}

				continue
			}
		}
		// Whoever answers may be a proxy, with a page.
		return nil, &ConnectError{&ServerError{Trino, status, strconv.Itoa(status), http.StatusText(status)}}
	}
}

// stop ends a query that nobody waits for.
func (t *trino) stop(next string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.address.Scheme+"://"+t.address.Host+next, nil)
	if err != nil {
		return
	}
	request.Header.Set("X-Trino-User", t.source.Username)
	if t.source.Password != "" {
		request.SetBasicAuth(t.source.Username, t.source.Password)
	}
	send(t.client, request, 1<<20)
}

// version reads from the catalog, so that one that is not there is noticed.
func (t *trino) version(ctx context.Context) (string, error) {
	result, err := t.run(ctx, "SELECT version(), count(*) FROM information_schema.schemata", nil, 0, nil)
	if err != nil {
		return "", err
	}
	if len(result.Rows) == 0 {
		return "", errors.New("transport: Trino did not say its version")
	}

	return fmt.Sprint(result.Rows[0][0]), nil
}

func (t *trino) close() { t.client.CloseIdleConnections() }

func trinoValue(kind string, cell jsontext.Value) (any, error) {
	switch cell.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return cell.Kind() == 't', nil
	case '0':
		if number, err := strconv.ParseInt(string(cell), 10, 64); err == nil && kind != "DOUBLE" && kind != "REAL" {
			return number, nil
		}

		return strconv.ParseFloat(string(cell), 64)
	case '"':
	default: // an array, a map or a row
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
	case kind == "DOUBLE" || kind == "REAL": // the ones that JSON does not have
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return plain(kind, number), nil
		}
	case kind == "VARBINARY":
		if raw, err := base64.StdEncoding.DecodeString(text); err == nil {
			return string(raw), nil
		}
	case strings.HasPrefix(kind, "TIMESTAMP") && strings.HasSuffix(kind, "WITH TIME ZONE"):
		if at, ok := trinoMoment(text); ok {
			return moment("DATETIMEOFFSET", at), nil
		}
	case strings.HasPrefix(kind, "TIME") && strings.Contains(text, "."):
		return strings.TrimRight(strings.TrimRight(text, "0"), "."), nil
	}

	return text, nil
}

// trinoMoment reads a moment that ends in the name of its zone, or in its offset.
func trinoMoment(text string) (time.Time, bool) {
	clock, name, _ := cutLast(text, " ")
	zone, err := time.LoadLocation(name)
	if err != nil {
		offset, err := time.Parse("-07:00", name)
		if err != nil {
			return time.Time{}, false
		}
		zone = offset.Location()
	}
	at, err := time.ParseInLocation(time.DateTime, clock, zone) // it takes a fraction too

	return at, err == nil
}

func cutLast(text, separator string) (before, after string, found bool) {
	if i := strings.LastIndex(text, separator); i >= 0 {
		return text[:i], text[i+len(separator):], true
	}

	return text, "", false
}
