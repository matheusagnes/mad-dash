package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/cache"

	"app/engine/phpjson"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
)

type kept struct {
	Columns   []Column       `json:"columns"`
	Rows      jsontext.Value `json:"rows"`
	Truncated bool           `json:"truncated"`
	Capped    bool           `json:"capped"`
}

// keepKey names an answer by all that decides it: the connection, and the query with its
// values. The rows that the member may read are in the query, so nobody gets the answer of
// somebody who reads others. A model that changes writes another query: there is nothing
// to erase.
func keepKey(source *models.DataSource, query *sqlgen.Query) (string, error) {
	connection, err := rowaccess.Fingerprint(source)
	if err != nil {
		return "", err
	}
	written, err := json.Marshal([]any{source.ID, connection, query.SQL, query.Args, query.Limit})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(written)

	return "answers:" + hex.EncodeToString(sum[:]), nil
}

// again gives an answer that was kept, or nil. A cache out of order costs a question to
// the database, not an error.
func again(ctx context.Context, key string) *Answer {
	stored, found, err := cache.Get[kept](ctx, key)
	if err == nil && !found {
		return nil
	}
	var rows any
	if err == nil {
		rows, err = phpjson.Decode(stored.Rows) // which keeps the integers whole
	}
	answer := &Answer{Columns: stored.Columns, Rows: [][]any{}, Truncated: stored.Truncated, Capped: stored.Capped, Cached: true}
	list, _ := rows.([]any)
	for _, row := range list {
		cells, ok := row.([]any)
		if !ok {
			err = errors.Join(err, fmt.Errorf("a row is a %T", row))
		}
		answer.Rows = append(answer.Rows, cells)
	}
	if err != nil {
		slog.WarnContext(ctx, "A kept answer cannot be read.", "error", err)

		return nil
	}

	return answer
}

func keepAnswer(ctx context.Context, key string, answer *Answer, age time.Duration) {
	rows, err := json.Marshal(answer.Rows)
	if err == nil {
		err = cache.Put(ctx, key, kept{answer.Columns, rows, answer.Truncated, answer.Capped}, age)
	}
	if err != nil {
		slog.WarnContext(ctx, "An answer was not kept.", "error", err)
	}
}
