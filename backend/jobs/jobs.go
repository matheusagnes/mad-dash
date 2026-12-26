// Package jobs lists what runs in the queue. Each job is beside the code that sends it there.
package jobs

import (
	"app/boards"
	"app/deliveries"
	"app/metrics"
	"app/passwords"
	"app/schemas"
)

var All = []any{deliveries.CheckAlert{}, deliveries.SendSubscription{}, boards.WarmDashboard{}, schemas.Sync{}, metrics.Beat{}, passwords.SendLink{}}
