package connector

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"app/engine/transport"
)

// bigQueryOut keeps rows in a table that it makes. A load job is free, and puts all of the rows in
// their place at once.
type bigQueryOut struct{ takesOnly }

const (
	bigQueryAPI = "https://bigquery.googleapis.com/bigquery/v2/projects"
	// The documentation sends the rows to the first one, and the answer may lead to the other.
	bigQueryUpload      = "https://www.googleapis.com/upload/bigquery/v2/projects"
	bigQueryUploadThere = "https://bigquery.googleapis.com/upload/bigquery/v2/projects"
	// Google takes parts that are a multiple of 256 KiB.
	bigQueryPart  = 32 * 256 << 10
	bigQueryLabel = "mad_dash"
)

var (
	// Google takes 1024 letters, and an expression of Go repeats 1000 times at most.
	bigQueryName    = regexp.MustCompile(`^[A-Za-z0-9_]{1,1000}$`)
	bigQueryProject = regexp.MustCompile(`^[a-z][a-z0-9.-]{4,60}(:[a-z][a-z0-9-]{4,28})?$`)
)

// TableName tells whether BigQuery takes the name.
func TableName(name string) bool { return bigQueryName.MatchString(name) }

func (bigQueryOut) Spec() *Spec {
	return &Spec{
		Name: "bigquery", Title: "BigQuery", Category: Files, Version: "v2",
		Docs: "https://docs.cloud.google.com/bigquery/docs/reference/api-uploads",
		Auth: Auth{Fields: []Field{{Name: "keyFile", Secret: true, Required: true, Long: true}, {Name: "dataset", Required: true}, {Name: "project"}}, Enter: enterBigQuery, Asks: []Ask{
			{http.MethodPost, googleTokens, ""}, {http.MethodGet, bigQueryAPI, "/*/datasets/*"}, {http.MethodGet, bigQueryAPI, "/*/datasets/*/tables/*"},
			{http.MethodPost, bigQueryUpload, "/*/jobs"}, {http.MethodPut, bigQueryUpload, "/*/jobs"}, {http.MethodPut, bigQueryUploadThere, "/*/jobs"},
			{http.MethodGet, bigQueryAPI, "/*/jobs/*"},
		}},
		Options: typed("table"),
		// A table takes 1,500 of these in a day.
		Limits: []Limit{{Requests: 100, Per: time.Minute}},
	}
}

// enterBigQuery trades the key file for a token.
func enterBigQuery(ctx context.Context, s *Session, now time.Time) (*Tokens, error) {
	assertion, _, err := transport.GoogleAssertion(s.Fields["keyFile"], "https://www.googleapis.com/auth/bigquery", now)
	if err != nil {
		return nil, fail(Unauthorized, "key_file")
	}

	return enter(googleTokens, func(*Session) *Call {
		return &Call{Form: url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}}
	})(ctx, s, now)
}

// dataset is where the tables are, by the fields of the connection.
func (bigQueryOut) dataset(s *Session) (project, dataset string, err error) {
	var file struct {
		Project string `json:"project_id"`
	}
	if err := json.Unmarshal([]byte(s.Fields["keyFile"]), &file); err != nil {
		return "", "", fail(Unauthorized, "key_file")
	}
	project, dataset = cmp.Or(strings.TrimSpace(s.Fields["project"]), file.Project), strings.TrimSpace(s.Fields["dataset"])
	if !bigQueryProject.MatchString(project) {
		return "", "", fail(Rejected, "project")
	}
	if !bigQueryName.MatchString(dataset) {
		return "", "", fail(Rejected, "dataset")
	}

	return project, dataset, nil
}

func (o bigQueryOut) Check(ctx context.Context, s *Session) (*Identity, error) {
	project, dataset, err := o.dataset(s)
	if err != nil {
		return nil, err
	}
	_, err = s.Ask(ctx, &Call{URL: s.Base(bigQueryAPI) + "/" + url.PathEscape(project) + "/datasets/" + dataset, Sign: s.Bearer})
	if Is(err, Missing) {
		return nil, fail(Missing, "dataset")
	}
	if err != nil {
		return nil, err
	}

	return &Identity{ID: project + "." + dataset, Name: project + "." + dataset}, nil
}

func (o bigQueryOut) Put(ctx context.Context, s *Session, rows *Rows) error {
	project, dataset, err := o.dataset(s)
	if err != nil {
		return err
	}
	table := rows.Place["table"]
	if !bigQueryName.MatchString(table) {
		return fail(Rejected, "table")
	}
	if err := o.mustBeOurs(ctx, s, project, dataset, table, rows.Mark); err != nil {
		return err
	}
	fields := make([]any, len(rows.Columns))
	for i, column := range rows.Columns {
		fields[i] = object{"name": column.Name, "type": bigQueryTypes[column.Type], "description": cutTo(column.Label, 1024)}
	}
	upload, err := s.Do(ctx, &Call{
		URL: s.Base(bigQueryUpload) + "/" + url.PathEscape(project) + "/jobs", Query: url.Values{"uploadType": {"resumable"}}, Sign: s.Bearer,
		Header: http.Header{"X-Upload-Content-Type": {"application/octet-stream"}},
		JSON: object{"configuration": object{"load": object{
			"sourceFormat": "NEWLINE_DELIMITED_JSON", "createDisposition": "CREATE_IF_NEEDED", "writeDisposition": "WRITE_TRUNCATE",
			"schema":                     object{"fields": fields},
			"destinationTable":           object{"projectId": project, "datasetId": dataset, "tableId": table},
			"destinationTableProperties": object{"labels": object{bigQueryLabel: rows.Mark}},
		}}},
	})
	if err != nil {
		return err
	}
	to := upload.Header.Get("Location")
	if to == "" {
		return fail(Unexpected, "location")
	}
	job, err := o.send(ctx, s, to, rows)
	if err != nil {
		return err
	}
	if err := o.wait(ctx, s, project, job); err != nil {
		return err
	}
	rows.Place[PlaceURL] = "https://console.cloud.google.com/bigquery?" + url.Values{"p": {project}, "d": {dataset}, "t": {table}, "page": {"table"}}.Encode()

	return rows.Keep(rows.Place)
}

