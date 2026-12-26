package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/comments"
	"app/deliveries"
	"app/webhooks"
)

// CheckAlerts puts in the queue the alerts of every organization that are due.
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

// MarkGoals puts in the queue the goals of every organization that write how they ended.
type MarkGoals struct{}

func (*MarkGoals) Name() string        { return "mad-dash:mark-goals" }
func (*MarkGoals) Description() string { return "Write in the timelines how the goals ended" }

func (*MarkGoals) Run(ctx context.Context, c *console.Console) error {
	count, err := deliveries.QueueGoals(ctx)
	c.Successf("Queued %d goal(s).", count)

	return err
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

// SendOutlets puts in the queue the widgets whose rows are due at other services.
type SendOutlets struct{ dry bool }

func (*SendOutlets) Name() string { return "mad-dash:send-outlets" }
func (*SendOutlets) Description() string {
	return "Send the rows of widgets to spreadsheets and BigQuery"
}

func (s *SendOutlets) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.dry, "dry-run", false, "Only list the outlets that would be sent")
}

func (s *SendOutlets) Run(ctx context.Context, c *console.Console) error {
	if !s.dry {
		count, err := deliveries.QueueOutlets(ctx)
		c.Successf("Queued %d outlet(s).", count)

		return err
	}
	due, err := deliveries.DueOutlets(ctx)
	if err != nil {
		return err
	}
	for _, one := range due {
		c.Linef("due: %s (%s %dh %s)", one.ULID, one.ScheduleKind, one.Hour, one.Timezone)
	}
	c.Successf("%d outlet(s) due.", len(due))

	return nil
}

// SendWebhooks tries again the events that did not arrive.
type SendWebhooks struct{}

func (*SendWebhooks) Name() string        { return "mad-dash:send-webhooks" }
func (*SendWebhooks) Description() string { return "Try again the events that webhooks did not get" }

func (*SendWebhooks) Run(ctx context.Context, c *console.Console) error {
	count, err := webhooks.Again(ctx)
	c.Successf("Queued %d event(s).", count)

	return err
}

// TellComments sends the comments that waited for the pause between two emails.
type TellComments struct{}

func (*TellComments) Name() string        { return "mad-dash:tell-comments" }
func (*TellComments) Description() string { return "Tell people of the comments that waited" }

func (*TellComments) Run(ctx context.Context, c *console.Console) error {
	count, err := comments.Again(ctx)
	c.Successf("Queued %d email(s).", count)

	return err
}
