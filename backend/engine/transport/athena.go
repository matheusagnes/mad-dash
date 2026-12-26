package transport

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"app/engine/failure"
	"app/engine/guard"
)

// athenaRegion is also part of the address.
var athenaRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)

// athenaValue is how many letters a value of a question may have.
const athenaValue = 1024

// athena asks Trino as Amazon serves it, where each query is a job.
type athena struct {
	client    *http.Client
	source    Source
	statement time.Duration
	answer    int
	now       func() time.Time
}

func openAthena(source Source, settings Settings) (engine, error) {
	if !athenaRegion.MatchString(source.Location) {
		return nil, &ConnectError{fmt.Errorf("%q is not a region of AWS", source.Location)}
	}
	if source.Username == "" || source.Password == "" {
		return nil, &ConnectError{errors.New("the access key and its secret are missing")}
	}

	return &athena{newClient(settings), source, settings.Statement, settings.Answer, time.Now}, nil
}

func (s Source) athenaHost() string {
	host := "athena." + s.Location + ".amazonaws.com"
	if strings.HasPrefix(s.Location, "cn-") {
		host += ".cn"
	}

	return host
}

func (a *athena) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	if a.source.ReadOnly {
		// It has no session that only reads.
		if err := guard.Validate(strings.TrimPrefix(query, "EXPLAIN "), Athena); err != nil {
			return nil, err
		}
	}
	result, _, err := a.job(ctx, query, args, rows, to)

	return result, err
}

func (a *athena) job(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, *athenaJob, error) {
	ask := map[string]any{
		"QueryString": query, "ClientRequestToken": rand.Text() + rand.Text(), "WorkGroup": cmp.Or(a.source.Warehouse, "primary"),
		"QueryExecutionContext": map[string]any{"Database": a.source.Database},
	}
	if a.source.Results != "" {
		ask["ResultConfiguration"] = map[string]any{"OutputLocation": a.source.Results}
	}
	if len(args) > 0 {
		values := make([]string, len(args))
		for i, arg := range args {
			value, err := trinoLiteral(arg)
			if err != nil {
				return nil, nil, fmt.Errorf("parameter %d: %w", i+1, err)
			}
			if utf8.RuneCountInString(value) > athenaValue {
				return nil, nil, failure.New(failure.InvalidParams, fmt.Sprintf("Athena takes texts of up to %d letters in a question.", athenaValue-2), nil)
			}
			values[i] = value
		}
		ask["ExecutionParameters"] = values
	}

	limited, cancel := context.WithTimeout(ctx, a.statement)
	defer cancel()
	started := time.Now()
	var begun struct{ QueryExecutionId string }
	err := a.call(limited, "StartQueryExecution", ask, &begun)
	var result *Result
	var job *athenaJob
	if err == nil {
		if job, err = a.wait(limited, begun.QueryExecutionId); err == nil {
			result, err = a.collect(limited, begun.QueryExecutionId, job, rows, to)
		} else if limited.Err() != nil {
			a.stop(begun.QueryExecutionId)
		}
	}
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil && !gaveUp(err) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, nil, err
	}
	result.Took = time.Since(started)

	return result, job, nil
}

type athenaJob struct {
	StatementType string
	EngineVersion struct{ EffectiveEngineVersion string }
	Status        struct {
		State             string
		StateChangeReason string
	}
}

