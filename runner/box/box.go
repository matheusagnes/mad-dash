// Package box runs one piece of Python in a process that can only compute. README.md says what is
// asked and what is answered.
package box

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type Settings struct {
	Python, Job string
	Slots       int
	Memory      int // megabytes
	Seconds     int
	Megabytes   int
	Wait        time.Duration
}

const (
	maxHead  = 1 << 20 // the code, and what the tables are like
	maxRow   = 4 << 20
	maxSaid  = 64 << 10 // of what the code prints
	maxNames = 1_000
	toArrive = 10 * time.Minute // the rows that the code reads
	firstUID = 200_000
	uids     = 1_000_000
)

// Failure is why there is no table.
type Failure struct {
	Code    string `json:"code"` // code, shape, memory, timeout, too_large, stopped
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"` // of the code
	Said    string `json:"said,omitempty"` // what it printed until then
}

type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type asked struct {
	Code    string `json:"code"`
	Seconds int    `json:"seconds"`
	Rows    int    `json:"rows"`
}

// line is one of the answer. A row is not looked at more than to know that it is one.
type line struct {
	Columns []Column        `json:"columns,omitempty"`
	Row     json.RawMessage `json:"row,omitempty"`
	Failure *Failure        `json:"failure,omitempty"`
	Done    *done           `json:"done,omitempty"`
}

type done struct {
	Rows int    `json:"rows"`
	MS   int64  `json:"ms"`
	Said string `json:"said"`
}

type box struct {
	Settings
	slots chan struct{}
	last  atomic.Uint32
}

func New(s Settings) http.Handler {
	b := &box{Settings: s, slots: make(chan struct{}, s.Slots)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]int{"slots": s.Slots, "memory": s.Memory, "seconds": s.Seconds, "running": len(b.slots)})
	})
	mux.HandleFunc("POST /run", b.run)

	return mux
}

func (b *box) run(w http.ResponseWriter, r *http.Request) {
	body := bufio.NewReaderSize(r.Body, 64<<10)
	head, err := readLine(body, maxHead)
	var ask asked
	if err == nil {
		err = json.Unmarshal(head, &ask)
	}
	if err != nil || strings.TrimSpace(ask.Code) == "" || ask.Rows < 1 {
		refuse(w, http.StatusUnprocessableEntity, "refused", "The first line says the code, its tables and how many rows it may make.")

		return
	}
	turn := time.NewTimer(b.Wait)
	defer turn.Stop()
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-turn.C:
		refuse(w, http.StatusServiceUnavailable, "busy", "Every place to run code is in use.")

		return
	case <-r.Context().Done():
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	http.NewResponseController(w).EnableFullDuplex()
	out := bufio.NewWriterSize(w, 64<<10)
	end := b.do(r.Context(), ask, head, body, out)
	written, _ := json.Marshal(end)
	out.Write(append(written, '\n'))
	out.Flush()
}

func refuse(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(Failure{Code: code, Message: message})
}

var (
	errTime   = errors.New("it took too long")
	errArrive = errors.New("its rows did not arrive")
)

// do gives the last line of the answer.
func (b *box) do(ctx context.Context, ask asked, head []byte, rows io.Reader, out io.Writer) line {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	started := time.Now()
	arriving := time.AfterFunc(toArrive, func() { stop(errArrive) })
	defer arriving.Stop()

	answer, theirs, err := os.Pipe()
	if err != nil {
		return failed("stopped", err.Error())
	}
	defer answer.Close()
	// Nobody else has this number, so what one leaves in the kernel is of no use to the next.
	uid := firstUID + b.last.Add(1)%uids
	cmd := exec.CommandContext(ctx, b.Python, "-I", "-B", b.Job, fmt.Sprint(b.Memory))
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/", "LANG=C.UTF-8", "TZ=UTC", "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1"}
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}, Setsid: true, Pdeathsig: syscall.SIGKILL}
	said := &capped{left: maxSaid}
	cmd.Stdout, cmd.Stderr = said, said
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	theirs.Close()
	if err != nil {
		return failed("stopped", err.Error())
	}
	go func() {
		defer stdin.Close()
		if _, err := stdin.Write(append(head, '\n')); err != nil {
			return
		}
		if _, err := io.Copy(stdin, rows); err != nil {
			return // it ended before, or whoever asks went away
		}
		arriving.Stop()
		limit := time.Duration(min(max(ask.Seconds, 1), b.Seconds)) * time.Second
		time.AfterFunc(limit, func() { stop(errTime) })
	}()

	made, problem := b.read(answer, ask.Rows, out)
	if problem != nil {
		stop(nil)
	}
	err = cmd.Wait()
	switch cause := context.Cause(ctx); {
	case problem != nil:
	case errors.Is(cause, errTime):
		problem = &Failure{Code: "timeout", Message: "The code took longer than it may."}
	case cause != nil:
		problem = &Failure{Code: "stopped", Message: cause.Error()}
	case err != nil:
		// Without a word of its own, it was ended by the system.
		problem = &Failure{Code: "memory", Message: "The code ended in the middle, most likely for lack of memory."}
	case made < 0:
		problem = &Failure{Code: "stopped", Message: "The code ended without a table."}
	}
	if problem != nil {
		problem.Message, problem.Said = strings.ToValidUTF8(problem.Message, "?"), said.String()

		return line{Failure: problem}
	}

	return line{Done: &done{made, time.Since(started).Milliseconds(), said.String()}}
}

