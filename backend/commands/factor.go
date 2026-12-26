package commands

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/factors"
	"app/models"
)

// ResetFactor is the way back in for an owner who lost the phone and the recovery codes. It
// needs the console of the server.
type ResetFactor struct{}

func (*ResetFactor) Name() string { return "mad-dash:reset-second-factor" }
func (*ResetFactor) Description() string {
	return "Let a person who lost their phone sign in with only the password"
}
func (*ResetFactor) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "EMAIL", Description: "The address of the account", Required: true}}
}

func (*ResetFactor) Run(ctx context.Context, c *console.Console) error {
	user, err := person(ctx, c, c.Args[0])
	if err != nil {
		return err
	}
	gone, err := factors.Remove(ctx, user.ID)
	if err != nil {
		return err
	}
	if !gone {
		c.Warn("This account has no second factor.")

		return nil
	}
	if err := model.Create(ctx, &models.SignIn{UserID: &user.ID, Method: models.ByServer, Outcome: models.FactorReset}); err != nil {
		return err
	}
	c.Successf("%s signs in with only the password now.", user.Email)

	return nil
}
