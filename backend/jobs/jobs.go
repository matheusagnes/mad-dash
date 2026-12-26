// Package jobs lists what runs in the queue. Each job is beside the code that sends it there.
package jobs

import (
	"app/adchanges"
	"app/boards"
	"app/comments"
	"app/connectors"
	"app/datatests"
	"app/deliveries"
	"app/exports"
	"app/lakes"
	"app/metrics"
	"app/outside"
	"app/passwords"
	"app/posting"
	"app/schemas"
	"app/slack"
	"app/studies"
	"app/transforms"
	"app/webhooks"
)

var All = []any{
	deliveries.CheckAlert{}, deliveries.SendSubscription{}, boards.WarmDashboard{}, exports.Write{}, studies.Work{},
	schemas.Sync{}, metrics.Beat{}, passwords.SendLink{}, webhooks.Deliver{}, outside.TellClosed{}, comments.Tell{}, slack.Answer{}, posting.Publish{},
	adchanges.Apply{}, datatests.Check{},
	deliveries.SendOutlet{}, deliveries.MarkGoal{},
}

// Workflows are what goes on for hours, in many short jobs.
var Workflows = []any{connectors.Sync{}, lakes.Copy{}, lakes.EraseOne{}, transforms.Make{}}
