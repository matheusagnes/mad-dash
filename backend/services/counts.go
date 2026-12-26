package services

import "sync"

// KeyDay is what the requests of a key are counted by.
type KeyDay struct {
	Organization, Key int64
	Day, Scope        string
	Command           string // of the command line client, or empty
}

type KeyCounts struct{ Requests, Refused, Failed int64 }

// Tally keeps the requests of the keys of the API until they are written. One row for each
// would have every request of a busy key waiting for the same line of the database.
type Tally struct {
	lock    sync.Mutex
	pending map[KeyDay]KeyCounts
}

func (t *Tally) Add(at KeyDay, more KeyCounts) {
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.pending == nil {
		t.pending = map[KeyDay]KeyCounts{}
	}
	sum := t.pending[at]
	sum.Requests += more.Requests
	sum.Refused += more.Refused
	sum.Failed += more.Failed
	t.pending[at] = sum
}

// Take gives what is waiting, and begins again.
func (t *Tally) Take() map[KeyDay]KeyCounts {
	t.lock.Lock()
	defer t.lock.Unlock()
	taken := t.pending
	t.pending = nil

	return taken
}
