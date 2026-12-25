package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"
	"go.laravel.com/schedule"

	"app/deliveries"
)

// Schedule is what the server does by itself. A schedule says the hour, so a quarter of an
// hour is often enough, and one that was missed is caught up.
func Schedule(_ context.Context, s *schedule.Schedule) {
	s.Command((&CheckAlerts{}).Name()).EveryFifteenMinutes().OnOneRunner()
	s.Command((&SendSubscriptions{}).Name()).EveryFifteenMinutes().OnOneRunner()
	s.Command((&PruneDemos{}).Name()).EveryFiveMinutes().OnOneRunner()
}

// CheckAlerts puts in the queue the alerts of every organization that are not resting.
type CheckAlerts struct{ dry bool }

func (*CheckAlerts) Name() string        { return "mad-dash:check-alerts" }
func (*CheckAlerts) Description() string { return "Look at the numbers that people want to be told of" }

func (a *CheckAlerts) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&a.dry, "dry-run", false, "Only list the alerts that would be looked at")
}

func (a *CheckAlerts) Run(ctx context.Context, c *console.Console) error {
	if !a.dry {
		count, err := deliveries.QueueAlerts(ctx)
		c.Successf("Queued %d alert evaluation(s).", count)

		return err
	}
	due, err := deliveries.DueAlerts(ctx)
	if err != nil {
		return err
	}
	for _, alert := range due {
		c.Linef("check: %s (%s %s %v)", alert.ULID, alert.MetricPath, alert.Operator, alert.Threshold)
	}
	c.Successf("%d alert(s) ready to evaluate.", len(due))

	return nil
}

// SendSubscriptions puts in the queue the subscriptions of every organization whose hour
// has come.
type SendSubscriptions struct{ dry bool }

func (*SendSubscriptions) Name() string { return "mad-dash:send-subscriptions" }
func (*SendSubscriptions) Description() string {
	return "Send the dashboards that people subscribed to"
}

func (s *SendSubscriptions) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.dry, "dry-run", false, "Only list the subscriptions that would be sent")
}

func (s *SendSubscriptions) Run(ctx context.Context, c *console.Console) error {
	if !s.dry {
		count, err := deliveries.QueueSubscriptions(ctx)
		c.Successf("Queued %d subscription digest(s).", count)

		return err
	}
	due, err := deliveries.DueSubscriptions(ctx)
	if err != nil {
		return err
	}
	for _, one := range due {
		c.Linef("due: %s (%s %dh %s)", one.ULID, one.ScheduleKind, one.Hour, one.Timezone)
	}
	c.Successf("%d subscription(s) due.", len(due))

	return nil
}
