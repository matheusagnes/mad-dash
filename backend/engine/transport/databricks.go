package transport

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/engine/guard"
)

// The names of a workspace and of a warehouse, which are part of the address.
var (
	databricksHost      = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	databricksWarehouse = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	databricksError     = regexp.MustCompile(`^\[([A-Z0-9_]+)`)
)

type databricks struct {
	client    *http.Client
	source    Source
	address   string
	token     *bearer
	statement time.Duration
	answer    int
}

func databricksWorkspace(host string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimRight(host, "/")), "https://")
}

func openDatabricks(source Source, settings Settings) (engine, error) {
	host := databricksWorkspace(source.Host)
	if !databricksHost.MatchString(host) {
		return nil, &ConnectError{fmt.Errorf("%q is not the address of a workspace", source.Host)}
	}
	if !databricksWarehouse.MatchString(source.Warehouse) {
		return nil, &ConnectError{errors.New("the identifier of the SQL warehouse is missing")}
	}
	if source.Password == "" {
		return nil, &ConnectError{errors.New("the token is missing")}
	}
	d := &databricks{
		client: newClient(settings), source: source, address: "https://" + host,
		statement: settings.Statement, answer: settings.Answer,
	}
	d.token = &bearer{mint: func(ctx context.Context) (string, time.Duration, error) {
		if source.Username == "" || source.Username == "token" { // the token of a person
			return source.Password, time.Hour, nil
		}

		return d.enter(ctx)
	}}

	return d, nil
}

// enter changes the identifier and the secret of a service principal into a token.
func (d *databricks) enter(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {"all-apis"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.address+"/oidc/v1/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth(d.source.Username, d.source.Password)
	status, _, text, err := send(d.client, request, 1<<20)
	if err != nil {
		return "", 0, err
	}
	var answer struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
		Reason  string `json:"error_description"`
	}
	if json.Unmarshal(text, &answer); status != http.StatusOK || answer.Token == "" {
		return "", 0, &ConnectError{&ServerError{Databricks, status, cmp.Or(answer.Error, strconv.Itoa(status)), cmp.Or(answer.Reason, http.StatusText(status))}}
	}

	return answer.Token, time.Duration(answer.Expires) * time.Second, nil
}

// databricksSchema is where the tables without a schema are, in lower case as it keeps them.
func (s Source) databricksSchema() string { return strings.ToLower(cmp.Or(s.Schema, "default")) }

type databricksPart struct {
	Next  *int        `json:"next_chunk_index"`
	Data  [][]*string `json:"data_array"`
	Links []struct {
		Address string `json:"external_link"`
		Next    *int   `json:"next_chunk_index"`
	} `json:"external_links"`
}

type databricksAnswer struct {
	ID     string `json:"statement_id"`
	Status struct {
		State string `json:"state"`
		Error struct {
			Code    string `json:"error_code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"status"`
	Manifest struct {
		Schema struct {
			Columns []struct {
				Name string `json:"name"`
				Type string `json:"type_text"`
			} `json:"columns"`
		} `json:"schema"`
	} `json:"manifest"`
	Result databricksPart `json:"result"`

	// What is not a statement answers with these.
	Code    string `json:"error_code"`
	Message string `json:"message"`
}

func (d *databricks) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	if d.source.ReadOnly {
		// It has no session that only reads.
		if err := guard.Validate(strings.TrimPrefix(query, "EXPLAIN "), Databricks); err != nil {
			return nil, err
		}
	}
	limited, cancel := context.WithTimeout(ctx, d.statement)
	defer cancel()
	started := time.Now()
	result, err := d.collect(limited, query, args, rows, to)
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil && !gaveUp(err) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

func (d *databricks) collect(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	ask := map[string]any{
		"statement": query, "warehouse_id": d.source.Warehouse, "catalog": d.source.Database, "schema": d.source.databricksSchema(),
		"format": "JSON_ARRAY", "disposition": "INLINE", "wait_timeout": "5s", "on_wait_timeout": "CONTINUE",
	}
	if rows > 0 {
		ask["row_limit"] = rows
	}
	if to != nil {
		// Inside of the answer there are at most 25 MB.
		ask["disposition"] = "EXTERNAL_LINKS"
	}
	if len(args) > 0 {
		values := make([]map[string]any, len(args))
		for i, arg := range args {
			text, err := text(arg)
			if err != nil {
				return nil, fmt.Errorf("parameter %d: %w", i+1, err)
			}
			values[i] = map[string]any{"name": "md_p" + strconv.Itoa(i+1), "value": string(text), "type": "STRING"}
			switch arg.(type) {
			case nil:
				values[i]["value"] = nil
			case bool:
				values[i]["type"] = "BOOLEAN"
			case int, int64:
				// Some functions only take the smaller one.
				values[i]["type"] = "BIGINT"
				if _, err := strconv.ParseInt(string(text), 10, 32); err == nil {
					values[i]["type"] = "INT"
				}
			case float64:
				values[i]["type"] = "DOUBLE"
			}
		}
		ask["parameters"] = values
	}

	answer, id := &databricksAnswer{}, ""
	err := d.call(ctx, http.MethodPost, "", ask, answer)
	for wait := 200 * time.Millisecond; err == nil && (answer.Status.State == "PENDING" || answer.Status.State == "RUNNING"); wait = min(2*wait, 2*time.Second) {
		id = cmp.Or(answer.ID, id)
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(wait):
			answer = &databricksAnswer{}
			err = d.call(ctx, http.MethodGet, "/"+url.PathEscape(id), nil, answer)
		}
	}
	if err != nil {
		if id != "" && ctx.Err() != nil {
			d.stop(id)
		}

		return nil, err
	}
	if answer.Status.State != "SUCCEEDED" {
		failed := answer.Status.Error
		if name := databricksError.FindStringSubmatch(failed.Message); name != nil {
			failed.Code = name[1]
		}

		return nil, &ServerError{Databricks, http.StatusOK, cmp.Or(failed.Code, answer.Status.State), cmp.Or(failed.Message, answer.Status.State)}
	}

	result := &Result{Columns: []Column{}, to: to}
	for _, column := range answer.Manifest.Schema.Columns {
		result.Columns = append(result.Columns, Column{column.Name, strings.ToUpper(column.Type)})
	}
	for part := &answer.Result; ; {
		next := part.Next
		data := part.Data
		for _, link := range part.Links {
			cells, err := d.download(ctx, link.Address)
			if err != nil {
				return nil, err
			}
			data, next = append(data, cells...), cmp.Or(link.Next, next)
		}
		for _, cells := range data {
			row := make([]any, len(result.Columns))
			for i := range min(len(row), len(cells)) {
				if cells[i] != nil {
					row[i] = databricksValue(result.Columns[i].Type, *cells[i])
				}
			}
			if err := result.add(row, d.answer); err != nil {
				return nil, err
			}
		}
		if next == nil || rows > 0 && len(result.Rows) >= rows {
			return result, nil
		}
		part = &databricksPart{}
		if err := d.call(ctx, http.MethodGet, "/"+url.PathEscape(answer.ID)+"/result/chunks/"+strconv.Itoa(*next), nil, part); err != nil {
			return nil, err
		}
	}
}

// call asks once more with a new token when the one it had is not taken.
func (d *databricks) call(ctx context.Context, method, path string, ask, into any) error {
	var body []byte
	if ask != nil {
		var err error
		if body, err = json.Marshal(ask); err != nil {
			return err
		}
	}
	for again := false; ; again = true {
		token, err := d.token.get(ctx)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, method, d.address+"/api/2.0/sql/statements"+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("User-Agent", "mad-dash")
		status, _, text, err := send(d.client, request, d.answer)
		if err != nil {
			return err
		}
		if status == http.StatusUnauthorized && !again {
			d.token.refuse(token)

			continue
		}
		if status == http.StatusOK {
			if err := json.Unmarshal(text, into); err != nil {
				return &ServerError{Databricks, status, "", "this is not an answer of Databricks"}
			}

			return nil
		}
		var refused databricksAnswer
		json.Unmarshal(text, &refused)
		err = &ServerError{Databricks, status, cmp.Or(refused.Code, strconv.Itoa(status)), cmp.Or(refused.Message, http.StatusText(status))}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			err = &ConnectError{err}
		}

		return err
	}
}

