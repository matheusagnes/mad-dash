package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

const (
	maxQuestion = 1 << 20
	maxRows     = 100_000
)

type question struct {
	SQL    string `json:"sql"`
	Params []any  `json:"params"`
	Limit  int    `json:"limit"`
}

// Failure is why something was not done. The code is for programs, and the message for people.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// patience is how long DuckDB may take to stop a query.
const patience = 3 * time.Second

// asker is a Reader.
type asker interface {
	Query(ctx context.Context, statement string, params []any, limit int) (*Answer, error)
	hidden(message string) string
}

// Handler answers POST /query. Whoever closes the request stops its query. DuckDB does not always
// obey: one of some hundred times that a WITH RECURSIVE without an end is cancelled, it never
// comes back. Then stuck is called, which has to end the process. The other queries that it had
// give no answer at all, and whoever asked them can ask again.
func Handler(reader asker, timeout time.Duration, stuck func()) http.Handler {
	// Held to answer, so that the process does not end in the middle of the answer of another.
	var answering sync.RWMutex
	reply := func(w http.ResponseWriter, status int, value any) {
		answering.RLock()
		defer answering.RUnlock()
		reply(w, status, value)
		http.NewResponseController(w).Flush()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /query", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQuestion))
		decoder.UseNumber()
		var asked question
		if err := decoder.Decode(&asked); err != nil {
			reply(w, http.StatusBadRequest, Failure{"unreadable", err.Error()})

			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		var answer *Answer
		var err error
		done := make(chan struct{})
		go func() {
			answer, err = reader.Query(ctx, asked.SQL, bound(asked.Params), min(max(asked.Limit, 1), maxRows))
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(timeout + patience):
			reply(w, http.StatusGatewayTimeout, Failure{"timeout", "The query did not stop."})
			answering.Lock()
			stuck()

			return
		}
		if err != nil {
			status, code := kindOf(ctx, err)
			reply(w, status, Failure{code, reader.hidden(err.Error())})

			return
		}
		reply(w, http.StatusOK, answer)
	})

	return mux
}

// Order is what a writer is asked to do: one of these.
type Order struct {
	Deliver *Delivery `json:"deliver,omitempty"`
	Tidy    *Tidying  `json:"tidy,omitempty"`
	Drop    string    `json:"drop,omitempty"`
	Clear   bool      `json:"clear,omitempty"` // every table
}

// Outcome is what became of an order.
type Outcome struct {
	Status  int      `json:"status"` // of HTTP
	Receipt *Receipt `json:"receipt,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
}

// Carry does an order. The failures are in the outcome.
func Carry(ctx context.Context, lake Lake, o Options, order Order) Outcome {
	receipt, err := carry(ctx, lake, o, order)
	if err != nil {
		status, code := kindOf(ctx, err)

		return Outcome{Status: status, Failure: &Failure{code, strings.ReplaceAll(err.Error(), lake.Folder, "")}}
	}

	return Outcome{Status: http.StatusOK, Receipt: receipt}
}

func carry(ctx context.Context, lake Lake, o Options, order Order) (*Receipt, error) {
	writer, err := OpenWriter(ctx, lake, o)
	if err != nil {
		return nil, err
	}
	defer writer.Close()
	switch {
	case order.Deliver != nil:
		return writer.Deliver(ctx, order.Deliver)
	case order.Tidy != nil:
		return nil, writer.Tidy(ctx, *order.Tidy)
	case order.Drop != "":
		return nil, writer.Drop(ctx, order.Drop)
	case order.Clear:
		return nil, writer.Clear(ctx)
	}

	return nil, refuse("There is nothing to do.")
}

func kindOf(ctx context.Context, err error) (int, string) {
	var refused *Refused
	var failed *duckdb.Error
	switch {
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity, "refused"
	case errors.Is(err, ErrChanged):
		return http.StatusUnprocessableEntity, "changed"
	case errors.Is(err, ErrBusy):
		return http.StatusServiceUnavailable, "busy"
	case errors.Is(err, ErrTooLarge):
		return http.StatusUnprocessableEntity, "too_large"
	case ctx.Err() != nil:
		return http.StatusGatewayTimeout, "timeout"
	case errors.As(err, &failed) && failed.Type == duckdb.ErrorTypeOutOfMemory:
		return http.StatusUnprocessableEntity, "memory"
	}

	return http.StatusUnprocessableEntity, "failed"
}

// bound are the parameters as the driver takes them: a whole number stays one.
func bound(params []any) []any {
	values := make([]any, len(params))
	for i, param := range params {
		values[i] = param
		if number, ok := param.(json.Number); ok {
			if whole, err := number.Int64(); err == nil {
				values[i] = whole
			} else if decimal, err := number.Float64(); err == nil {
				values[i] = decimal
			}
		}
	}

	return values
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
