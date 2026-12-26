package commands

import (
	"context"
	"encoding/csv"
	"flag"
	"strings"
	"time"

	"go.laravel.com/console"

	"app/models"
	"app/tenant"
)

// ListReferrals is for whoever pays the ones who brought others. Paying is not done here.
type ListReferrals struct{ from, to string }

func (*ListReferrals) Name() string { return "mad-dash:referrals" }
func (*ListReferrals) Description() string {
	return "List, as CSV, which organization brought which"
}

func (l *ListReferrals) Flags(flags *flag.FlagSet) {
	flags.StringVar(&l.from, "from", "", "The first day, like 2026-12-01")
	flags.StringVar(&l.to, "to", "", "The last day, like 2026-12-31")
}

func (l *ListReferrals) Run(ctx context.Context, c *console.Console) error {
	query := tenant.Unscoped[models.Referral]("whoever runs the installation asks for every one").With("organization", "brought").OrderBy("id")
	for _, limit := range []struct {
		text, comparison string
		days             int
	}{{l.from, ">=", 0}, {l.to, "<", 1}} {
		if limit.text == "" {
			continue
		}
		day, err := time.Parse(time.DateOnly, limit.text)
		if err != nil {
			c.Errorf("%q is not a day like 2026-12-31.", limit.text)

			return misused
		}
		query = query.Where("created_at", limit.comparison, day.AddDate(0, 0, limit.days))
	}
	found, err := query.Get(ctx)
	if err != nil {
		return err
	}
	var text strings.Builder
	out := csv.NewWriter(&text)
	lines := [][]string{{"day", "by", "by_name", "brought", "brought_name", "active"}}
	for _, one := range found {
		active := "yes"
		if one.Brought.DeletedAt != nil {
			active = "no"
		}
		lines = append(lines, []string{one.CreatedAt.UTC().Format(time.DateOnly), one.Organization.Slug, plain(one.Organization.Name), one.Brought.Slug, plain(one.Brought.Name), active})
	}
	if err := out.WriteAll(lines); err != nil {
		return err
	}
	c.Line(strings.TrimSpace(text.String()))

	return nil
}

// plain keeps a spreadsheet from running a name that somebody chose as a formula.
func plain(name string) string {
	if strings.ContainsAny(name[:min(1, len(name))], "=+-@\t\r") {
		return "'" + name
	}

	return name
}
