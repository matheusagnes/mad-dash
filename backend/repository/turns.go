package repository

import (
	"context"
	"sync"
)

// atOnce keeps a few large repositories from filling the disk and the memory. Each organization
// has only one of the places, so that a slow server keeps nobody else waiting.
var atOnce = &turns{all: make(chan struct{}, 6), of: map[int64]chan struct{}{}}

type turns struct {
	all  chan struct{}
	lock sync.Mutex
	of   map[int64]chan struct{}
}

// take waits for the turn of an organization, and gives what ends it.
func (t *turns) take(ctx context.Context, organization int64) (end func(), err error) {
	t.lock.Lock()
	own := t.of[organization]
	if own == nil {
		own = make(chan struct{}, 1)
		t.of[organization] = own
	}
	t.lock.Unlock()

	// Its own first: who waits for it holds no place that somebody else could use.
	select {
	case own <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case t.all <- struct{}{}:
	case <-ctx.Done():
		<-own

		return nil, ctx.Err()
	}

	return func() { <-t.all; <-own }, nil
}
