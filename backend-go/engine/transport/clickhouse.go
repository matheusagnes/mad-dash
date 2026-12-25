package transport

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type clickHouse struct {
	client    *http.Client
	source    Source
	address   string
	statement time.Duration
}

func openClickHouse(source Source, settings Settings) (engine, error) {
	address := url.URL{Scheme: "https", Host: source.address(8443), Path: "/"}
	if source.PlainText {
		address.Scheme, address.Host = "http", source.address(8123)
	}

	return &clickHouse{newClient(settings), source, address.String(), settings.Statement}, nil
}

func (c *clickHouse) run(ctx context.Context, query string, args []any, rows int) (*Result, error) {
	options, err := c.options(args, rows)
	if err != nil {
		return nil, err
	}
	// The server stops the query first, and says why.
	limited, cancel := context.WithTimeout(ctx, c.statement+time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(limited, http.MethodPost, c.address+"?"+options, strings.NewReader(query))
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(cmp.Or(c.source.Username, "default"), c.source.Password)

	started := time.Now()
	status, header, body, err := send(c.client, request)
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	if status != http.StatusOK {
		return nil, clickHouseError(status, header.Get("X-ClickHouse-Exception-Code"), string(body))
	}
	result, err := clickHouseResult(body, rows)
	if err != nil {
		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// options are in the order the server applies them: nothing can be set after readonly.
func (c *clickHouse) options(args []any, rows int) (string, error) {
	options := []string{
		"database", c.source.Database,
		"default_format", "JSONCompact",
		// Otherwise a query that fails halfway has already answered that all is well.
		"wait_end_of_query", "1",
		"max_execution_time", strconv.FormatFloat(math.Ceil(c.statement.Seconds()), 'f', 0, 64),
		"cancel_http_readonly_queries_on_client_close", "1",
		"output_format_json_quote_64bit_integers", "0",
		"output_format_json_quote_denormals", "1",
		// Otherwise a left join fills with 0 and "" what the other side does not have.
		"join_use_nulls", "1",
	}
	if rows > 0 {
		options = append(options, "max_result_rows", strconv.Itoa(rows), "result_overflow_mode", "break")
	}
	if c.source.ReadOnly {
		options = append(options, "readonly", "1")
	}
	for _, arg := range args {
		named, ok := arg.(sql.NamedArg)
		text, isText := named.Value.(string)
		if !ok || !isText {
			return "", fmt.Errorf("a parameter of ClickHouse is a sql.NamedArg with text, not a %T", arg)
		}
		options = append(options, "param_"+named.Name, text)
	}

	var query strings.Builder
	for i := 0; i < len(options); i += 2 {
		if i > 0 {
			query.WriteByte('&')
		}
		query.WriteString(options[i] + "=" + url.QueryEscape(options[i+1]))
	}

	return query.String(), nil
}

func clickHouseError(status int, code, message string) error {
	// Some versions write the error in the format of the rows.
	var answer struct {
		Exception string `json:"exception"`
	}
	if json.Unmarshal([]byte(message), &answer) == nil && answer.Exception != "" {
		message = answer.Exception
	}
	var err error = &ServerError{ClickHouse, status, code, strings.TrimSpace(message)}
	switch {
	case code == "159":
		err = fmt.Errorf("%w: %w", ErrTimeout, err)
	case code == "516" || status == http.StatusUnauthorized || code == "" && status == http.StatusForbidden:
		err = &ConnectError{err}
	}

	return err
}

func clickHouseResult(body []byte, rows int) (*Result, error) {
	result := &Result{}
	// A query without rows to give, such as an INSERT, has an empty answer.
	if len(strings.TrimSpace(string(body))) == 0 {
		return result, nil
	}
	var answer struct {
		Meta []Column           `json:"meta"`
		Data [][]jsontext.Value `json:"data"`
		// Exception is there when the query failed after it had begun to answer.
		Exception string `json:"exception"`
	}
	if err := json.Unmarshal(body, &answer, json.MatchCaseInsensitiveNames(true)); err != nil || answer.Meta == nil {
		return nil, &ServerError{ClickHouse, http.StatusOK, "", "this is not an answer of ClickHouse"}
	}
	if answer.Exception != "" {
		return nil, &ServerError{ClickHouse, http.StatusOK, "", answer.Exception}
	}

	result.Columns = answer.Meta
	kinds := make([]string, len(answer.Meta))
	for i, column := range answer.Meta {
		kinds[i] = clickHouseKind(column.Type)
	}
	if rows > 0 && len(answer.Data) > rows {
		answer.Data = answer.Data[:rows]
	}
	for _, cells := range answer.Data {
		row := make([]any, len(kinds))
		for i := range row {
			var err error
			if row[i], err = clickHouseValue(kinds[i], cells[i]); err != nil {
				return nil, err
			}
		}
		result.Rows = append(result.Rows, row)
	}

	return result, nil
}

// clickHouseWrapper matches what says how a type is stored, and not what it is.
var clickHouseWrapper = regexp.MustCompile(`^(?:Nullable|LowCardinality)\((.*)\)$`)

func clickHouseKind(kind string) string {
	for {
		inside := clickHouseWrapper.FindStringSubmatch(kind)
		if inside == nil {
			return kind
		}
		kind = inside[1]
	}
}

func clickHouseValue(kind string, cell jsontext.Value) (any, error) {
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
		if strings.HasPrefix(kind, "Float") {
			if number, err := strconv.ParseFloat(text, 64); err == nil {
				return plain(kind, number), nil
			}
		}

		return text, nil
	case '0':
		text := string(cell)
		if strings.HasPrefix(kind, "Decimal") {
			return text, nil
		}
		if number, err := strconv.ParseInt(text, 10, 64); err == nil && !strings.HasPrefix(kind, "Float") {
			return number, nil
		}
		if strings.HasPrefix(kind, "Float") {
			return strconv.ParseFloat(text, 64)
		}

		return text, nil
	default:
		// A list, a tuple, a map or JSON.
		if err := cell.Compact(); err != nil {
			return nil, err
		}

		return string(cell), nil
	}
}

func (c *clickHouse) version(ctx context.Context) (string, error) {
	result, err := c.run(ctx, "SELECT version()", nil, 0)
	if err != nil || len(result.Rows) == 0 {
		return "", err
	}

	return fmt.Sprint(result.Rows[0][0]), nil
}

func (c *clickHouse) close() { c.client.CloseIdleConnections() }
