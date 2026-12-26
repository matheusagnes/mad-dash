package transport

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const snowflakeSuffix = ".snowflakecomputing.com"

var (
	snowflakeHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	snowflakeName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)
)

type snowflake struct {
	client    *http.Client
	address   string
	context   map[string]string // where each statement runs
	token     *bearer
	statement time.Duration
	answer    int
}

func snowflakeAccount(host string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimRight(host, "/")), "https://"), snowflakeSuffix)
}

func openSnowflake(source Source, settings Settings) (engine, error) {
	account := snowflakeAccount(source.Host)
	if !snowflakeHost.MatchString(account) {
		return nil, &ConnectError{fmt.Errorf("%q is not the name of an account", source.Host)}
	}
	key, err := readKey(source.Credentials, source.Password)
	if err != nil {
		return nil, &ConnectError{err}
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}

	s := &snowflake{
		client: newClient(settings), address: settings.base("https://"+account+snowflakeSuffix) + "/api/v2/statements",
		context: map[string]string{}, statement: settings.Statement, answer: settings.Answer,
	}
	for part, name := range map[string]string{
		"database": source.Database, "schema": source.schema(), "warehouse": source.Warehouse, "role": source.Role,
	} {
		if name == "" {
			continue
		}
		if s.context[part], err = storedName(name); err != nil {
			return nil, &ConnectError{fmt.Errorf("%s: %w", part, err)}
		}
	}

	// An old name of an account has its region after a dot, which is not part of who we are.
	account, _, _ = strings.Cut(account, ".")
	who := strings.ToUpper(account + "." + strings.Trim(source.Username, `"`))
	sum := sha256.Sum256(public)
	s.token = &bearer{mint: func(context.Context) (string, time.Duration, error) {
		now := time.Now()
		token, err := signToken(key, map[string]string{}, map[string]any{
			"iss": who + ".SHA256:" + base64.StdEncoding.EncodeToString(sum[:]), "sub": who,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		})

		return token, time.Hour, err
	}}

	return s, nil
}

func (s Source) schema() string { return cmp.Or(s.Schema, "PUBLIC") }

// storedName is how Snowflake keeps a name: in upper case, unless it is written in quotes.
func storedName(name string) (string, error) {
	if snowflakeName.MatchString(name) {
		return strings.ToUpper(name), nil
	}
	if inside, ok := strings.CutPrefix(name, `"`); ok {
		if inside, ok = strings.CutSuffix(inside, `"`); ok && inside != "" {
			return strings.ReplaceAll(inside, `""`, `"`), nil
		}
	}

	return "", fmt.Errorf("%q needs double quotes, or only letters, digits and _", name)
}

type snowflakeAnswer struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Handle  string `json:"statementHandle"`
	Meta    struct {
		Columns []struct {
			Name  string `json:"name"`
			Type  string `json:"type"`
			Scale int    `json:"scale"`
		} `json:"rowType"`
		Partitions []struct{} `json:"partitionInfo"`
	} `json:"resultSetMetaData"`
	Data [][]*string `json:"data"`
}

func (s *snowflake) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	// The server stops the statement first, and says why.
	limited, cancel := context.WithTimeout(ctx, s.statement+5*time.Second)
	defer cancel()
	started := time.Now()
	result, err := s.collect(limited, query, args, rows, to)
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// statementOf is a query as Snowflake takes it.
func (s *snowflake) statementOf(query string, args []any, rows int) (map[string]any, error) {
	body := map[string]any{"statement": query, "timeout": int64(math.Ceil(s.statement.Seconds()))}
	parameters := map[string]string{"multi_statement_count": "1", "timezone": "UTC", "binary_output_format": "HEX"}
	if rows > 0 {
		parameters["rows_per_resultset"] = strconv.Itoa(rows)
	}
	body["parameters"] = parameters
	for part, name := range s.context {
		body[part] = name
	}
	if len(args) > 0 {
		values := map[string]any{}
		for i, arg := range args {
			text, err := text(arg)
			if err != nil {
				return nil, fmt.Errorf("parameter %d: %w", i+1, err)
			}
			kind, value := "TEXT", any(string(text))
			switch arg.(type) {
			case nil:
				value = nil
			case bool:
				kind = "BOOLEAN"
			case int, int64:
				kind = "FIXED"
			case float64:
				kind = "REAL"
			}
			values[strconv.Itoa(i+1)] = map[string]any{"type": kind, "value": value}
		}
		body["bindings"] = values
	}

	return body, nil
}

func (s *snowflake) collect(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	body, err := s.statementOf(query, args, rows)
	if err != nil {
		return nil, err
	}
	answer, running, err := s.call(ctx, http.MethodPost, "", body)
	handle := ""
	for wait := 100 * time.Millisecond; err == nil && running; wait = min(2*wait, 2*time.Second) {
		handle = cmp.Or(answer.Handle, handle)
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(wait):
			answer, running, err = s.call(ctx, http.MethodGet, "/"+url.PathEscape(handle), nil)
		}
	}
	if err != nil {
		if handle != "" && ctx.Err() != nil {
			s.stop(handle)
		}

		return nil, err
	}

	result := &Result{Columns: make([]Column, len(answer.Meta.Columns)), to: to}
	for i, column := range answer.Meta.Columns {
		result.Columns[i] = Column{column.Name, strings.ToUpper(column.Type)}
	}
	kinds := answer.kinds()
	handle = answer.Handle
	for part := 1; ; part++ {
		if err := result.addSnowflake(kinds, answer.Data, s.answer); err != nil {
			return nil, err
		}
		if part >= len(answer.Meta.Partitions) || rows > 0 && len(result.Rows) >= rows {
			return result, nil
		}
		next, _, err := s.call(ctx, http.MethodGet, "/"+url.PathEscape(handle)+"?partition="+strconv.Itoa(part), nil)
		if err != nil {
			return nil, err
		}
		answer.Data = next.Data
	}
}

