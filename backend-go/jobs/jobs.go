// Package jobs lists what runs in the queue. Each job is beside the code that sends it there.
package jobs

import (
	"app/boards"
	"app/deliveries"
	"app/metrics"
)

var All = []any{deliveries.CheckAlert{}, deliveries.SendSubscription{}, boards.WarmDashboard{}, metrics.Beat{}}
