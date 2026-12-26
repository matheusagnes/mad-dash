package lakes

import (
	"testing"
	"time"
)

func SayFarewellIn(t *testing.T, wait time.Duration) {
	before := farewell
	farewell = wait
	t.Cleanup(func() { farewell = before })
}
