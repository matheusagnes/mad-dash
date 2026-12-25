package sources

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
)

// flights are the queries that are running, by the key of their answer.
type flights struct {
	mu   sync.Mutex
	open map[string]*flight
}

type flight struct {
	landed  chan struct{} // closed when there is an answer
	waiting int
	stop    context.CancelFunc
	answer  *Answer
	err     error
}

// ask runs the question, or waits for the one that is running. The query stops when nobody
// waits for it any more, and not when the first one who asked leaves.
func (f *flights) ask(ctx context.Context, key string, question func(ctx context.Context) (*Answer, error)) (*Answer, error) {
	f.mu.Lock()
	flying, joined := f.open[key]
	if !joined {
		running, stop := context.WithCancel(context.WithoutCancel(ctx))
		flying = &flight{landed: make(chan struct{}), stop: stop}
		if f.open == nil {
			f.open = map[string]*flight{}
		}
		f.open[key] = flying
		go f.run(running, key, flying, question)
	}
	flying.waiting++
	f.mu.Unlock()

	select {
	case <-flying.landed:
	case <-ctx.Done():
		f.leave(key, flying)

		return nil, ctx.Err()
	}
	if !joined || flying.err != nil {
		return flying.answer, flying.err
	}
	shared := *flying.answer
	shared.Cached = true // it cost no query

	return &shared, nil
}

func (f *flights) run(ctx context.Context, key string, flying *flight, question func(ctx context.Context) (*Answer, error)) {
	defer close(flying.landed)
	defer func() {
		// Out of a request, nobody else would stop a panic from ending the server.
		if problem := recover(); problem != nil {
			flying.err = fmt.Errorf("sources: panic: %v\n%s", problem, debug.Stack())
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.close(key, flying)
	}()
	flying.answer, flying.err = question(ctx)
}

func (f *flights) leave(key string, flying *flight) {
	f.mu.Lock()
	defer f.mu.Unlock()
	flying.waiting--
	if flying.waiting == 0 {
		f.close(key, flying)
	}
}

// close lets the next one who asks begin again.
func (f *flights) close(key string, flying *flight) {
	flying.stop()
	if f.open[key] == flying {
		delete(f.open, key)
	}
}
