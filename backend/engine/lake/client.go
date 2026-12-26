package lake

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Client asks the engine, which is another program because DuckDB is not written in Go. The
// shapes of what it takes and gives are in ../../lake/engine.
type Client struct {
	// Root is the folder that both of them have, with one for each organization.
	Root string
	http *http.Client
}

// Dial does not connect: the engine may start after this.
func Dial(root, socket string) *Client {
	return &Client{Root: root, http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
		MaxIdleConns: 16, IdleConnTimeout: time.Minute,
	}}}
}

// MayWrite tells whether this server can leave files for the engine. It cannot when they do not
// run as the same user, or do not have the same folder.
func (c *Client) MayWrite() bool {
	file, err := os.CreateTemp(c.Root, ".try-")
	if err != nil {
		return false
	}
	file.Close()

	return os.Remove(file.Name()) == nil
}

// Arrivals is the folder for the files of a delivery.
func (c *Client) Arrivals(lake, run string) string {
	return filepath.Join(c.Root, lake, "arrivals", run)
}

// Discard deletes the files of a run.
func (c *Client) Discard(lake, run string) error { return os.RemoveAll(c.Arrivals(lake, run)) }

// Runs are the ones that have files.
func (c *Client) Runs(lake string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(c.Root, lake, "arrivals"))
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}

	return names, ignoreMissing(err)
}

// Lakes are the folders of the organizations.
func (c *Client) Lakes() ([]string, error) {
	entries, err := os.ReadDir(c.Root)
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}

	return names, ignoreMissing(err)
}

// What a delivery does with the rows that are already there.
const (
	ModeReplace = "replace"
	ModeAppend  = "append"
	ModeUpdate  = "update"
	ModeWindow  = "window" // the ones of a period
	ModeKeep    = "keep"   // the rows are the keys that still exist
	ModeBack    = "back"   // there are no rows: the table is again as another delivery left it
)

type Delivery struct {
	Run     string   `json:"run"`
	Table   string   `json:"table"`
	Mode    string   `json:"mode"`
	Columns []Field  `json:"columns"`
	Files   []string `json:"files"`
	Key     []string `json:"key"`
	Newest  string   `json:"newest,omitzero"`
	Strict  bool     `json:"strict,omitzero"` // the key was chosen, and has to be proved
	Period  *Period  `json:"period,omitzero"`
	Checks  []Check  `json:"checks"`
	// Of is whose rows these are, by column, in a table that has the ones of others too.
	Of map[string]string `json:"of,omitzero"`
	// Missing is for ModeKeep: the run that gets the keys that the lake does not have.
	Missing string `json:"missing,omitzero"`
	Version string `json:"version,omitzero"` // for ModeBack: the run of the other delivery
	Anyway  bool   `json:"anyway"`
}

// Period has the rows with From <= Column < To. A row outside of it refuses the delivery.
type Period struct {
	Column string `json:"column"`
	From   string `json:"from"`
	To     string `json:"to"`
}

type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Open is what it says of a person, when it is there as it is.
	Open Personal `json:"open,omitzero"`
	// From is the column of the database that its rows came from, and As how they were copied. It is
	// empty when nobody knows, or when some of the rows came from another one.
	From string    `json:"from,omitzero"`
	As   Treatment `json:"as,omitzero"`
}

// Check is something that has to be true after a delivery.
type Check struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // unique, filled, rows or drop
	Columns []string `json:"columns"`
	Limit   int64    `json:"limit"`
	Holds   bool     `json:"holds"`
}

type Checked struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Found int64  `json:"found"`
}

type Receipt struct {
	Published bool      `json:"published"`
	Repeated  bool      `json:"repeated"`
	Rows      int64     `json:"rows"`
	Arrived   int64     `json:"arrived"`
	Older     int64     `json:"older"`
	Removed   int64     `json:"removed"`
	Missing   int64     `json:"missing"`
	Bytes     int64     `json:"bytes"`
	Checks    []Checked `json:"checks"`
}

// Tidying is how many nanoseconds things are kept.
type Tidying struct {
	Versions int64 `json:"versions"`
	Grace    int64 `json:"grace"`
	// Arrivals is how long the files of a run wait for somebody. Without it they stay.
	Arrivals int64 `json:"arrivals,omitzero"`
	// Tables are the ones that stay. Without it all of them do.
	Tables *[]string `json:"tables,omitzero"`
}

type order struct {
	Deliver *Delivery `json:"deliver,omitzero"`
	Tidy    *Tidying  `json:"tidy,omitzero"`
	Drop    string    `json:"drop,omitzero"`
	Clear   bool      `json:"clear,omitzero"`
	Look    *Erasure  `json:"look,omitzero"`
	Erase   *Erasure  `json:"erase,omitzero"`
	Move    string    `json:"move,omitzero"`
	Lost    bool      `json:"lost,omitzero"`
	Empty   bool      `json:"empty,omitzero"`
}

// Erasure is about a person: the rows that have one of the signs.
type Erasure struct {
	Signs []Sign `json:"signs"`
	Grace int64  `json:"grace,omitzero"` // in nanoseconds, for the queries that are reading
}

type Sign struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Value  string `json:"value"`
}

// Erased has how many rows each sign has, or had, in their order.
type Erased struct {
	Rows []int64 `json:"rows"`
	// Mentions are the texts that have a value inside of them. Only Look tells them.
	Mentions []struct {
		Table  string `json:"table"`
		Column string `json:"column"`
		Rows   int64  `json:"rows"`
	} `json:"mentions"`
	// Left are the rows that each table has after Erase.
	Left map[string]int64 `json:"left"`
}

// Failure is what the engine did not do, and why.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *Failure) Error() string { return "lake: " + f.Code + ": " + f.Message }

