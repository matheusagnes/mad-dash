package runner_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"app/engine/lake"
	"app/engine/runner"
	"app/engine/transport"
)

// pretend answers as the program would, without running anything.
func pretend(t *testing.T, answer http.HandlerFunc) *runner.Client {
	t.Helper()
	folder, err := os.MkdirTemp("", "r") // a socket has a short path
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: answer}
	go server.Serve(listener)
	t.Cleanup(func() {
		server.Close()
		os.RemoveAll(folder)
	})

	return runner.Dial(filepath.Join(folder, "s"))
}

func orders(rows ...[]any) runner.Input {
	return runner.Input{
		Name:    "orders",
		Columns: []lake.Column{{Name: "id", Type: lake.Bigint}, {Name: "total", Type: "DECIMAL(10,2)"}, {Name: `na"me`, Type: lake.Text}},
		Rows: func(_ context.Context, give func([]any) error) error {
			for _, row := range rows {
				if err := give(row); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

func answers(lines ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
	}
}

const twoColumns = `{"columns":[{"name":"day","type":"DATE"},{"name":"n","type":"BIGINT"},{"name":"exact","type":"DECIMAL(38,2)"},{"name":"x","type":"DOUBLE"}]}`

func TestTheRowsGoAndTheTableComes(t *testing.T) {
	var got string
	client := pretend(t, func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		got = string(text)
		fmt.Fprintln(w, twoColumns)
		fmt.Fprintln(w, `{"row":{"day":"2026-01-02","n":9007199254740993,"exact":"0.10","x":1}}`)
		fmt.Fprintln(w, `{"row":{"day":null}}`)
		fmt.Fprintln(w, `{"done":{"rows":2,"ms":5,"said":"hello"}}`)
	})
	var rows [][]any
	columns, done, err := client.Run(t.Context(), runner.Work{Code: "x", Seconds: 9, Rows: 10, Inputs: []runner.Input{orders([]any{int64(1), "2.50", "a\nb"}, []any{int64(2), nil, nil})}},
		func(_ []transport.Column, row []any) error {
			rows = append(rows, row)

			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"code":"x","seconds":9,"rows":10,"inputs":[{"name":"orders","columns":[{"name":"id","type":"BIGINT"},{"name":"total","type":"DECIMAL(10,2)"},{"name":"na\"me","type":"VARCHAR"}]}]}
{"id":1,"total":"2.50","na\"me":"a\nb"}
{"id":2}
null
`
	if got != want {
		t.Errorf("it was asked\n%s\nand not\n%s", got, want)
	}
	if !reflect.DeepEqual(rows, [][]any{{"2026-01-02", int64(9007199254740993), "0.10", 1.0}, {nil, nil, nil, nil}}) {
		t.Errorf("got %#v", rows)
	}
	if len(columns) != 4 || columns[2] != (transport.Column{Name: "exact", Type: "DECIMAL(38,2)"}) || done.Said != "hello" {
		t.Errorf("got %v and %v", columns, done)
	}
}

func TestAnAnswerThatIsNotWholeIsWorthNothing(t *testing.T) {
	for name, one := range map[string]struct {
		code  string
		lines []string
	}{
		"cut":                 {runner.Off, []string{twoColumns, `{"row":{"n":1}}`}},
		"nothing":             {runner.Off, nil},
		"done without table":  {runner.Shape, []string{`{"done":{"rows":0}}`}},
		"a row before":        {runner.Shape, []string{`{"row":{"n":1}}`}},
		"another kind":        {runner.Shape, []string{twoColumns, `{"row":{"n":"one"}}`, `{"done":{"rows":1}}`}},
		"a number for a date": {runner.Shape, []string{twoColumns, `{"row":{"day":1}}`, `{"done":{"rows":1}}`}},
		"no JSON":             {runner.Shape, []string{`<img src=x>`}},
		"a failure after":     {runner.Memory, []string{twoColumns, `{"row":{"n":1}}`, `{"failure":{"code":"memory","message":"secret value"}}`}},
	} {
		_, _, err := pretend(t, answers(one.lines...)).Run(t.Context(), runner.Work{Code: "x", Rows: 1}, func([]transport.Column, []any) error { return nil })
		failed, ok := errors.AsType[*runner.Failure](err)
		if !ok || failed.Code != one.code {
			t.Errorf("%s: got %v", name, err)
		}
		if strings.Contains(fmt.Sprint(err), "secret") {
			t.Errorf("%s: a value goes to the log in %v", name, err)
		}
	}
}

func TestAnAnswerCutInTheMiddleOfALineMayBeTriedAgain(t *testing.T) {
	client := pretend(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, twoColumns+"\n"+`{"row":{"n":`)
		http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	_, _, err := client.Run(t.Context(), runner.Work{Code: "x", Rows: 1}, func([]transport.Column, []any) error { return nil })
	if failed, ok := errors.AsType[*runner.Failure](err); !ok || !failed.Passing() {
		t.Errorf("got %v", err)
	}
}

func TestWhyTheRowsDidNotGoIsTheReason(t *testing.T) {
	broken := errors.New("the database went away")
	input := orders()
	input.Rows = func(_ context.Context, give func([]any) error) error {
		if err := give([]any{int64(1), nil, nil}); err != nil {
			return err
		}

		return broken
	}
	client := pretend(t, func(w http.ResponseWriter, r *http.Request) { io.Copy(io.Discard, r.Body) })
	_, _, err := client.Run(t.Context(), runner.Work{Code: "x", Rows: 1, Inputs: []runner.Input{input}}, nil)
	if !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
}

// A refusal comes before the rows were read, which may be many.
func TestARefusalDoesNotWaitForTheRows(t *testing.T) {
	client := pretend(t, func(w http.ResponseWriter, r *http.Request) {
		bufio.NewReader(r.Body).ReadString('\n')
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"code":"busy","message":"Every place to run code is in use."}`)
	})
	input := orders()
	input.Rows = func(ctx context.Context, give func([]any) error) error {
		for ctx.Err() == nil {
			if err := give([]any{int64(1), "1", strings.Repeat("x", 1000)}); err != nil {
				return err
			}
		}

		return ctx.Err()
	}
	_, _, err := client.Run(t.Context(), runner.Work{Code: "x", Rows: 1, Inputs: []runner.Input{input}}, nil)
	failed, ok := errors.AsType[*runner.Failure](err)
	if !ok || failed.Code != runner.Busy || !failed.Passing() {
		t.Errorf("got %v", err)
	}
}

func TestWhoeverTakesMayStop(t *testing.T) {
	enough := errors.New("enough")
	_, _, err := pretend(t, answers(twoColumns, `{"row":{"n":1}}`, `{"row":{"n":2}}`, `{"done":{"rows":2}}`)).
		Run(t.Context(), runner.Work{Code: "x", Rows: 9}, func([]transport.Column, []any) error { return enough })
	if !errors.Is(err, enough) {
		t.Errorf("got %v", err)
	}
	if _, _, err = runner.Dial("/nowhere").Run(t.Context(), runner.Work{Code: "x", Rows: 1}, nil); err == nil || err.Error() != "runner: off" {
		t.Errorf("got %v", err)
	}
}

// TestTheRealOne asks the program that people install. MD_TEST_RUNNER is its socket.
func TestTheRealOne(t *testing.T) {
	socket := os.Getenv("MD_TEST_RUNNER")
	if socket == "" {
		t.Skip("MD_TEST_RUNNER is the socket of a runner")
	}
	var rows [][]any
	columns, done, err := runner.Dial(socket).Run(t.Context(), runner.Work{
		Code:    "def transform(orders):\n    print('seen', len(orders))\n    return orders.assign(twice=orders.total * 2)[['id', 'twice']]",
		Seconds: 30, Rows: 10, Inputs: []runner.Input{orders([]any{int64(1), "2.50", "a"}, []any{int64(2), "0.10", nil})},
	}, func(_ []transport.Column, row []any) error {
		rows = append(rows, row)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows, [][]any{{int64(1), "5.00"}, {int64(2), "0.20"}}) || columns[1].Type != "DECIMAL(38,2)" || strings.TrimSpace(done.Said) != "seen 2" {
		t.Errorf("got %v, %v and %v", columns, rows, done)
	}
}
