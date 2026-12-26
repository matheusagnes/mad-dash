package transport

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	bigQueryAddress = "https://bigquery.googleapis.com/bigquery/v2/projects/"
	// The key file names an address too, which is not a reason to send a signed token there.
	googleTokens  = "https://oauth2.googleapis.com/token"
	bigQueryScope = "https://www.googleapis.com/auth/bigquery"
	// bigQueryWait is how long to wait for the first answer. After it the job has a name,
	// and can be stopped if nobody waits for it any more.
	bigQueryWait = 2 * time.Second
)

var (
	bigQueryProject  = regexp.MustCompile(`^[a-z][a-z0-9.-]{4,60}(:[a-z][a-z0-9-]{4,28})?$`)
	bigQueryDataset  = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	bigQueryLocation = regexp.MustCompile(`^[A-Za-z0-9-]{2,40}$`)
)

// serviceAccount is the key file that Google gives to a service account.
type serviceAccount struct {
	Type    string `json:"type"`
	Project string `json:"project_id"`
	Email   string `json:"client_email"`
	KeyID   string `json:"private_key_id"`
	Key     string `json:"private_key"`
}

type bigQuery struct {
	client    *http.Client
	base      string
	tokens    string // where they come from
	source    Source // with the project of the key file when it has none
	email     string
	token     *bearer
	statement time.Duration
	answer    int
}

// GoogleAssertion signs what Google trades for a token of the service account, and gives the
// project of the key file.
func GoogleAssertion(keyFile, scope string, now time.Time) (assertion, project string, err error) {
	account, key, err := readAccount(keyFile)
	if err != nil {
		return "", "", err
	}
	assertion, err = account.assert(key, scope, now)

	return assertion, account.Project, err
}

func readAccount(keyFile string) (account serviceAccount, key *rsa.PrivateKey, err error) {
	if err := json.Unmarshal([]byte(keyFile), &account); err != nil || account.Type != "service_account" {
		return account, nil, errors.New("this is not the key file of a Google service account")
	}
	key, err = readKey(account.Key, "")

	return account, key, err
}

func (a *serviceAccount) assert(key *rsa.PrivateKey, scope string, now time.Time) (string, error) {
	return signToken(key, map[string]string{"kid": a.KeyID}, map[string]any{
		"iss": a.Email, "scope": scope, "aud": googleTokens, "iat": now.Unix(), "exp": now.Unix() + 3600,
	})
}

func openBigQuery(source Source, settings Settings) (engine, error) {
	var account serviceAccount
	var key *rsa.PrivateKey
	if source.Identity != "" {
		account.Email = "the identity of this server"
	} else {
		var err error
		if account, key, err = readAccount(source.Credentials); err != nil {
			return nil, &ConnectError{err}
		}
	}
	source.Project = cmp.Or(source.Project, account.Project)
	switch {
	case !bigQueryProject.MatchString(source.Project):
		return nil, &ConnectError{fmt.Errorf("%q is not the name of a project", source.Project)}
	case !bigQueryDataset.MatchString(source.Database):
		return nil, &ConnectError{fmt.Errorf("%q is not the name of a dataset", source.Database)}
	case source.Location != "" && !bigQueryLocation.MatchString(source.Location):
		return nil, &ConnectError{fmt.Errorf("%q is not a location", source.Location)}
	case source.MaxBytes <= 0:
		// Google charges for what a query reads.
		return nil, errors.New("transport: BigQuery needs a limit of bytes for each query")
	}

	b := &bigQuery{
		client: newClient(settings), base: settings.base(bigQueryAddress), tokens: settings.base(googleTokens),
		source: source, email: account.Email, statement: settings.Statement, answer: settings.Answer,
	}
	b.token = &bearer{mint: func(ctx context.Context) (string, time.Duration, error) {
		if source.Identity != "" {
			return settings.Enter(ctx, source)
		}
		assertion, err := account.assert(key, bigQueryScope, time.Now())
		if err != nil {
			return "", 0, err
		}

		return b.exchange(ctx, assertion)
	}}

	return b, nil
}

