package transport

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kept is the answer of a query that the service keeps for a day, and where whoever reads it is.
// The rows do not change with the tables, and reading them is not charged: only the query is.
type Kept struct {
	ID       string `json:"id"`
	Location string `json:"location,omitzero"`
	// Next is the part to read, or empty for the first one.
	Next string `json:"next,omitzero"`
	// Kinds and Parts are what Snowflake only says with the first part.
	Kinds []string `json:"kinds,omitzero"`
	Parts int      `json:"parts,omitzero"`
}

// ErrExpired is in the error of an answer that the service does not have any more.
var ErrExpired = errors.New("the answer is not kept any more")

// keeper is an engine that keeps its answers.
type keeper interface {
	keep(ctx context.Context, query string, args []any, name string) (Kept, error)
	// part gives where the next one is, or false after the last.
	part(ctx context.Context, kept Kept, to *sink) (next Kept, more bool, err error)
}

// Keeps tells whether an engine has Keep and Part.
func Keeps(engine string) bool { return engine == BigQuery || engine == Snowflake }

// Keep begins a query, and does not wait for it. With the same name again it is the same query, for
// whoever stopped before writing down what was answered.
func (p *Pools) Keep(ctx context.Context, source Source, query string, args []any, name string) (Kept, error) {
	var kept Kept
	err := p.kept(ctx, source, func(engine keeper) (err error) {
		kept, err = engine.keep(ctx, query, args, name)

		return err
	})

	return kept, err
}

// Part waits for the query and gives some of its rows. The one that fails gives none that count:
// it has to be read again.
func (p *Pools) Part(ctx context.Context, source Source, kept Kept, row func(columns []Column, row []any) error) (next Kept, more bool, err error) {
	err = p.kept(ctx, source, func(engine keeper) (err error) {
		next, more, err = engine.part(ctx, kept, &sink{row: row})

		return err
	})
	if stopped, ok := errors.AsType[*stopped](err); ok {
		err = stopped.err
	}

	return next, more, err
}

func (p *Pools) kept(ctx context.Context, source Source, work func(keeper) error) error {
	return p.use(ctx, source, func(open *pool) error {
		engine, ok := open.engine.(keeper)
		if !ok {
			return fmt.Errorf("transport: %s does not keep its answers", source.Engine)
		}

		return work(engine)
	})
}

// requestName is a name in the form of a UUID, which is the only one that both services take.
func requestName(name string) string {
	sum := sha256.Sum256([]byte(name))

	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func expired(err error, statuses ...int) error {
	if refused, ok := errors.AsType[*ServerError](err); ok {
		for _, status := range statuses {
			if refused.Status == status {
				return fmt.Errorf("%w: %w", ErrExpired, err)
			}
		}
	}

	return err
}

const keptRows = 10_000 // in a part, which BigQuery may make smaller

func (b *bigQuery) keep(ctx context.Context, query string, args []any, name string) (Kept, error) {
	job, err := b.job(query, args, 1)
	if err != nil {
		return Kept{}, err
	}
	job["requestId"], job["timeoutMs"] = requestName(name), 0
	answer, err := b.call(ctx, http.MethodPost, "/queries", nil, job)
	if err != nil {
		return Kept{}, err
	}

	return Kept{ID: answer.Job.ID, Location: answer.Job.Location}, nil
}

func (b *bigQuery) part(ctx context.Context, kept Kept, to *sink) (Kept, bool, error) {
	page := url.Values{"formatOptions.useInt64Timestamp": {"true"}, "timeoutMs": {"10000"}, "maxResults": {strconv.Itoa(keptRows)}}
	if kept.Location != "" {
		page.Set("location", kept.Location)
	}
	if kept.Next != "" {
		page.Set("pageToken", kept.Next)
	}
	for {
		answer, err := b.call(ctx, http.MethodGet, "/queries/"+url.PathEscape(kept.ID), page, nil)
		if err != nil {
			return kept, false, expired(err, http.StatusNotFound)
		}
		if !answer.Complete {
			continue // it waited there
		}
		result := &Result{Columns: make([]Column, len(answer.Schema.Fields)), to: to}
		for i, field := range answer.Schema.Fields {
			result.Columns[i] = Column{field.Name, field.kind()}
		}
		if err := result.addBigQuery(answer, b.answer); err != nil {
			return kept, false, err
		}
		kept.Next = answer.Next

		return kept, answer.Next != "", nil
	}
}

// Peek gives some rows of a table of BigQuery as the service writes them, and is not charged. A
// query for a few rows is, for all of them. The columns are in the order of the table.
func (p *Pools) Peek(ctx context.Context, source Source, table string, columns []string, rows int) ([][]any, error) {
	var found [][]any
	err := p.use(ctx, source, func(open *pool) error {
		b, ok := open.engine.(*bigQuery)
		if !ok {
			return fmt.Errorf("transport: a table of %s is read with a query", source.Engine)
		}
		page := url.Values{"maxResults": {strconv.Itoa(rows)}, "selectedFields": {strings.Join(columns, ",")}}
		answer, err := b.call(ctx, http.MethodGet, "/datasets/"+url.PathEscape(source.Database)+"/tables/"+url.PathEscape(table)+"/data", page, nil)
		if err != nil {
			return err
		}
		for _, cells := range answer.Rows {
			row := make([]any, len(columns))
			for i := range min(len(row), len(cells.Cells)) {
				var text string
				switch cell := cells.Cells[i].Value; {
				case len(cell) == 0 || cell.Kind() == 'n':
				case json.Unmarshal(cell, &text) == nil:
					row[i] = text
				default:
					row[i] = string(cell)
				}
			}
			found = append(found, row)
		}

		return nil
	})

	return found, err
}

func (s *snowflake) keep(ctx context.Context, query string, args []any, name string) (Kept, error) {
	body, err := s.statementOf(query, args, 0)
	if err != nil {
		return Kept{}, err
	}
	answer, _, err := s.call(ctx, http.MethodPost, "?async=true&retry=true&requestId="+requestName(name), body)
	if err != nil {
		return Kept{}, err
	}

	return Kept{ID: answer.Handle}, nil
}

func (s *snowflake) part(ctx context.Context, kept Kept, to *sink) (Kept, bool, error) {
	path, number := "/"+url.PathEscape(kept.ID), 0
	if kept.Next != "" {
		var err error
		if number, err = strconv.Atoi(kept.Next); err != nil {
			return kept, false, err
		}
		path += "?partition=" + kept.Next
	}
	answer, running, err := s.call(ctx, http.MethodGet, path, nil)
	for wait := 100 * time.Millisecond; err == nil && running; wait = min(2*wait, 5*time.Second) {
		select {
		case <-ctx.Done():
			return kept, false, ctx.Err()
		case <-time.After(wait):
			answer, running, err = s.call(ctx, http.MethodGet, path, nil)
		}
	}
	switch {
	case err != nil && number > 0:
		// It had ended well, so what is wrong is not the query.
		return kept, false, expired(err, http.StatusNotFound, http.StatusUnprocessableEntity)
	case err != nil:
		return kept, false, expired(err, http.StatusNotFound)
	case number == 0:
		kept.Kinds, kept.Parts = answer.kinds(), len(answer.Meta.Partitions)
	}
	result := &Result{Columns: make([]Column, len(kept.Kinds)), to: to}
	if err := result.addSnowflake(kept.Kinds, answer.Data, s.answer); err != nil {
		return kept, false, err
	}
	kept.Next = strconv.Itoa(number + 1)

	return kept, number+1 < kept.Parts, nil
}
