package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

const (
	maxQuestion = 1 << 20
	maxRows     = 100_000
	maxSeconds  = 600
)

type question struct {
	SQL    string `json:"sql"`
	Params []any  `json:"params"`
	Limit  int    `json:"limit"`
	// Seconds is how long it may take, when it is not the usual.
	Seconds int `json:"seconds"`
	// Lines asks for the columns, each row and End in a line of their own, as they come. Then
	// there is no limit of size, and the one of rows is whatever was asked for.
	Lines bool `json:"lines"`
	// Hide are the columns that are not there for whoever asks.
	Hide []Hidden `json:"hide"`
}

// End is the last line. An answer without it is not whole.
type End struct {
	Truncated bool     `json:"truncated"`
	Failure   *Failure `json:"failure,omitempty"`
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
	Each(ctx context.Context, statement string, params []any, limit int, begin func([]Column) error, give func([]any) error) (bool, error)
	without(columns []Hidden) asker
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
		most := timeout
		if asked.Seconds > 0 {
			most = time.Duration(min(asked.Seconds, maxSeconds)) * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), most)
		defer cancel()
		// Whoever does not take the lines would look like a query that does not stop. The others hear
		// that one did not, which is said after the patience is over.
		last := most + 2*patience
		if asked.Lines {
			last = most + patience/2
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(last))
		reader := reader.without(asked.Hide)
		var answer *Answer
		var err error
		var sent *lines
		if asked.Lines {
			sent = &lines{to: json.NewEncoder(w)}
			w.Header().Set("Content-Type", "application/x-ndjson")
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			if limit := max(asked.Limit, 1); asked.Lines {
				err = sent.write(ctx, reader, &asked, limit)
			} else {
				answer, err = reader.Query(ctx, asked.SQL, bound(asked.Params), min(limit, maxRows))
			}
		}()
		select {
		case <-done:
		case <-time.After(most + patience):
			if asked.Lines {
				// There is no telling what it is writing now. Without an end, whoever asked knows.
				answering.Lock()
				stuck()

				return
			}
			reply(w, http.StatusGatewayTimeout, Failure{"timeout", "The query did not stop."})
			answering.Lock()
			stuck()

			return
		}
		if err != nil {
			status, failure := why(ctx, err, reader.hidden)
			if sent != nil && sent.begun {
				sent.to.Encode(End{Failure: &failure})
			} else {
				reply(w, status, failure)
			}

			return
		}
		if !asked.Lines {
			reply(w, http.StatusOK, answer)
		}
	})

	return mux
}

// lines is an answer that is written while it is read.
type lines struct {
	to    *json.Encoder
	begun bool
}

func (l *lines) write(ctx context.Context, reader asker, asked *question, limit int) error {
	more, err := reader.Each(ctx, asked.SQL, bound(asked.Params), limit, func(columns []Column) error {
		l.begun = true

		return l.to.Encode(columns)
	}, func(row []any) error { return l.to.Encode(row) })
	if err != nil {
		return err
	}

	return l.to.Encode(End{Truncated: more})
}

// Order is what a writer is asked to do: one of these.
type Order struct {
	Deliver *Delivery `json:"deliver,omitempty"`
	Tidy    *Tidying  `json:"tidy,omitempty"`
	Drop    string    `json:"drop,omitempty"`
	Clear   bool      `json:"clear,omitempty"` // every table
	Look    *Erasure  `json:"look,omitempty"`
	Erase   *Erasure  `json:"erase,omitempty"`
	Move    string    `json:"move,omitempty"`  // to Disk or InStore. Switch has to come after it
	Lost    bool      `json:"lost,omitempty"`  // which tables lost files
	Empty   bool      `json:"empty,omitempty"` // for a lake that is going to be deleted
}

// Outcome is what became of an order.
type Outcome struct {
	Status  int             `json:"status"` // of HTTP
	Answer  json.RawMessage `json:"answer,omitempty"`
	Failure *Failure        `json:"failure,omitempty"`
}

