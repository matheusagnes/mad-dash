package transport

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// lake asks the engine of ../../../lake, which is in a socket of this machine.
type lake struct {
	client    *http.Client
	address   string
	statement time.Duration
	answer    int
	hidden    []Hidden
}

func openLake(source Source, settings Settings) (engine, error) {
	settings.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", source.Host)
	}

	return &lake{newClient(settings), "http://lake/lakes/" + source.Database + "/query", settings.Statement, settings.Answer, source.Hidden}, nil
}

// lakeRows is for a query whose limit is in the statement: the engine would say that there are more
// rows than this only in the last line, where nobody looks.
const lakeRows = math.MaxInt32

func (l *lake) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	if rows <= 0 {
		rows = lakeRows
	}
	body, err := json.Marshal(struct {
		SQL     string   `json:"sql"`
		Params  []any    `json:"params"`
		Limit   int      `json:"limit"`
		Seconds int      `json:"seconds"`
		Lines   bool     `json:"lines"`
		Hide    []Hidden `json:"hide"`
	}{query, append([]any{}, args...), rows, int(math.Ceil(l.statement.Seconds())), true, l.hidden})
	if err != nil {
		return nil, err
	}
	// The engine stops the query first, and has a few seconds to end one that does not obey.
	limited, cancel := context.WithTimeout(ctx, l.statement+5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(limited, http.MethodPost, l.address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	started := time.Now()
	result := &Result{to: to}
	if err := l.collect(request, result); err != nil {
		if ctx.Err() == nil && limited.Err() != nil && !gaveUp(err) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// lakeFailure is what the engine did not do, and why.
type lakeFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (l *lake) collect(request *http.Request, into *Result) error {
	response, err := answered(l.client, request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	decoder := jsontext.NewDecoder(response.Body)
	if response.StatusCode != http.StatusOK {
		failure := lakeFailure{}
		if err := json.UnmarshalDecode(decoder, &failure); err != nil {
			return &ServerError{Lake, response.StatusCode, "", "this is not an answer of the lake"}
		}

		return failure.err(response.StatusCode)
	}

	var columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.UnmarshalDecode(decoder, &columns); err != nil {
		return cut(err)
	}
	into.Columns = make([]Column, len(columns))
	for i, column := range columns {
		into.Columns[i] = Column{column.Name, column.Type}
	}
	for decoder.PeekKind() == '[' {
		row, err := lakeRow(decoder, into.Columns)
		if err != nil {
			return cut(err)
		}
		if err := into.add(row, l.answer); err != nil {
			return err
		}
	}
	var end struct {
		Failure *lakeFailure `json:"failure"`
	}
	if err := json.UnmarshalDecode(decoder, &end); err != nil {
		return cut(err)
	}
	if end.Failure != nil {
		return end.Failure.err(http.StatusOK)
	}

	return nil
}

// cut is for an answer that ends in the middle: the engine did.
func cut(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &ServerError{Lake, http.StatusOK, "stopped", "the engine stopped in the middle of the answer"}
	}

	return err
}

func (f lakeFailure) err(status int) error {
	failed := &ServerError{Lake, status, f.Code, f.Message}
	switch f.Code {
	case "timeout":
		return fmt.Errorf("%w: %w", ErrTimeout, failed)
	case "too_large", "memory":
		return fmt.Errorf("%w: %w", ErrTooLarge, failed)
	case "busy", "stopped", "store":
		return &ConnectError{failed}
	}

	return failed
}

func lakeRow(from *jsontext.Decoder, columns []Column) ([]any, error) {
	if _, err := from.ReadToken(); err != nil {
		return nil, err
	}
	row := make([]any, len(columns))
	for i := range row {
		cell, err := from.ReadValue()
		if err != nil {
			return nil, err
		}
		if row[i], err = lakeValue(columns[i].Type, cell); err != nil {
			return nil, err
		}
	}
	_, err := from.ReadToken()

	return row, err
}

func lakeValue(kind string, cell jsontext.Value) (any, error) {
	switch cell.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return cell.Kind() == 't', nil
	case '"':
		var text string
		if err := json.Unmarshal(cell, &text); err != nil {
			return nil, err
		}

		return lakeMoment(kind, text), nil
	case '0':
		text := string(cell)
		switch {
		case kind == "DOUBLE" || kind == "FLOAT":
			return strconv.ParseFloat(text, 64)
		case strings.HasPrefix(kind, "DECIMAL"):
			return text, nil
		}
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number, nil
		}

		return text, nil
	}
	// A list, a structure or a map.
	cell = cell.Clone()
	err := cell.Compact()

	return string(cell), err
}

// lakeMoment writes a date the way that DuckDB does, and not as JSON usually has it.
func lakeMoment(kind, text string) string {
	day, clock, found := strings.Cut(text, "T")
	if !found {
		return text
	}
	clock = strings.TrimSuffix(clock, "Z")
	switch kind {
	case "DATE":
		return day
	case "TIME":
		return clock
	case "TIMESTAMPTZ":
		return day + " " + clock + "+00"
	case "TIMESTAMP", "TIMESTAMP_S", "TIMESTAMP_MS", "TIMESTAMP_NS":
		return day + " " + clock
	}

	return text
}

func (l *lake) version(ctx context.Context) (string, error) {
	_, err := l.run(ctx, "SELECT 1", nil, 1, nil)

	return "DuckDB", err
}

func (l *lake) close() { l.client.CloseIdleConnections() }
