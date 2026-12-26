package lake

import (
	"context"
	"time"
)

// Pace keeps a copy from asking for more rows than the database of a customer can spare.
type Pace struct {
	PerSecond int
	started   time.Time
	rows      int
}

// After waits as long as the rows that were read should have taken.
func (p *Pace) After(ctx context.Context, rows int) error {
	if p.PerSecond <= 0 {
		return ctx.Err()
	}
	if p.started.IsZero() {
		p.started = time.Now()
	}
	p.rows += rows
	due := p.started.Add(time.Duration(float64(p.rows) / float64(p.PerSecond) * float64(time.Second)))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(due)):
		return nil
	}
}
