// Package jobs lists what runs in the queue. Each job is beside the code that sends it there.
package jobs

import (
	"app/boards"
	"app/deliveries"
	"app/exports"
	"app/metrics"
	"app/passwords"
	"app/schemas"
	"app/webhooks"
)

var All = []any{
	deliveries.CheckAlert{}, deliveries.SendSubscription{}, boards.WarmDashboard{}, exports.Write{},
	schemas.Sync{}, metrics.Beat{}, passwords.SendLink{}, webhooks.Deliver{},
}