var bigQueryTypes = map[Type]string{Text: "STRING", Integer: "INT64", Number: "FLOAT64", Date: "DATE", Moment: "DATETIME"}

// mustBeOurs keeps the rows from taking the place of a table that somebody else made.
func (bigQueryOut) mustBeOurs(ctx context.Context, s *Session, project, dataset, table, mark string) error {
	there, err := s.Ask(ctx, &Call{
		URL: s.Base(bigQueryAPI) + "/" + url.PathEscape(project) + "/datasets/" + dataset + "/tables/" + table, Sign: s.Bearer, Query: url.Values{"fields": {"labels"}},
	})
	if Is(err, Missing) {
		return nil
	}
	if err == nil && plain(At(there, "labels."+bigQueryLabel)) != mark {
		err = fail(Rejected, "table_taken")
	}

	return err
}

// send gives the rows in parts, so that a large table is never whole in the memory.
func (bigQueryOut) send(ctx context.Context, s *Session, to string, rows *Rows) (job any, err error) {
	var part bytes.Buffer
	sent := 0
	put := func(size int, isLast bool) error {
		body, from := bytes.Clone(part.Next(size)), sent
		if body == nil {
			body = []byte{}
		}
		sent += len(body)
		total, span := "*", "*"
		if isLast {
			total = fmt.Sprint(sent)
		}
		if len(body) > 0 {
			span = fmt.Sprintf("%d-%d", from, sent-1)
		}
		answer, err := s.Do(ctx, &Call{
			Method: http.MethodPut, URL: to, Body: body, Sign: s.Bearer, Once: true, Header: http.Header{"Content-Range": {"bytes " + span + "/" + total}},
			Judge: func(answer *Answer) error {
				if answer.Status == http.StatusPermanentRedirect && !isLast {
					return nil // it waits for the next part
				}
				if answer.Status == http.StatusPermanentRedirect {
					return fail(Unexpected, "incomplete")
				}

				return judge(answer)
			},
		})
		if err == nil && isLast {
			job, err = decode(answer.Body)
		}

		return err
	}
	err = rows.Each(func(row []any) error {
		values := object{}
		for i, value := range row {
			if value != nil {
				values[rows.Columns[i].Name] = loaded(value, rows.Columns[i].Type)
			}
		}
		line, err := json.Marshal(values, json.Deterministic(true))
		if err != nil {
			return err
		}
		part.Write(line)
		part.WriteByte('\n')
		for part.Len() > bigQueryPart && err == nil {
			err = put(bigQueryPart, false)
		}

		return err
	})
	if err == nil {
		err = put(part.Len(), true)
	}

	return job, err
}

// loaded is a value as a load job reads it.
func loaded(value any, kind Type) any {
	switch kind {
	case Integer:
		return written(value) // JSON has no whole numbers past 2^53
	case Moment:
		if at, ok := clockOf(written(value)); ok {
			return at.Format("2006-01-02T15:04:05.999999")
		}
	case Text:
		return written(value)
	}

	return value
}

// wait asks how the job went until it is over.
func (bigQueryOut) wait(ctx context.Context, s *Session, project string, job any) error {
	for pause := time.Second; ; pause = min(2*pause, 15*time.Second) {
		if plain(At(job, "status.state")) == "DONE" {
			why := plain(At(job, "status.errorResult.reason"))
			switch why {
			case "":
				return nil
			case "accessDenied":
				return fail(Forbidden, why)
			case "notFound":
				return fail(Missing, why)
			case "backendError", "internalError", "rateLimitExceeded", "quotaExceeded":
				return fail(Unavailable, why)
			}

			return fail(Rejected, reason(why))
		}
		id := plain(At(job, "jobReference.jobId"))
		if id == "" {
			return fail(Unexpected, "job")
		}
		if err := s.sleep(ctx, pause); err != nil {
			return err
		}
		next, err := s.Ask(ctx, &Call{
			URL: s.Base(bigQueryAPI) + "/" + url.PathEscape(project) + "/jobs/" + url.PathEscape(id), Sign: s.Bearer,
			Query: url.Values{"location": {plain(At(job, "jobReference.location"))}, "fields": {"jobReference,status(state,errorResult(reason))"}},
		})
		if err != nil {
			return err
		}
		job = next
	}
}

func cutTo(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most])
	}

	return text
}