// kinds are the types of the columns, where a whole number has one of its own.
func (a *snowflakeAnswer) kinds() []string {
	kinds := make([]string, len(a.Meta.Columns))
	for i, column := range a.Meta.Columns {
		if kinds[i] = strings.ToUpper(column.Type); kinds[i] == "FIXED" && column.Scale == 0 {
			kinds[i] = "INTEGER"
		}
	}

	return kinds
}

func (r *Result) addSnowflake(kinds []string, data [][]*string, most int) error {
	for _, cells := range data {
		row := make([]any, len(kinds))
		for i := range min(len(kinds), len(cells)) {
			if cells[i] != nil {
				row[i] = snowflakeValue(kinds[i], *cells[i])
			}
		}
		if err := r.add(row, most); err != nil {
			return err
		}
	}

	return nil
}

// call asks once more with a new token when the one it had is not taken.
func (s *snowflake) call(ctx context.Context, method, path string, body any) (answer *snowflakeAnswer, running bool, err error) {
	var content []byte
	if body != nil {
		if content, err = json.Marshal(body); err != nil {
			return nil, false, err
		}
	}
	for again := false; ; again = true {
		token, err := s.token.get(ctx)
		if err != nil {
			return nil, false, err
		}
		request, err := http.NewRequestWithContext(ctx, method, s.address+path, bytes.NewReader(content))
		if err != nil {
			return nil, false, err
		}
		for name, value := range map[string]string{
			"Authorization": "Bearer " + token, "X-Snowflake-Authorization-Token-Type": "KEYPAIR_JWT",
			"Content-Type": "application/json", "Accept": "application/json", "User-Agent": "mad-dash",
		} {
			request.Header.Set(name, value)
		}
		status, _, text, err := send(s.client, request, s.answer)
		if err != nil {
			return nil, false, err
		}
		if status == http.StatusUnauthorized && !again {
			s.token.refuse(token)
			continue
		}
		answer = &snowflakeAnswer{}
		if err := json.Unmarshal(text, answer); err != nil && status < 300 {
			return nil, false, &ServerError{Snowflake, status, "", "this is not an answer of Snowflake"}
		}
		switch {
		case status == http.StatusOK:
			return answer, false, nil
		// Asking how it goes may be answered with 429 while it runs.
		case status == http.StatusAccepted || status == http.StatusTooManyRequests && method == http.MethodGet:
			return answer, true, nil
		}
		err = &ServerError{Snowflake, status, answer.Code, cmp.Or(answer.Message, http.StatusText(status))}
		switch status {
		case http.StatusUnauthorized:
			err = &ConnectError{err}
		case http.StatusRequestTimeout:
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, false, err
	}
}

// stop ends a statement nobody waits for: the warehouse is charged while it runs.
func (s *snowflake) stop(handle string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.call(ctx, http.MethodPost, "/"+url.PathEscape(handle)+"/cancel", nil)
}

func (s *snowflake) version(ctx context.Context) (string, error) {
	result, err := s.run(ctx, "SELECT CURRENT_VERSION()", nil, 0, nil)
	if err != nil {
		return "", err
	}
	if len(result.Rows) == 0 {
		return "", errors.New("transport: Snowflake did not say its version")
	}

	return fmt.Sprint(result.Rows[0][0]), nil
}

func (s *snowflake) close() { s.client.CloseIdleConnections() }

// snowflakeValue reads the text Snowflake sends for everything. What it does not
// understand stays as it came.
func snowflakeValue(kind, text string) any {
	switch kind {
	case "INTEGER":
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
	case "REAL":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return plain(kind, number)
		}
	case "BOOLEAN":
		return text == "true"
	case "DATE":
		if days, err := strconv.ParseInt(text, 10, 64); err == nil {
			return moment(kind, time.Unix(days*24*60*60, 0).UTC())
		}
	case "TIME", "TIMESTAMP_NTZ", "TIMESTAMP_LTZ":
		if at, ok := snowflakeMoment(text); ok {
			return moment(kind, at)
		}
	case "TIMESTAMP_TZ":
		seconds, zone, _ := strings.Cut(text, " ")
		at, ok := snowflakeMoment(seconds)
		// 1440 minutes is UTC.
		if minutes, err := strconv.Atoi(zone); ok && err == nil {
			return moment("DATETIMEOFFSET", at.In(time.FixedZone("", (minutes-1440)*60)))
		}
	case "BINARY":
		if raw, err := hex.DecodeString(text); err == nil {
			return string(raw)
		}
	}

	return text
}

// snowflakeMoment reads seconds with nine decimals. A float64 would lose the last ones.
func snowflakeMoment(text string) (time.Time, bool) {
	whole, fraction, _ := strings.Cut(text, ".")
	seconds, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || len(fraction) > 9 {
		return time.Time{}, false
	}
	nanos, err := strconv.ParseInt((fraction + "000000000")[:9], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	if strings.HasPrefix(whole, "-") {
		nanos = -nanos
	}

	return time.Unix(seconds, nanos).UTC(), true
}