// The codes of a Failure that say something to a person.
const (
	Off      = "off"     // the engine did not answer
	Changed  = "changed" // the columns do not fit in the published table
	Refused  = "refused"
	Repeated = "repeated" // the key is not of one row
	Memory   = "memory"
	Stopped  = "stopped"
	Busy     = "busy"
	Empty    = "empty"
	Left     = "left"  // something of a person who was erased is still there
	Gone     = "gone"  // the version of a ModeBack
	Lost     = "lost"  // a file of the table is gone, and only all of its rows make it again
	Store    = "store" // where the files are did not answer, when they are not on the disk
)

// Passing tells whether trying later may work.
func (f *Failure) Passing() bool {
	return f.Code == Off || f.Code == Stopped || f.Code == Busy || f.Code == Store
}

func (c *Client) Deliver(ctx context.Context, lake string, delivery *Delivery) (*Receipt, error) {
	receipt := new(Receipt)

	return receipt, c.ask(ctx, lake, order{Deliver: delivery}, receipt)
}

// Tidy makes room.
func (c *Client) Tidy(ctx context.Context, lake string, keep Tidying) error {
	return c.ask(ctx, lake, order{Tidy: &keep}, nil)
}

// Clear drops every table.
func (c *Client) Clear(ctx context.Context, lake string) error {
	return c.ask(ctx, lake, order{Clear: true}, nil)
}

// Look tells where a person is.
func (c *Client) Look(ctx context.Context, lake string, signs []Sign) (*Erased, error) {
	found := new(Erased)

	return found, c.ask(ctx, lake, order{Look: &Erasure{Signs: signs}}, found)
}

// Erase only ends well when nothing of the person is left, in any version.
func (c *Client) Erase(ctx context.Context, lake string, erasure Erasure) (*Erased, error) {
	found := new(Erased)

	return found, c.ask(ctx, lake, order{Erase: &erasure}, found)
}

func (c *Client) Drop(ctx context.Context, lake, table string) error {
	return c.ask(ctx, lake, order{Drop: table}, nil)
}

// Missing gives the tables that lost files. Nobody reads them until all of their rows come again.
func (c *Client) Missing(ctx context.Context, lake string) ([]string, error) {
	var tables []string

	return tables, c.ask(ctx, lake, order{Lost: true}, &tables)
}

// Where Move puts the files of the tables. The store is one that the engine was told of.
const (
	ToDisk  = "disk"
	ToStore = "store"
)

// Moved is what went to the other place, without the versions from before.
type Moved struct {
	Moved  bool  `json:"moved"` // or it was there already
	Tables int   `json:"tables"`
	Rows   int64 `json:"rows"`
}

// Move copies the tables, compares them, and only then reads them from there. The next Tidy deletes
// the files of the place of before.
func (c *Client) Move(ctx context.Context, lake, to string) (*Moved, error) {
	done := new(Moved)

	return done, c.ask(ctx, lake, order{Move: to}, done)
}

// Room is what the engine has for large queries to write on the disk, in megabytes.
type Room struct {
	Limit  int64 `json:"limit"`
	Free   int64 `json:"free"`
	Enough bool  `json:"enough"`
}

// Healthy fails when the engine does not answer.
func (c *Client) Healthy(ctx context.Context) (*Room, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://lake/healthy", nil)
	if err != nil {
		return nil, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, &Failure{Off, err.Error()}
	}
	defer response.Body.Close()
	var health struct {
		Temporary *Room `json:"temporary"`
	}
	if err := json.UnmarshalRead(response.Body, &health); err != nil || response.StatusCode != http.StatusOK {
		return nil, &Failure{Off, fmt.Sprintf("it answered %d", response.StatusCode)}
	}

	return health.Temporary, nil
}

const maxAnswer = 1 << 20

func (c *Client) ask(ctx context.Context, lake string, what order, into any) error {
	body, err := json.Marshal(what)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://lake/lakes/"+lake+"/order", bytes.NewReader(body))
	if err != nil {
		return err
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return &Failure{Off, err.Error()}
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return &Failure{Stopped, err.Error()}
	}
	if response.StatusCode != http.StatusOK {
		failure := new(Failure)
		if json.Unmarshal(answer, failure) != nil || failure.Code == "" {
			return fmt.Errorf("lake: the engine answered %d", response.StatusCode)
		}

		return failure
	}
	if into == nil || jsontext.Value(answer).Kind() == 'n' {
		return nil
	}

	return json.Unmarshal(answer, into)
}

// Size is how many bytes an organization has in the lake, with what is on the way.
func (c *Client) Size(lake string) (int64, error) {
	var total int64
	err := filepath.WalkDir(filepath.Join(c.Root, lake), func(_ string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return ignoreMissing(err)
		}
		info, err := entry.Info()
		if err != nil {
			return ignoreMissing(err)
		}
		total += info.Size()

		return nil
	})
	if err != nil {
		return 0, err
	}
	there, err := c.stored(lake)

	return total + there, err
}

// stored is how many bytes the engine says that are not on the disk.
func (c *Client) stored(lake string) (int64, error) {
	text, err := os.ReadFile(filepath.Join(c.Root, lake, "stored"))
	if err != nil {
		return 0, ignoreMissing(err)
	}

	return strconv.ParseInt(string(text), 10, 64)
}

// ignoreMissing is for files that went away while they were being counted.
func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	return err
}

// Delete takes away everything of an organization.
func (c *Client) Delete(ctx context.Context, lake string) error {
	folder := filepath.Join(c.Root, lake)
	// Without the catalog nobody would know of the files that are somewhere else.
	if _, err := os.Stat(filepath.Join(folder, "stored")); err == nil {
		if err := c.ask(ctx, lake, order{Empty: true}, nil); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return os.RemoveAll(folder)
}
