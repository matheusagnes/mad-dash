package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/directory"
	"app/services"
)

// CheckDirectory takes the access of who is not in the LDAP directory any more.
type CheckDirectory struct{ all bool }

func (*CheckDirectory) Name() string { return "mad-dash:check-directory" }
func (*CheckDirectory) Description() string {
	return "Take the access of who is not in the LDAP directory any more"
}

func (d *CheckDirectory) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&d.all, "all", false, "Go on even when many people would lose the access at once")
}

func (d *CheckDirectory) Run(ctx context.Context, c *console.Console) error {
	client := services.From(ctx).LDAP
	if !client.Enabled() {
		c.Line("There is no LDAP directory in the settings.")

		return nil
	}
	ctx, err := within(ctx, c, client.Organization())
	if err != nil {
		return err
	}
	review, err := directory.ReviewLDAP(ctx, client, d.all)
	if review.Held {
		c.Errorf("%d of %d people would lose the access, so nothing was changed. If they really left, use --all.", review.Lost, review.All)
	} else if err == nil {
		c.Successf("%d people lost the access and %d have it back.", review.Lost, review.Back)
	}

	return err
}
