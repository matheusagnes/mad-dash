package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/tenant"
)

// AllowAnyAddress is the way back in when the network of the office changed and nobody can
// enter to correct the list. It needs the console of the server.
type AllowAnyAddress struct{ organization string }

func (*AllowAnyAddress) Name() string { return "mad-dash:allow-any-address" }
func (*AllowAnyAddress) Description() string {
	return "Let an organization open from any network again"
}

func (a *AllowAnyAddress) Flags(flags *flag.FlagSet) {
	flags.StringVar(&a.organization, "org", "", "The `slug` of the organization, when there are many")
}

func (a *AllowAnyAddress) Run(ctx context.Context, c *console.Console) error {
	ctx, err := within(ctx, c, a.organization)
	if err != nil {
		return err
	}
	organization := tenant.Organization(ctx)
	for _, network := range organization.Networks() {
		c.Line(network)
	}
	if err := model.Update(ctx, organization, db.Values{"allowed_ips": nil}); err != nil {
		return err
	}
	c.Successf("%s opens from any network now.", organization.Slug)

	return nil
}
