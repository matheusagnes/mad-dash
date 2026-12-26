package commands

import (
	"context"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/services"
	"app/setup"
)

// Setup makes the organizations of a file, with their people, connections and content.
type Setup struct{}

func (*Setup) Name() string { return "mad-dash:setup" }
func (*Setup) Description() string {
	return "Make the organizations of a setup file that do not exist yet"
}
func (*Setup) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "FILE", Description: "The file, or else the one in MD_SETUP_FILE"}}
}

func (*Setup) Run(ctx context.Context, c *console.Console) error {
	path := services.From(ctx).Settings.SetupFile
	if len(c.Args) > 0 {
		path = c.Args[0]
	}
	if path == "" {
		c.Error("Say which file, or set MD_SETUP_FILE.")

		return misused
	}
	made, err := setup.Run(ctx, path, os.LookupEnv)
	for _, one := range made {
		if one.Existed {
			c.Linef("%s already exists, and was left as it is.", one.Slug)
		} else {
			c.Successf("Made %s: %d people, %d connections, %d things from files.", one.Slug, one.People, one.Connections, one.Content)
		}
	}

	return err
}