// exchange gives a signed assertion for a token.
func (b *bigQuery) exchange(ctx context.Context, assertion string) (string, time.Duration, error) {
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, b.tokens, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, _, body, err := send(b.client, request, b.answer)
	if err != nil {
		return "", 0, err
	}
	var answer struct {
		Token       string `json:"access_token"`
		Lasts       int64  `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || status != http.StatusOK || answer.Token == "" {
		return "", 0, &ConnectError{&ServerError{BigQuery, status, answer.Error, cmp.Or(answer.Description, "Google gave no token")}}
	}

	return answer.Token, time.Duration(answer.Lasts) * time.Second, nil
}

type bigQueryAnswer struct {
	Job struct {
		ID       string `json:"jobId"`
		Location string `json:"location"`
	} `json:"jobReference"`
	Complete bool `json:"jobComplete"`
	Schema   struct {
		Fields []bigQueryField `json:"fields"`
	} `json:"schema"`
	Rows   []bigQueryRow   `json:"rows"`
	Next   string          `json:"pageToken"`
	Bytes  int64           `json:"totalBytesProcessed,string"`
	Cached bool            `json:"cacheHit"`
	Errors []bigQueryError `json:"errors"`
}

type bigQueryError struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type bigQueryField struct {
	Name   string          `json:"name"`
	Type   string          `json:"type"`
	Mode   string          `json:"mode"`
	Fields []bigQueryField `json:"fields"`
}

type bigQueryRow struct {
	Cells []bigQueryCell `json:"f"`
}

type bigQueryCell struct {
	Value jsontext.Value `json:"v"`
}

func (b *bigQuery) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	// The server stops the job first, and says why.
	limited, cancel := context.WithTimeout(ctx, b.statement+5*time.Second)
	defer cancel()
	started := time.Now()
	result, err := b.collect(limited, query, args, rows, to)
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil && !gaveUp(err) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

func (b *bigQuery) collect(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	body, err := b.job(query, args, rows)
	if err != nil {
		return nil, err
	}
	answer, err := b.call(ctx, http.MethodPost, "/queries", nil, body)
	if err != nil {
		return nil, err
	}
	job := answer.Job
	result := &Result{to: to}
	for {
		if answer.Complete {
			if result.Columns == nil {
				result.Columns = make([]Column, len(answer.Schema.Fields))
				for i, field := range answer.Schema.Fields {
					result.Columns[i] = Column{field.Name, field.kind()}
				}
			}
			if err := result.addBigQuery(answer, b.answer); err != nil {
				return nil, err
			}
			if rows > 0 && len(result.Rows) >= rows {
				result.Rows = result.Rows[:rows]

				return result, nil
			}
			if answer.Next == "" {
				return result, nil
			}
		}

		page := url.Values{"formatOptions.useInt64Timestamp": {"true"}, "timeoutMs": {"10000"}}
		if rows > 0 {
			page.Set("maxResults", strconv.Itoa(rows))
		}
		if job.Location != "" {
			page.Set("location", job.Location)
		}
		if answer.Next != "" {
			page.Set("pageToken", answer.Next)
		}
		fields := answer.Schema.Fields
		answer, err = b.call(ctx, http.MethodGet, "/queries/"+url.PathEscape(job.ID), page, nil)
		if err != nil {
			if ctx.Err() != nil {
				b.stop(job.ID, job.Location)
			}

			return nil, err
		}
		if answer.Schema.Fields == nil {
			answer.Schema.Fields = fields
		}
	}
}

// job is a query as BigQuery takes it.
func (b *bigQuery) job(query string, args []any, rows int) (map[string]any, error) {
	job := map[string]any{
		"query": query, "useLegacySql": false,
		// Sent again, it is the same job.
		"requestId":          rand.Text(),
		"defaultDataset":     map[string]string{"projectId": b.source.Project, "datasetId": b.source.Database},
		"maximumBytesBilled": strconv.FormatInt(b.source.MaxBytes, 10),
		"timeoutMs":          bigQueryWait.Milliseconds(),
		"jobTimeoutMs":       strconv.FormatInt(b.statement.Milliseconds(), 10),
		"formatOptions":      map[string]bool{"useInt64Timestamp": true},
		"labels":             map[string]string{"app": "mad-dash"},
	}
	if rows > 0 {
		job["maxResults"] = rows
	}
	if b.source.Location != "" {
		job["location"] = b.source.Location
	}
	if len(args) == 0 {
		return job, nil
	}

	values := make([]any, len(args))
	for i, arg := range args {
		text, err := text(arg)
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		kind, value := "STRING", any(string(text))
		switch arg.(type) {
		case nil:
			value = nil
		case bool:
			kind = "BOOL"
		case int, int64:
			kind = "INT64"
		case float64:
			kind = "FLOAT64"
		}
		values[i] = map[string]any{
			"parameterType": map[string]string{"type": kind}, "parameterValue": map[string]any{"value": value},
		}
	}
	job["parameterMode"], job["queryParameters"] = "POSITIONAL", values

	return job, nil
}

// call asks once more with a new token when the one it had is not taken.
func (b *bigQuery) call(ctx context.Context, method, path string, query url.Values, body any) (*bigQueryAnswer, error) {
	var content []byte
	if body != nil {
		var err error
		if content, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	address := b.base + url.PathEscape(b.source.Project) + path + "?" + query.Encode()
	for again := false; ; again = true {
		token, err := b.token.get(ctx)
		if err != nil {
			return nil, err
		}
		request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		status, _, body, err := send(b.client, request, b.answer)
		if err != nil {
			return nil, err
		}
		if status == http.StatusUnauthorized && !again {
			b.token.refuse(token)
			continue
		}
		answer := &bigQueryAnswer{}
		if status == http.StatusOK {
			if err := json.Unmarshal(body, answer); err != nil {
				return nil, &ServerError{BigQuery, status, "", "this is not an answer of BigQuery"}
			}
			if len(answer.Errors) > 0 && !answer.Complete || len(answer.Errors) > 0 && answer.Schema.Fields == nil {
				return nil, bigQueryFailure(status, answer.Errors[0])
			}

			return answer, nil
		}
		var failure struct {
			Error struct {
				Message string          `json:"message"`
				Errors  []bigQueryError `json:"errors"`
			} `json:"error"`
		}
		first := bigQueryError{}
		if json.Unmarshal(body, &failure) == nil && len(failure.Error.Errors) > 0 {
			first = failure.Error.Errors[0]
		}
		first.Message = cmp.Or(failure.Error.Message, first.Message, http.StatusText(status))

		return nil, bigQueryFailure(status, first)
	}
}

func bigQueryFailure(status int, failure bigQueryError) error {
	var err error = &ServerError{BigQuery, status, failure.Reason, failure.Message}
	switch {
	case failure.Reason == "stopped" || failure.Reason == "timeout":
		err = fmt.Errorf("%w: %w", ErrTimeout, err)
	case status == http.StatusUnauthorized:
		err = &ConnectError{err}
	}

	return err
}

// stop ends a job nobody waits for: it would be charged, and it takes the place of others.
func (b *bigQuery) stop(job, location string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	query := url.Values{}
	if location != "" {
		query.Set("location", location)
	}
	b.call(ctx, http.MethodPost, "/jobs/"+url.PathEscape(job)+"/cancel", query, nil)
}

// estimate says what a query would read, which costs nothing. BigQuery has no plan to show
// before it runs.
func (b *bigQuery) estimate(ctx context.Context, query string, args []any) (*Result, error) {
	job, err := b.job(query, args, 0)
	if err != nil {
		return nil, err
	}
	job["dryRun"] = true
	delete(job, "maximumBytesBilled")
	delete(job, "requestId")
	started := time.Now()
	answer, err := b.call(ctx, http.MethodPost, "/queries", nil, job)
	if err != nil {
		return nil, err
	}

	return &Result{
		Columns: []Column{{"bytesProcessed", "INT64"}, {"maximumBytesBilled", "INT64"}, {"withinCostCap", "BOOL"}, {"cacheHit", "BOOL"}},
		Rows:    [][]any{{answer.Bytes, b.source.MaxBytes, answer.Bytes <= b.source.MaxBytes, answer.Cached}},
		Took:    time.Since(started),
	}, nil
}

// version is who we are there, since a service has none. It is what the owner of the
// dataset has to let in.
func (b *bigQuery) version(ctx context.Context) (string, error) {
	_, err := b.estimate(ctx, "SELECT 1", nil)

	return "BigQuery, as " + b.email, err
}

func (b *bigQuery) close() { b.client.CloseIdleConnections() }

func (r *Result) addBigQuery(answer *bigQueryAnswer, most int) error {
	for _, cells := range answer.Rows {
		row := make([]any, len(answer.Schema.Fields))
		for i, field := range answer.Schema.Fields {
			if i >= len(cells.Cells) {
				break
			}
			value, err := field.value(cells.Cells[i].Value)
			if err != nil {
				return fmt.Errorf("%s: %w", field.Name, err)
			}
			switch v := value.(type) {
			case jsontext.Value:
				value = string(v)
			case string:
				if field.kind() == "BYTES" {
					raw, err := base64.StdEncoding.DecodeString(v)
					if err != nil {
						return fmt.Errorf("%s: %w", field.Name, err)
					}
					value = string(raw)
				}
			}
			row[i] = value
		}
		if err := r.add(row, most); err != nil {
			return err
		}
	}

	return nil
}

// kind is the name of the type in the SQL that people write.
func (f bigQueryField) kind() string {
	if f.Mode == "REPEATED" {
		return "ARRAY"
	}
	switch f.Type {
	case "INTEGER":
		return "INT64"
	case "FLOAT":
		return "FLOAT64"
	case "BOOLEAN":
		return "BOOL"
	case "RECORD":
		return "STRUCT"
	default:
		return f.Type
	}
}

// value reads a cell. A list or a structure is a jsontext.Value.
func (f bigQueryField) value(cell jsontext.Value) (any, error) {
	if len(cell) == 0 || cell.Kind() == 'n' {
		return nil, nil
	}
	kind := f.kind()
	switch kind {
	case "ARRAY":
		var items []bigQueryCell
		if err := json.Unmarshal(cell, &items); err != nil {
			return nil, err
		}
		f.Mode = ""

		return joined('[', ']', len(items), func(i int) (string, any, error) {
			value, err := f.value(items[i].Value)

			return "", value, err
		})
	case "STRUCT":
		var inside bigQueryRow
		if err := json.Unmarshal(cell, &inside); err != nil {
			return nil, err
		}

		return joined('{', '}', min(len(inside.Cells), len(f.Fields)), func(i int) (string, any, error) {
			value, err := f.Fields[i].value(inside.Cells[i].Value)

			return f.Fields[i].Name, value, err
		})
	}

	var text string
	if err := json.Unmarshal(cell, &text); err != nil {
		return nil, err
	}
	switch kind {
	case "BOOL":
		return text == "true", nil
	case "INT64":
		return strconv.ParseInt(text, 10, 64)
	case "FLOAT64":
		number, err := strconv.ParseFloat(text, 64)

		return plain(kind, number), err
	case "TIMESTAMP":
		if micros, err := strconv.ParseInt(text, 10, 64); err == nil {
			return moment(kind, time.UnixMicro(micros).UTC()), nil
		}
	}

	return text, nil
}

// joined writes a list or a structure in the order it came.
func joined(open, end byte, length int, item func(int) (name string, value any, err error)) (jsontext.Value, error) {
	text := []byte{open}
	for i := range length {
		name, value, err := item(i)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			text = append(text, ',')
		}
		if open == '{' {
			quoted, err := jsontext.AppendQuote(nil, name)
			if err != nil {
				return nil, err
			}
			text = append(append(text, quoted...), ':')
		}
		written, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		text = slices.Concat(text, written)
	}

	return append(text, end), nil
}
