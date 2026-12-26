// Package keeper starts the engine of an organization when somebody asks about it, and ends it
// when nobody does.
//
// Each one is a process: a failure in the C++ of DuckDB, or a lack of memory, ends the one of
// one organization, and the next question starts another.
package keeper

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"

	"lake/engine"
)

type Settings struct {
	Program    string // mad-lake
	Root       string // a folder for each organization
	Extensions string
	Temporary  string
	// Disk is how many megabytes all the engines may write there together. Each one has the
	// same part of it, so they cannot go over it however many run.
	Disk int
	// Readers and Writers are how many run at the same time.
	Readers      int
	Writers      int
	Memory       string
	WriterMemory string
	Timeout      time.Duration
	// Wait is for an engine to be free, when as many as Readers are in use.
	Wait time.Duration
	Idle time.Duration
	// Environment is what the engines get from around them: where the store is, if there is one.
	Environment []string
	// OnlyRead refuses the orders. It is for a copy of an installation, whose files in the store are
	// the ones of the real one.
	OnlyRead bool
}

// Installation is the name of the one that has a folder, which is made the first time. A backup does
// not have it, so a copy of an installation is another one.
func Installation(root string) (string, error) {
	path := filepath.Join(root, "installation")
	name, err := os.ReadFile(path)
	if err == nil && len(name) == 0 {
		err = errors.New(path + " is empty")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return string(name), err
	}
	made := rand.Text()
	if err := os.WriteFile(path+".new", []byte(made), 0o600); err != nil {
		return "", err
	}

	return made, os.Rename(path+".new", path)
}

type Keeper struct {
	settings Settings
	writers  chan struct{}
	stop     context.CancelFunc
	sweeping sync.WaitGroup

	mu      sync.Mutex
	readers map[string]*reader
	// closed are the lakes that nobody may read for a moment.
	closed map[string]bool
	// turns has whoever is writing in each lake. They are never taken away: there is one for
	// each organization, and it is small.
	turns map[string]chan struct{}
}

func New(settings Settings) *Keeper {
	ctx, stop := context.WithCancel(context.Background())
	k := &Keeper{settings: settings, writers: make(chan struct{}, settings.Writers), stop: stop, readers: map[string]*reader{}, closed: map[string]bool{}, turns: map[string]chan struct{}{}}
	if room, err := k.room(); err != nil {
		slog.Error("The free space of the temporary disk is not known.", "error", err)
	} else if !room.Enough {
		slog.Warn("The temporary disk has less space than the engines may use together. It may fill up before they reach their limit: give it more, or lower -disk.",
			"free_mb", room.Free, "disk_mb", room.Limit)
	}
	k.sweeping.Go(func() {
		tick := time.NewTicker(max(settings.Idle/4, 10*time.Millisecond))
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				k.sweep(time.Now().Add(-settings.Idle))
			}
		}
	})

	return k
}

// Close ends every engine.
func (k *Keeper) Close() {
	k.stop()
	k.sweeping.Wait()
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, one := range k.readers {
		one.end()
		delete(k.readers, name)
	}
}

const maxBody = 4 << 20

var lakeName = regexp.MustCompile(`^[0-9A-Za-z]{26}$`)

// Handler answers POST /lakes/{lake}/query, as an engine does, and /order, with what became of it.
func (k *Keeper) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, r *http.Request) {
		room, err := k.room()
		if err != nil {
			slog.Error("The free space of the temporary disk is not known.", "error", err)
			fail(w, http.StatusServiceUnavailable, "stopped", "The temporary disk cannot be read.")

			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]Room{"temporary": room})
	})
	take := func(do func(http.ResponseWriter, *http.Request, string, []byte)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			name := r.PathValue("lake")
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
			if err != nil || !lakeName.MatchString(name) {
				fail(w, http.StatusBadRequest, "unreadable", "This request cannot be read.")

				return
			}
			do(w, r, name, body)
		}
	}
	mux.HandleFunc("POST /lakes/{lake}/query", take(k.query))
	mux.HandleFunc("POST /lakes/{lake}/order", take(k.order))

	return mux
}

func fail(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(engine.Failure{Code: code, Message: message})
}

func (k *Keeper) query(w http.ResponseWriter, r *http.Request, name string, body []byte) {
	// An engine that died since the last question is only noticed by asking. A query changes
	// nothing, so it can be asked again.
	for again := range 2 {
		one, err := k.wait(r.Context(), name)
		if err != nil {
			k.refuse(w, r, name, err)

			return
		}
		response, err := one.ask(r.Context(), body)
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(response.StatusCode)
			io.Copy(w, response.Body)
			response.Body.Close()
			k.give(one)

			return
		}
		k.give(one)
		if r.Context().Err() != nil {
			return
		}
		slog.Warn("An engine did not answer.", "lake", name, "error", err, "again", again == 0)
		k.forget(one)
	}
	fail(w, http.StatusBadGateway, "stopped", "The engine stopped in the middle of this query.")
}

