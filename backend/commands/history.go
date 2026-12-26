package commands

import (
	"context"
	"flag"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/factors"
	"app/history"
	"app/oauth"
	"app/passwords"
	"app/services"
	"app/tokens"
)

// PruneQueryRuns forgets the old queries.
type PruneQueryRuns struct{ prune }

func (*PruneQueryRuns) Name() string        { return "mad-dash:prune-query-runs" }
func (*PruneQueryRuns) Description() string { return "Forget the queries that ran long ago" }

func (p *PruneQueryRuns) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_QUERY_RUN_RETENTION_DAYS") }

func (p *PruneQueryRuns) Run(ctx context.Context, c *console.Console) error {
	return p.run(ctx, c, services.From(ctx).Settings.HistoryAge, history.Queries)
}

// PruneUsage forgets what people looked at long ago.
type PruneUsage struct{ prune }

func (*PruneUsage) Name() string        { return "mad-dash:prune-usage" }
func (*PruneUsage) Description() string { return "Forget what people looked at long ago" }

func (p *PruneUsage) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_USAGE_RETENTION_DAYS") }

func (p *PruneUsage) Run(ctx context.Context, c *console.Console) error {
	return p.run(ctx, c, services.From(ctx).Settings.Usage.Age, history.Usage, history.CacheDays, history.KeyDays)
}

// PruneWebhooks forgets the events that were sent long ago, and how each message of WhatsApp went.
type PruneWebhooks struct{ prune }

func (*PruneWebhooks) Name() string { return "mad-dash:prune-webhooks" }
func (*PruneWebhooks) Description() string {
	return "Forget the events sent to webhooks, and how the messages of WhatsApp went, long ago"
}

func (p *PruneWebhooks) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_WEBHOOK_RETENTION_DAYS") }

func (p *PruneWebhooks) Run(ctx context.Context, c *console.Console) error {
	return p.run(ctx, c, services.From(ctx).Settings.WebhooksAge, history.Webhooks, history.WhatsApp)
}

// PruneTasks forgets how the background tasks went.
type PruneTasks struct{ prune }

func (*PruneTasks) Name() string        { return "mad-dash:prune-tasks" }
func (*PruneTasks) Description() string { return "Forget how the background tasks went long ago" }

func (p *PruneTasks) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_TASK_RETENTION_DAYS") }

func (p *PruneTasks) Run(ctx context.Context, c *console.Console) error {
	return p.run(ctx, c, services.From(ctx).Settings.TasksAge, history.Tasks, history.Commands)
}

// PruneAgentCalls forgets what the agents asked for long ago, and the connections that
// are over.
type PruneAgentCalls struct{ prune }

func (*PruneAgentCalls) Name() string        { return "mad-dash:prune-agent-calls" }
func (*PruneAgentCalls) Description() string { return "Forget what the agents asked for long ago" }

func (p *PruneAgentCalls) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_MCP_LOG_RETENTION_DAYS") }

func (p *PruneAgentCalls) Run(ctx context.Context, c *console.Console) error {
	if err := p.run(ctx, c, services.From(ctx).Settings.CallsAge, history.Calls); err != nil || p.dry {
		return err
	}

	return oauth.Prune(ctx)
}

// PruneAudit forgets the oldest lines of the audit trail. Nothing else takes one away.
type PruneAudit struct{ prune }

func (*PruneAudit) Name() string        { return "mad-dash:prune-audit" }
func (*PruneAudit) Description() string { return "Forget the oldest lines of the audit trail" }

func (p *PruneAudit) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_AUDIT_RETENTION_DAYS") }

func (p *PruneAudit) Run(ctx context.Context, c *console.Console) error {
	return p.run(ctx, c, services.From(ctx).Settings.AuditAge, history.Audit, history.Written)
}

// PruneSignIns forgets who signed in long ago, and the sessions and links that are over.
type PruneSignIns struct{ prune }

func (*PruneSignIns) Name() string { return "mad-dash:prune-sign-ins" }
func (*PruneSignIns) Description() string {
	return "Forget old sign-ins, and the sessions that are over"
}

func (p *PruneSignIns) Flags(flags *flag.FlagSet) { p.flags(flags, "MD_SIGN_IN_RETENTION_DAYS") }

func (p *PruneSignIns) Run(ctx context.Context, c *console.Console) error {
	if err := p.run(ctx, c, services.From(ctx).Settings.SignInAge, history.SignIns); err != nil || p.dry {
		return err
	}
	if err := factors.PruneUnfinished(ctx); err != nil {
		return err
	}
	if err := passwords.PruneLinks(ctx); err != nil {
		return err
	}

	return tokens.Prune(ctx)
}

// prune is what the commands that forget have in common.
type prune struct {
	days int
	dry  bool
}

func (p *prune) flags(flags *flag.FlagSet, setting string) {
	flags.IntVar(&p.days, "days", 0, "How many `days` are kept, instead of "+setting)
	flags.BoolVar(&p.dry, "dry-run", false, "Only say how many rows there are")
}

func (p *prune) run(ctx context.Context, c *console.Console, keep time.Duration, records ...history.Record) error {
	if p.days != 0 {
		keep = time.Duration(p.days) * 24 * time.Hour
	}
	if keep < 24*time.Hour {
		c.Error("At least one day is kept.")

		return misused
	}
	total := 0
	for _, record := range records {
		count, err := record.Prune(ctx, date.Now(ctx).Add(-keep), p.dry)
		total += count
		if err != nil {
			return err
		}
	}
	if p.dry {
		c.Infof("%d would be forgotten.", total)
	} else {
		c.Infof("%d were forgotten.", total)
	}

	return nil
}
