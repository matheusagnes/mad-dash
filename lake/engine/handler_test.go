package engine

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deaf does not stop when it is asked to, as DuckDB sometimes does.
type deaf struct{ forever chan struct{} }

func (d deaf) Query(context.Context, string, []any, int) (*Answer, error) {
	<-d.forever

	return nil, context.Canceled
}

func (d deaf) Each(context.Context, string, []any, int, func([]Column) error, func([]any) error) (bool, error) {
	<-d.forever

	return false, context.Canceled
}

func (d deaf) without([]Hidden) asker { return d }

func (d deaf) hidden(message string) string { return message }

func TestAQueryThatDoesNotStopEndsTheEngine(t *testing.T) {
	reader := deaf{make(chan struct{})}
	defer close(reader.forever)
	ended := make(chan struct{})
	server := httptest.NewServer(Handler(reader, 10*time.Millisecond, func() { close(ended) }))
	defer server.Close()
	response, err := http.Post(server.URL+"/query", "application/json", strings.NewReader(`{"sql": "SELECT 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusGatewayTimeout || !strings.Contains(string(body), `"timeout"`) {
		t.Errorf("whoever asked got %d %s (%v)", response.StatusCode, body, err)
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Error("the engine goes on")
	}
}