// download reads a part that is in the storage of the workspace. Its address is the
// permission, and our token may not go along.
func (d *databricks) download(ctx context.Context, address string) ([][]*string, error) {
	place, err := url.Parse(address)
	if err != nil || place.Scheme != "https" {
		return nil, &ServerError{Databricks, http.StatusOK, "", "this is not an answer of Databricks"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	status, _, text, err := send(d.client, request, 0)
	if err != nil {
		return nil, err
	}
	var cells [][]*string
	if status != http.StatusOK || json.Unmarshal(text, &cells) != nil {
		return nil, &ServerError{Databricks, status, strconv.Itoa(status), "a part of the answer cannot be read"}
	}

	return cells, nil
}

// stop ends a statement that nobody waits for: the warehouse is charged while it runs.
func (d *databricks) stop(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d.call(ctx, http.MethodPost, "/"+url.PathEscape(id)+"/cancel", map[string]any{}, &struct{}{})
}

func (d *databricks) version(ctx context.Context) (string, error) {
	result, err := d.run(ctx, "SELECT version(), current_timezone(), (SELECT count(*) FROM information_schema.schemata)", nil, 0, nil)
	if err != nil {
		return "", err
	}
	if len(result.Rows) == 0 {
		return "", errors.New("transport: Databricks did not say its version")
	}
	// It says the zone by one of its names, and nothing changes it for one statement only.
	if zone, err := time.LoadLocation(fmt.Sprint(result.Rows[0][1])); err != nil || zone.String() != "UTC" && zone.String() != "Etc/UTC" {
		return "", &ServerError{Databricks, http.StatusOK, "TIME_ZONE", fmt.Sprintf("the SQL warehouses are in the time zone %v, and have to be in UTC", result.Rows[0][1])}
	}
	version, _, _ := strings.Cut(fmt.Sprint(result.Rows[0][0]), " ") // the commit comes after

	return version, nil
}

func (d *databricks) close() { d.client.CloseIdleConnections() }

// databricksValue reads the text that comes for everything. What it does not understand stays
// as it came.
func databricksValue(kind, text string) any {
	switch kind {
	case "BOOLEAN":
		return text == "true"
	case "TINYINT", "SMALLINT", "INT", "BIGINT":
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
	case "FLOAT", "DOUBLE":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return plain(kind, number)
		}
	case "BINARY":
		if raw, err := base64.StdEncoding.DecodeString(text); err == nil {
			return string(raw)
		}
	case "TIMESTAMP":
		if at, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return moment("", at)
		}
	case "TIMESTAMP_NTZ":
		if at, err := time.Parse("2006-01-02T15:04:05.999999999", text); err == nil {
			return moment("", at)
		}
	}

	return text
}
