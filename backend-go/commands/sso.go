package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// DisableSSO turns SAML off when the settings cannot be reached. It never gives access to
// anybody: passwords always work.
type DisableSSO struct {
	organization string
	list         bool
}

func (*DisableSSO) Name() string        { return "mad-dash:sso-disable" }
func (*DisableSSO) Description() string { return "Turn off signing in with SAML" }

func (d *DisableSSO) Flags(flags *flag.FlagSet) {
	flags.StringVar(&d.organization, "org", "", "The `slug` of one organization, instead of all of them")
	flags.BoolVar(&d.list, "list", false, "Only show which ones are on")
}

func (d *DisableSSO) Run(ctx context.Context, c *console.Console) error {
	query := tenant.Unscoped[models.SsoConnection]("whoever runs commands in the server may see them all")
	if d.organization != "" {
		one, err := within(ctx, c, d.organization)
		if err != nil {
			return err
		}
		query = query.WhereEq("organization_id", tenant.Organization(one).ID)
	}
	connections, err := query.With("organization").OrderBy("organization_id").Get(ctx)
	if err != nil {
		return err
	}
	disabled := 0
	for i := range connections {
		connection := &connections[i]
		state := "off"
		if connection.Enabled {
			state = "on"
		}
		c.Line(connection.Organization.Slug + " " + state)
		if d.list || !connection.Enabled {
			continue
		}
		if err := model.Update(ctx, connection, db.Values{"enabled": false}); err != nil {
			return err
		}
		disabled++
	}
	if !d.list {
		c.Successf("Turned off %d connections. Passwords still work.", disabled)
	}

	return nil
}
