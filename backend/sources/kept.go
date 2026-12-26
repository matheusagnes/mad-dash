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

	"app/engine/ordered"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

type stored struct {
	Columns   []Column       `json:"columns"`
	Rows      jsontext.Value `json:"rows"`
	Truncated bool           `json:"truncated"`
	Capped    bool           `json:"capped"`
	TookMS    int64          `json:"tookMs"`
	At        time.Time      `json:"at"`
}

// kept gives the answer from before, or asks for one to keep. Everybody who asks the same
// at the same time waits for one query: a dashboard that many people have open would send
// as many when its answers expire.
func (d *Databases) kept(ctx context.Context, source *models.DataSource, query asked, origin Origin, keep Keep) (*Answer, error) {
	if keep.For <= 0 {
		return d.answer(ctx, source, query, origin)
	}
	key, err := d.keepKey(ctx, source, query)
	if err != nil {
		return nil, err
	}
	if !keep.Fresh {
		if answer := again(ctx, key); answer != nil && !cleared(answer, keep.After, source.CacheClearedAt, tenant.Organization(ctx).CacheClearedAt) {
			return answer, nil
		}
	}

	return d.together.ask(ctx, key, func(ctx context.Context) (*Answer, error) {
		answer, err := d.answer(ctx, source, query, origin)
		if err == nil {
			keepAnswer(ctx, key, answer, keep.age(answer.Took))
		}

		return answer, err
	})
}

func (k Keep) age(took time.Duration) time.Duration {
	if k.Times == 0 {
		return k.For
	}

	return min(took*time.Duration(k.Times), k.For)
}

func cleared(answer *Answer, moments ...*time.Time) bool {
	for _, at := range moments {
		if at != nil && !answer.At.After(*at) {
			return true
		}
	}

	return false
}

// keepKey names an answer by all that decides it: the connection, the role that reads, and the query
// with its values. The rows that the member may read are in the query, so nobody gets the answer of
// somebody who reads others. A model that changes writes another query, and a file that is
// sent again is another revision of its table, what comes from an account changes its file, a copy
// made again has another name, and a table of the lake has the time of its version: there is nothing
// to erase. A language model has answers of its own.
func (d *Databases) keepKey(ctx context.Context, source *models.DataSource, query asked) (string, error) {
	connection, err := rowaccess.Fingerprint(source)
	if err != nil {
		return "", err
	}
	imported, err := rowaccess.Imported(ctx, source)
	if err != nil {
		return "", err
	}
	versions, err := lakeVersions(ctx, source)
	if err != nil {
		return "", err
	}
	role, err := rowaccess.Role(ctx, source)
	if err != nil {
		return "", err
	}
	written, err := json.Marshal([]any{source.ID, role, connection, imported, d.written(ctx, source), versions, ForAModel(ctx), query.copied, query.sql, query.args, query.limit}, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(written)

	return "answers:" + hex.EncodeToString(sum[:]), nil
}

// again gives an answer that was kept, or nil. A cache out of order costs a question to
// the database, not an error.
func again(ctx context.Context, key string) *Answer {
	kept, found, err := cache.Get[stored](ctx, key)
	if err == nil && !found {
		return nil
	}
	var rows any
	if err == nil {
		rows, err = ordered.Decode(kept.Rows) // which keeps the integers whole
	}
	answer := &Answer{
		Columns: kept.Columns, Rows: [][]any{}, Truncated: kept.Truncated, Capped: kept.Capped, Cached: true,
		Took: time.Duration(kept.TookMS) * time.Millisecond, At: kept.At,
	}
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
	if age < time.Second {
		return // the cache counts in seconds
	}
	rows, err := json.Marshal(answer.Rows)
	if err == nil {
		err = cache.Put(ctx, key, stored{answer.Columns, rows, answer.Truncated, answer.Capped, answer.Took.Milliseconds(), answer.At}, age)
	}
	if err != nil {
		slog.WarnContext(ctx, "An answer was not kept.", "error", err)
	}
}