func (a *athena) wait(ctx context.Context, id string) (*athenaJob, error) {
	for wait := 100 * time.Millisecond; ; wait = min(2*wait, 2*time.Second) {
		var answer struct{ QueryExecution athenaJob }
		if err := a.call(ctx, "GetQueryExecution", map[string]any{"QueryExecutionId": id}, &answer); err != nil {
			return nil, err
		}
		job := &answer.QueryExecution
		switch job.Status.State {
		case "SUCCEEDED":
			return job, nil
		case "FAILED", "CANCELLED":
			// It starts with the name that Trino has for it: "COLUMN_NOT_FOUND: line 1:8: ...".
			name, message, named := strings.Cut(job.Status.StateChangeReason, ": ")
			switch {
			case strings.Contains(job.Status.StateChangeReason, "Bytes scanned limit"): // of the workgroup
				name, message = "BYTES_SCANNED_LIMIT", job.Status.StateChangeReason
			case !named || strings.ContainsAny(name, " ."):
				name, message = job.Status.State, job.Status.StateChangeReason
			}

			return nil, &ServerError{Athena, http.StatusOK, name, message}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (a *athena) collect(ctx context.Context, id string, job *athenaJob, rows int, to *sink) (*Result, error) {
	result := &Result{to: to}
	heading := job.StatementType == "DML" // the first row of a query has the names of its columns
	ask := map[string]any{"QueryExecutionId": id, "MaxResults": 1000}
	for {
		var answer struct {
			NextToken string
			ResultSet struct {
				ResultSetMetadata struct {
					ColumnInfo []struct {
						Label, Name, Type string
						Precision, Scale  int
					}
				}
				Rows []struct {
					Data []struct{ VarCharValue *string }
				}
			}
		}
		if err := a.call(ctx, "GetQueryResults", ask, &answer); err != nil {
			return nil, err
		}
		if result.Columns == nil {
			result.Columns = []Column{}
			for _, column := range answer.ResultSet.ResultSetMetadata.ColumnInfo {
				kind := strings.ToUpper(column.Type)
				if kind == "DECIMAL" {
					kind = fmt.Sprintf("DECIMAL(%d,%d)", column.Precision, column.Scale)
				}
				result.Columns = append(result.Columns, Column{cmp.Or(column.Label, column.Name), kind})
			}
		}
		for _, cells := range answer.ResultSet.Rows {
			if heading {
				heading = false

				continue
			}
			if rows > 0 && len(result.Rows) == rows {
				return result, nil
			}
			row := make([]any, len(result.Columns))
			for i := range min(len(row), len(cells.Data)) {
				if text := cells.Data[i].VarCharValue; text != nil {
					row[i] = athenaCell(result.Columns[i].Type, *text)
				}
			}
			if err := result.add(row, a.answer); err != nil {
				return nil, err
			}
		}
		if answer.NextToken == "" {
			return result, nil
		}
		ask["NextToken"] = answer.NextToken
	}
}

// athenaCell reads the text that Athena gives for everything. What it does not understand stays
// as it came.
func athenaCell(kind, text string) any {
	switch kind {
	case "BOOLEAN":
		return text == "true"
	case "TINYINT", "SMALLINT", "INTEGER", "BIGINT":
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
	case "FLOAT", "REAL", "DOUBLE":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return plain(kind, number)
		}
	case "VARBINARY":
		if raw, err := hex.DecodeString(strings.ReplaceAll(text, " ", "")); err == nil {
			return string(raw)
		}
	case "TIMESTAMP WITH TIME ZONE":
		if at, ok := trinoMoment(text); ok {
			return moment("DATETIMEOFFSET", at)
		}
	case "TIME", "TIMESTAMP":
		if strings.Contains(text, ".") {
			return strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
	}

	return text
}

// call asks again when there are too many questions, which Athena counts for the whole account.
func (a *athena) call(ctx context.Context, action string, ask, into any) error {
	body, err := json.Marshal(ask, json.Deterministic(true))
	if err != nil {
		return err
	}
	for wait := 200 * time.Millisecond; ; wait *= 2 {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+a.source.athenaHost()+"/", bytes.NewReader(body))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/x-amz-json-1.1")
		request.Header.Set("X-Amz-Target", "AmazonAthena."+action)
		signAWS(request, body, "athena", a.source.Location, a.source.Username, a.source.Password, a.now())
		most := a.answer
		if most > 0 {
			most = max(most, 16<<20) // a page of a thousand rows is one answer
		}
		status, _, text, err := send(a.client, request, most)
		if err != nil {
			return err
		}
		if status == http.StatusOK {
			if err := json.Unmarshal(text, into); err != nil {
				return &ServerError{Athena, status, "", "this is not an answer of Athena"}
			}

			return nil
		}
		var refused struct {
			Type    string `json:"__type"`
			Message string `json:"message"`
			Written string `json:"Message"`
		}
		json.Unmarshal(text, &refused)
		name := refused.Type[strings.LastIndexByte(refused.Type, '#')+1:]
		if (name == "TooManyRequestsException" || name == "ThrottlingException" || status >= 500) && wait < 4*time.Second {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}

			continue
		}
		failed := error(&ServerError{Athena, status, name, cmp.Or(refused.Message, refused.Written, http.StatusText(status))})
		switch name {
		case "UnrecognizedClientException", "InvalidSignatureException", "InvalidClientTokenId", "ExpiredTokenException", "IncompleteSignatureException":
			failed = &ConnectError{failed}
		}

		return failed
	}
}

// stop ends a query that nobody waits for: Athena charges for what it reads.
func (a *athena) stop(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a.call(ctx, "StopQueryExecution", map[string]any{"QueryExecutionId": id}, &struct{}{})
}

// version reads the catalog, which is not charged.
func (a *athena) version(ctx context.Context) (string, error) {
	_, job, err := a.job(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema = "+trinoText(a.source.Database), nil, 0, nil)
	if err != nil {
		return "", err
	}

	return cmp.Or(job.EngineVersion.EffectiveEngineVersion, "Athena"), nil
}

func (a *athena) close() { a.client.CloseIdleConnections() }

// signAWS signs a request to the root of a service, with version 4 of the signatures of AWS.
func signAWS(request *http.Request, body []byte, service, region, key, secret string, at time.Time) {
	hash := func(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
	mac := func(key []byte, text string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(text))

		return h.Sum(nil)
	}
	moment := at.UTC().Format("20060102T150405Z")
	request.Header.Set("X-Amz-Date", moment)

	const signed = "content-type;host;x-amz-date;x-amz-target"
	canonical := strings.Join([]string{
		request.Method, "/", "",
		"content-type:" + request.Header.Get("Content-Type"), "host:" + request.URL.Host,
		"x-amz-date:" + moment, "x-amz-target:" + request.Header.Get("X-Amz-Target"), "",
		signed, hash(body),
	}, "\n")
	scope := strings.Join([]string{moment[:8], region, service, "aws4_request"}, "/")
	derived := []byte("AWS4" + secret)
	for part := range strings.SplitSeq(scope, "/") {
		derived = mac(derived, part)
	}
	signature := hex.EncodeToString(mac(derived, "AWS4-HMAC-SHA256\n"+moment+"\n"+scope+"\n"+hash([]byte(canonical))))
	request.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+key+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)
}
