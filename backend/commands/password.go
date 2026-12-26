package commands

import (
	"context"
	"errors"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/passwords"
)

// SetPassword is the way back in when a password is lost or an identity provider stops
// working. It needs the console of the server.
type SetPassword struct{}

func (*SetPassword) Name() string        { return "mad-dash:password" }
func (*SetPassword) Description() string { return "Give a person a new password" }
func (*SetPassword) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "EMAIL", Description: "The address of the account", Required: true}}
}

func (*SetPassword) Run(ctx context.Context, c *console.Console) error {
	user, err := person(ctx, c, c.Args[0])
	if err != nil {
		return err
	}
	password, err := c.Secret(ctx, "New password", console.Validate(func(answer string) error {
		if problem := passwords.Problem(ctx, answer); problem != "" {
			return errors.New(problem)
		}

		return nil
	}))
	if err != nil {
		return err
	}

	// Whoever runs the server answers for the address, so a provider that confirms it later
	// has no reason to take this password away.
	now := date.Now(ctx)
	user.EmailVerifiedAt = &now
	if err := passwords.Set(ctx, user, password, 0); err != nil {
		return err
	}
	if user.DeactivatedAt != nil {
		c.Warn("This account is deactivated, and still cannot sign in.")
	}
	c.Successf("%s has a new password, and has to sign in again everywhere.", user.Email)

	return nil
}

// person finds an account by its address.
func person(ctx context.Context, c *console.Console, email string) (*models.User, error) {
	found, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(email)).WhereEq("service", false).Limit(2).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(found) != 1 {
		c.Errorf("%d accounts have the address %q.", len(found), email)

		return nil, misused
	}

	return &found[0], nil
}