var (
	errBusy  = errors.New("every engine is in use")
	errEmpty = errors.New("nothing was published yet")
)

func (k *Keeper) refuse(w http.ResponseWriter, r *http.Request, name string, err error) {
	switch {
	case errors.Is(err, errEmpty):
		fail(w, http.StatusNotFound, "empty", "Nothing was published yet.")
	case errors.Is(err, errBusy):
		fail(w, http.StatusServiceUnavailable, "busy", "Every engine is in use. Try again in a moment.")
	default:
		slog.Error("An engine did not start.", "lake", name, "error", err)
		fail(w, http.StatusBadGateway, "stopped", "The engine did not start.")
	}
}

// wait is take for who has some time.
func (k *Keeper) wait(ctx context.Context, name string) (*reader, error) {
	for late := time.Now().Add(k.settings.Wait); ; {
		one, err := k.take(name)
		if !errors.Is(err, errBusy) || time.Now().After(late) {
			return one, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// take gives the engine of an organization, and starts it if there is none.
func (k *Keeper) take(name string) (*reader, error) {
	k.mu.Lock()
	if k.closed[name] {
		k.mu.Unlock()

		return nil, errBusy
	}
	one := k.readers[name]
	if one == nil {
		if _, err := os.Stat(filepath.Join(k.lake(name).Published(), "catalog.sqlite")); err != nil {
			k.mu.Unlock()

			return nil, errEmpty
		}
		if len(k.readers) >= k.settings.Readers && !k.free() {
			k.mu.Unlock()

			return nil, errBusy
		}
		one = &reader{name: name, started: make(chan struct{})}
		k.readers[name] = one
		// Without the lock: the others go on meanwhile.
		go func() {
			one.err = one.start(k.settings, k.lake(name).Published(), k.share())
			close(one.started)
		}()
	}
	one.using++
	k.mu.Unlock()

	<-one.started
	if one.err != nil {
		k.give(one)
		k.forget(one)

		return nil, one.err
	}

	return one, nil
}

func (k *Keeper) give(one *reader) {
	k.mu.Lock()
	defer k.mu.Unlock()
	one.using--
	one.last = time.Now()
}

// forget ends one that does not work. Another may already have its place.
func (k *Keeper) forget(one *reader) {
	k.mu.Lock()
	if k.readers[one.name] == one {
		delete(k.readers, one.name)
	}
	k.mu.Unlock()
	one.end()
}

// again ends the engine of an organization, and the next question begins another one. A query that
// is running is asked again.
func (k *Keeper) again(name string) {
	k.mu.Lock()
	one := k.readers[name]
	k.mu.Unlock()
	if one != nil {
		<-one.started
		k.forget(one)
	}
}

// change puts the lake where a move has copied it. The questions wait for a moment.
func (k *Keeper) change(ctx context.Context, name string) error {
	set := func(closed bool) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.closed[name] = closed
	}
	set(true)
	defer set(false)
	k.mu.Lock()
	one := k.readers[name]
	k.mu.Unlock()
	if one != nil {
		<-one.started
		k.forget(one)
		if one.gone != nil {
			<-one.gone
		}
	}

	return k.lake(name).Switch(ctx)
}

// free ends the engine that has been waiting the longest.
func (k *Keeper) free() bool {
	var oldest *reader
	for _, one := range k.readers {
		if one.using == 0 && (oldest == nil || one.last.Before(oldest.last)) {
			oldest = one
		}
	}
	if oldest == nil {
		return false
	}
	delete(k.readers, oldest.name)
	oldest.end()

	return true
}

func (k *Keeper) sweep(before time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, one := range k.readers {
		if one.using == 0 && one.last.Before(before) {
			delete(k.readers, name)
			one.end()
		}
	}
}

func (k *Keeper) lake(name string) engine.Lake {
	return engine.Lake{Folder: filepath.Join(k.settings.Root, name)}
}

// Room is what there is for large queries to write, in megabytes.
type Room struct {
	Limit  int  `json:"limit"` // for all the engines together
	Free   int  `json:"free"`
	Enough bool `json:"enough"`
}

func (k *Keeper) room() (Room, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(k.settings.Temporary, &disk); err != nil {
		return Room{}, err
	}
	free := int(disk.Bavail * uint64(disk.Bsize) >> 20)

	return Room{Limit: k.settings.Disk, Free: free, Enough: free >= k.settings.Disk}, nil
}

func (k *Keeper) share() string {
	return fmt.Sprintf("%dMiB", max(1, k.settings.Disk/(k.settings.Readers+k.settings.Writers)))
}

func (k *Keeper) turn(name string) chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.turns[name] == nil {
		k.turns[name] = make(chan struct{}, 1)
	}

	return k.turns[name]
}

// order runs a writer, which ends with the order. Whoever closes the request ends it before,
// and then nothing of it was written.
func (k *Keeper) order(w http.ResponseWriter, r *http.Request, name string, body []byte) {
	if k.settings.OnlyRead {
		fail(w, http.StatusUnprocessableEntity, "refused", "This engine only reads.")

		return
	}
	// The turn in the lake comes first: whoever waits for it does not take the place of a writer
	// of another organization.
	for _, place := range []chan struct{}{k.turn(name), k.writers} {
		select {
		case place <- struct{}{}:
			defer func() { <-place }()
		case <-r.Context().Done():
			return
		}
	}
	temporary, err := os.MkdirTemp(k.settings.Temporary, "lake-")
	if err != nil {
		k.refuse(w, r, name, err)

		return
	}
	defer os.RemoveAll(temporary)
	command := exec.CommandContext(r.Context(), k.settings.Program, "write", "-folder", k.lake(name).Folder,
		"-extensions", k.settings.Extensions, "-temporary", temporary, "-disk", k.share(), "-memory", k.settings.WriterMemory)
	command.Env = k.settings.environment()
	command.Stdin = bytes.NewReader(body)
	command.Stderr = os.Stderr
	said, err := command.Output()
	var outcome engine.Outcome
	if err == nil {
		err = json.Unmarshal(said, &outcome)
	}
	if err != nil {
		slog.Error("A writer stopped.", "lake", name, "error", err)
		fail(w, http.StatusBadGateway, "stopped", "The engine stopped in the middle of this order.")

		return
	}
	if outcome.Failure != nil {
		fail(w, outcome.Status, outcome.Failure.Code, outcome.Failure.Message)

		return
	}
	var asked engine.Order
	json.Unmarshal(body, &asked) // the writer has read it
	if asked.Move != "" && bytes.Contains(outcome.Answer, []byte(`"moved":true`)) {
		// Whoever asked may go away now: half of this is worse than all of it.
		if err := k.change(context.WithoutCancel(r.Context()), name); err != nil {
			slog.Error("A lake that was copied is still in its place.", "lake", name, "error", err)
			fail(w, http.StatusBadGateway, "stopped", "The lake is still in its place.")

			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(outcome.Answer)
	if asked.Erase != nil {
		k.again(name) // the engine may have in its memory what is not in the files any more
	}
}

// environment is never nil: the engines would get all of the one of this process.
func (s Settings) environment() []string { return append([]string{}, s.Environment...) }

// reader is the process that answers about one organization.
type reader struct {
	name    string
	started chan struct{} // closed when it answers, or err says why not
	err     error

	command   *exec.Cmd
	input     io.Closer
	gone      chan struct{} // closed when the process has ended
	client    *http.Client
	temporary string
	ended     sync.Once

	using int
	last  time.Time
}

const starting = 20 * time.Second

func (r *reader) start(s Settings, folder, disk string) error {
	var err error
	if r.temporary, err = os.MkdirTemp(s.Temporary, "lake-"); err != nil {
		return err
	}
	socket := filepath.Join(r.temporary, "s")
	r.client = over(socket)
	command := exec.Command(s.Program, "read", "-child", "-folder", folder, "-socket", socket, "-extensions", s.Extensions,
		"-temporary", r.temporary, "-disk", disk, "-memory", s.Memory, "-timeout", s.Timeout.String())
	command.Env = s.environment()
	command.Stderr = os.Stderr
	if r.input, err = command.StdinPipe(); err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	r.command, r.gone = command, make(chan struct{})
	go func() {
		command.Wait()
		close(r.gone)
	}()
	late := time.After(starting)
	for {
		if response, err := r.client.Get("http://engine/healthy"); err == nil {
			response.Body.Close()

			return nil
		}
		select {
		case <-r.gone:
			return fmt.Errorf("it ended: %s", command.ProcessState)
		case <-late:
			return errors.New("it did not answer")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func over(socket string) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}}
}

func (r *reader) ask(ctx context.Context, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://engine/query", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	return r.client.Do(request)
}

// end does not wait for the process. Nobody is using it.
func (r *reader) end() {
	r.ended.Do(func() {
		if r.command == nil {
			os.RemoveAll(r.temporary)

			return
		}
		r.input.Close()
		go func() {
			select {
			case <-r.gone:
			case <-time.After(5 * time.Second):
				r.command.Process.Kill()
				<-r.gone
			}
			os.RemoveAll(r.temporary)
		}()
	})
}
