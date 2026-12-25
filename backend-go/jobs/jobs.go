// Package jobs lists what runs in the queue. Each job is beside the code that sends it there.
package jobs

import "app/deliveries"

var All = []any{deliveries.CheckAlert{}, deliveries.SendSubscription{}}
