package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Handler answers POST /query. Whoever closes the request stops its query.
func Handler(reader *Reader, timeout time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /query", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQuestion))
		decoder.UseNumber()
		var asked question
		if err := decoder.Decode(&asked); err != nil {
			write(w, http.StatusBadRequest, failure{"unreadable", err.Error()})

			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		answer, err := reader.Query(ctx, asked.SQL, bound(asked.Params), min(max(asked.Limit, 1), maxRows))
		if err != nil {
			status, code := kindOf(ctx, err)
			write(w, status, failure{code, reader.hidden(err.Error())})

			return
		}
		write(w, http.StatusOK, answer)
	})

	return mux
}

func kindOf(ctx context.Context, err error) (int, string) {
	var refused *Refused
	var failed *duckdb.Error
	switch {
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity, "refused"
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

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