// Carry does an order. The failures are in the outcome.
func Carry(ctx context.Context, lake Lake, o Options, order Order) Outcome {
	answer, err := carry(ctx, lake, o, order)
	var text []byte
	if err == nil {
		text, err = json.Marshal(answer)
	}
	if err != nil {
		status, failure := why(ctx, err, func(message string) string {
			if o.Store != nil {
				message = strings.ReplaceAll(o.Store.hidden(message), o.Store.files(filepath.Base(lake.Folder)), "")
			}

			return strings.ReplaceAll(message, lake.Folder, "")
		})

		return Outcome{Status: status, Failure: &failure}
	}

	return Outcome{Status: http.StatusOK, Answer: text}
}

func carry(ctx context.Context, lake Lake, o Options, order Order) (any, error) {
	writer, err := OpenWriter(ctx, lake, o)
	if err != nil {
		return nil, err
	}
	defer writer.Close()
	answer, err := writer.carry(ctx, order)
	writer.note(ctx)

	return answer, err
}

func (w *Writer) carry(ctx context.Context, order Order) (any, error) {
	switch {
	case order.Deliver != nil:
		return w.Deliver(ctx, order.Deliver)
	case order.Tidy != nil:
		return nil, w.Tidy(ctx, *order.Tidy)
	case order.Drop != "":
		return nil, w.Drop(ctx, order.Drop)
	case order.Clear:
		return nil, w.Clear(ctx)
	case order.Look != nil:
		return w.Look(ctx, *order.Look)
	case order.Erase != nil:
		return w.Erase(ctx, *order.Erase)
	case order.Move != "":
		return w.Move(ctx, order.Move)
	case order.Lost:
		return w.Lost(ctx)
	case order.Empty:
		return nil, w.Empty(ctx)
	}

	return nil, refuse("There is nothing to do.")
}

// why is what is told of an error. What a store says is only for the log of whoever installed it.
func why(ctx context.Context, err error, hidden func(string) string) (int, Failure) {
	status, code := kindOf(ctx, err)
	message := hidden(err.Error())
	if code == "lost" {
		slog.Error("A file is not where the catalog says.", "error", message)
		message = ErrLost.Error()
	}
	if code == "store" {
		slog.Error("The store of the files did not do what it was asked.", "error", message)
		message = "The store of the files did not answer."
	}

	return status, Failure{code, message}
}

func kindOf(ctx context.Context, err error) (int, string) {
	var refused *Refused
	var failed *duckdb.Error
	switch {
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity, "refused"
	case errors.Is(err, ErrChanged):
		return http.StatusUnprocessableEntity, "changed"
	case errors.Is(err, ErrRepeated):
		return http.StatusUnprocessableEntity, "repeated"
	case errors.Is(err, ErrGone):
		return http.StatusUnprocessableEntity, "gone"
	case isLost(err):
		return http.StatusUnprocessableEntity, "lost"
	case errors.Is(err, ErrLeft):
		return http.StatusInternalServerError, "left"
	case errors.Is(err, ErrBusy):
		return http.StatusServiceUnavailable, "busy"
	case errors.Is(err, ErrTooLarge):
		return http.StatusUnprocessableEntity, "too_large"
	case ctx.Err() != nil:
		return http.StatusGatewayTimeout, "timeout"
	case errors.As(err, &failed) && failed.Type == duckdb.ErrorTypeOutOfMemory:
		return http.StatusUnprocessableEntity, "memory"
	case failed != nil && ofTheStore(failed):
		return http.StatusServiceUnavailable, "store"
	}

	return http.StatusUnprocessableEntity, "failed"
}

// ofTheStore tells an address from a file of the disk, which has the same type of error.
func ofTheStore(failed *duckdb.Error) bool {
	return failed.Type == duckdb.ErrorTypeHTTP ||
		failed.Type == duckdb.ErrorTypeIO && (strings.Contains(failed.Msg, remote) || strings.Contains(failed.Msg, "http://") || strings.Contains(failed.Msg, "https://"))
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
