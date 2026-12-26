package sources

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestTheSameQuestionIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var f flights
		var asked, cached atomic.Int32
		ready := make(chan struct{})
		question := func(context.Context) (*Answer, error) {
			asked.Add(1)
			<-ready

			return &Answer{Rows: [][]any{{int64(1)}}}, nil
		}
		var all sync.WaitGroup
		for range 5 {
			all.Go(func() {
				answer, err := f.ask(t.Context(), "same", question)
				if err != nil || len(answer.Rows) != 1 {
					t.Error(answer, err)

					return
				}
				if answer.Cached {
					cached.Add(1)
				}
			})
		}
		synctest.Wait()
		close(ready)
		all.Wait()
		if asked.Load() != 1 || cached.Load() != 4 {
			t.Errorf("asked %d times, %d did not wait for a query of their own", asked.Load(), cached.Load())
		}
		if _, err := f.ask(t.Context(), "same", question); err != nil || asked.Load() != 2 {
			t.Errorf("asked %d times after the answer: %v", asked.Load(), err)
		}
	})
}

func TestAQuestionStopsWhenEverybodyLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var f flights
		stopped := make(chan struct{})
		question := func(ctx context.Context) (*Answer, error) {
			<-ctx.Done()
			close(stopped)

			return nil, ctx.Err()
		}
		first, leave := context.WithCancel(t.Context())
		second, leaveToo := context.WithCancel(t.Context())
		for _, ctx := range []context.Context{first, second} {
			go func() {
				if _, err := f.ask(ctx, "slow", question); !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
			}()
			synctest.Wait()
		}
		leave()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("somebody was still waiting")
		default:
		}
		leaveToo()
		<-stopped
		synctest.Wait()
		if len(f.open) != 0 {
			t.Error("the question is still open")
		}
	})
}

func TestAPanicInAQuestionIsAnError(t *testing.T) {
	var f flights
	_, err := f.ask(t.Context(), "broken", func(context.Context) (*Answer, error) { panic("oops") })
	if err == nil || !strings.Contains(err.Error(), "oops") {
		t.Error(err)
	}
}