func failed(code, message string) line { return line{Failure: &Failure{Code: code, Message: message}} }

// A type is one of these, whatever the code says of its columns.
var types = regexp.MustCompile(`\A(BIGINT|DOUBLE|BOOLEAN|DATE|TIMESTAMP|VARCHAR|DECIMAL\([0-9]{1,2},[0-9]{1,2}\))\z`)

// read passes on what the code answers. By then the process does what the code wants, so nothing
// here is as it should be until it is looked at. It gives -1 when there was no table.
func (b *box) read(answer io.Reader, most int, out io.Writer) (int, *Failure) {
	reader, left, rows := bufio.NewReaderSize(answer, 64<<10), int64(b.Megabytes)<<20, -1
	shape := func(message string) *Failure { return &Failure{Code: "shape", Message: message} }
	for {
		text, err := readLine(reader, maxRow)
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return rows, &Failure{Code: "too_large", Message: "One row is too large."}
		}
		var said line
		if json.Unmarshal(text, &said) != nil {
			return rows, shape("The answer cannot be read.")
		}
		switch {
		case said.Failure != nil:
			return rows, &Failure{Code: known(said.Failure.Code), Message: cut(said.Failure.Message, 2_000), Line: said.Failure.Line}
		case rows < 0 && len(said.Columns) > 0 && len(said.Columns) <= maxNames:
			names := map[string]bool{}
			for _, column := range said.Columns {
				name := strings.ToLower(column.Name) // as the databases see it
				switch {
				case strings.TrimSpace(name) == "" || len(name) > 255:
					return rows, shape(fmt.Sprintf("The column %d has no name, or one that is too long.", len(names)+1))
				case names[name]:
					return rows, shape(fmt.Sprintf("There are two columns called %q.", column.Name))
				case !types.MatchString(column.Type):
					return rows, shape(fmt.Sprintf("The column %q has a type that is not known.", column.Name))
				}
				names[name] = true
			}
			rows, said = 0, line{Columns: said.Columns}
		case rows >= 0 && len(said.Row) > 0 && said.Row[0] == '{':
			if rows++; rows > most {
				return rows, &Failure{Code: "too_large", Message: fmt.Sprintf("The code made more than %d rows.", most)}
			}
			said = line{Row: said.Row}
		default:
			return rows, shape("The answer has something that is not a row.")
		}
		written, err := json.Marshal(said)
		if err != nil {
			return rows, shape("The answer cannot be read.")
		}
		if left -= int64(len(written)); left < 0 {
			return rows, &Failure{Code: "too_large", Message: fmt.Sprintf("The code made more than %d MB.", b.Megabytes)}
		}
		if _, err := out.Write(append(written, '\n')); err != nil {
			return rows, &Failure{Code: "stopped", Message: "Whoever asked went away."}
		}
	}
}

func known(code string) string {
	if code == "code" || code == "shape" || code == "memory" {
		return code
	}

	return "code"
}

func cut(text string, most int) string {
	if len(text) > most {
		return text[:most]
	}

	return text
}

var errLong = errors.New("the line is too long")

func readLine(r *bufio.Reader, most int) ([]byte, error) {
	var whole []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(whole)+len(part) > most {
			return nil, errLong
		}
		whole = append(whole, part...)
		switch {
		case err == nil:
			return whole[:len(whole)-1], nil
		case errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF) && len(whole) > 0:
			return whole, nil
		default:
			return nil, err
		}
	}
}

// capped keeps the start of what the code prints, and lets it go on printing.
type capped struct {
	kept bytes.Buffer // not embedded: its ReadFrom would take everything
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	kept := p[:min(len(p), c.left)]
	c.left -= len(kept)
	c.kept.Write(kept)

	return len(p), nil
}

func (c *capped) String() string { return strings.ToValidUTF8(c.kept.String(), "?") }
