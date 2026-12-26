// Package runner asks the program of ../../runner to run a piece of Python on some rows. That one has
// no network and no secret, so what the code needs goes with it.
package runner

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"app/engine/lake"
	"app/engine/transport"
)

type Client struct{ http *http.Client }

// Dial does not connect: the program may start after this.
func Dial(socket string) *Client {
	return &Client{&http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
		MaxIdleConns: 4, IdleConnTimeout: time.Minute,
	}}}
}

// Input is a table that the code reads, by its name.
type Input struct {
	Name    string
	Columns []lake.Column
	// Rows gives each row, in the order of the columns, until give fails.
	Rows func(ctx context.Context, give func(row []any) error) error
}

type Work struct {
	Code    string
	Seconds int
	Rows    int // how many it may make
	Inputs  []Input
}

// Done is how it went. Said is what the code printed: it may have rows, so it is not for a log.
type Done struct {
	Rows int    `json:"rows"`
	MS   int64  `json:"ms"`
	Said string `json:"said"`
}

// Failure is why there is no table. Message and Said may have a value of the rows, so they are only
// for who may read them, and Error has neither.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line"` // of the code, or 0
	Said    string `json:"said"`
}

func (f *Failure) Error() string { return "runner: " + f.Code }

// The codes of a Failure.
const (
	Code     = "code"
	Shape    = "shape"
	Memory   = "memory"
	Timeout  = "timeout"
	TooLarge = "too_large"
	Stopped  = "stopped" // it ended without a table
	Refused  = "refused"
	Busy     = "busy"
	Off      = "off" // it did not answer, or not until the end
)

// Passing tells whether trying later may work.
func (f *Failure) Passing() bool { return f.Code == Busy || f.Code == Off }

const maxLine = 8 << 20 // of the answer, which has rows of 4 MB at most

// Run gives each row that the code makes to take, with the columns as a query of the lake would have
// them. The rows are worth nothing when it fails, however many came before.
func (c *Client) Run(ctx context.Context, work Work, take func(columns []transport.Column, row []any) error) ([]transport.Column, *Done, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	body, into := io.Pipe()
	reason, fed := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(fed)
		err := feed(ctx, into, work)
		if err != nil {
			reason <- err
		}
		into.CloseWithError(err)
	}()
	columns, done, err := c.ask(ctx, body, take)
	var problem error
	select {
	case problem = <-reason:
	default: // what goes wrong from here on is because it is over
	}
	stop()
	body.Close()
	<-fed
	// The reason that the rows did not go is better than the one of the code that waited for them.
	if problem != nil && !errors.Is(problem, io.ErrClosedPipe) {
		return nil, nil, problem
	}
	if err != nil {
		return nil, nil, err
	}

	return columns, done, nil
}

func (c *Client) ask(ctx context.Context, body io.Reader, take func([]transport.Column, []any) error) ([]transport.Column, *Done, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://runner/run", body)
	if err != nil {
		return nil, nil, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}

		return nil, nil, &Failure{Code: Off, Message: err.Error()}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		failure := new(Failure)
		if json.UnmarshalRead(io.LimitReader(response.Body, 64<<10), failure) != nil || failure.Code == "" {
			failure = &Failure{Code: Off, Message: fmt.Sprintf("it answered %d", response.StatusCode)}
		}

		return nil, nil, failure
	}

	return read(ctx, response.Body, take)
}

type column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func read(ctx context.Context, body io.Reader, take func([]transport.Column, []any) error) ([]transport.Column, *Done, error) {
	lines := bufio.NewScanner(body)
	lines.Buffer(make([]byte, 64<<10), maxLine)
	var columns []transport.Column
	for lines.Scan() {
		var line struct {
			Columns []column                  `json:"columns"`
			Row     map[string]jsontext.Value `json:"row"`
			Failure *Failure                  `json:"failure"`
			Done    *Done                     `json:"done"`
		}
		if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
			if lines.Err() != nil { // half of a line, as the connection was cut
				break
			}

			return nil, nil, &Failure{Code: Shape, Message: "The answer cannot be read."}
		}
		switch {
		case line.Failure != nil:
			return nil, nil, line.Failure
		case line.Done != nil && columns != nil:
			return columns, line.Done, nil
		case columns == nil && len(line.Columns) > 0:
			for _, one := range line.Columns {
				columns = append(columns, transport.Column{Name: one.Name, Type: one.Type})
			}
		case columns != nil && line.Row != nil:
			row := make([]any, len(columns))
			for i, one := range columns {
				cell, err := cellOf(one.Type, line.Row[one.Name])
				if err != nil {
					return nil, nil, &Failure{Code: Shape, Message: fmt.Sprintf("The column %q has a value that is not a %s.", one.Name, one.Type)}
				}
				row[i] = cell
			}
			if err := take(columns, row); err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, &Failure{Code: Shape, Message: "The answer has something that is not a row."}
		}
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}

	return nil, nil, &Failure{Code: Off, Message: "The answer ended in the middle."}
}

// cellOf gives a value as a query would. The code chose both the value and the type.
func cellOf(kind string, value jsontext.Value) (any, error) {
	if len(value) == 0 || value.Kind() == 'n' {
		return nil, nil
	}
	switch kind {
	case lake.Bigint:
		return decoded[int64](value)
	case lake.Double:
		return decoded[float64](value)
	case lake.Boolean:
		return decoded[bool](value)
	}

	return decoded[string](value) // an exact number, a date and a time are texts too
}

func decoded[T any](value jsontext.Value) (any, error) {
	var cell T
	err := json.Unmarshal(value, &cell)

	return cell, err
}

type table struct {
	Name    string   `json:"name"`
	Columns []column `json:"columns"`
}

func feed(ctx context.Context, into io.Writer, work Work) error {
	tables := make([]table, len(work.Inputs))
	for i, input := range work.Inputs {
		tables[i] = table{input.Name, make([]column, len(input.Columns))}
		for j, one := range input.Columns {
			tables[i].Columns[j] = column{one.Name, one.Type}
		}
	}
	out := bufio.NewWriterSize(into, 64<<10)
	err := json.MarshalWrite(out, struct {
		Code    string  `json:"code"`
		Seconds int     `json:"seconds"`
		Rows    int     `json:"rows"`
		Inputs  []table `json:"inputs"`
	}{work.Code, work.Seconds, work.Rows, tables})
	if err != nil {
		return err
	}
	out.WriteByte('\n')
	var line []byte
	for _, input := range work.Inputs {
		err := input.Rows(ctx, func(row []any) (err error) {
			if line, err = lake.AppendRow(line[:0], input.Columns, row); err != nil {
				return err
			}
			_, err = out.Write(append(line, '\n'))

			return err
		})
		if err != nil {
			return err
		}
		out.WriteString("null\n")
	}

	return out.Flush()
}

// Room is what the program has.
type Room struct {
	Slots   int `json:"slots"`
	Memory  int `json:"memory"` // megabytes
	Seconds int `json:"seconds"`
	Running int `json:"running"`
}

// Healthy fails when it does not answer.
func (c *Client) Healthy(ctx context.Context) (*Room, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://runner/healthy", nil)
	if err != nil {
		return nil, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, &Failure{Code: Off, Message: err.Error()}
	}
	defer response.Body.Close()
	room := new(Room)
	if err := json.UnmarshalRead(response.Body, room); err != nil || response.StatusCode != http.StatusOK {
		return nil, &Failure{Code: Off, Message: fmt.Sprintf("it answered %d", response.StatusCode)}
	}

	return room, nil
}
