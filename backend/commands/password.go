package commands

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tokens"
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
	found, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(c.Args[0])).Limit(2).Get(ctx)
	if err != nil {
		return err
	}
	if len(found) != 1 {
		c.Errorf("%d accounts have the address %q.", len(found), c.Args[0])

		return misused
	}
	user := &found[0]
	password, err := c.Secret(ctx, "New password", console.Validate(func(answer string) error {
		if utf8.RuneCountInString(answer) < 8 {
			return errors.New("a password has at least 8 characters")
		}

		return nil
	}))
	if err != nil {
		return err
	}

	if err := user.SetPassword(ctx, password); err != nil {
		return err
	}
	// Whoever runs the server answers for the address, so a provider that confirms it later
	// has no reason to take this password away.
	now := date.Now(ctx)
	user.EmailVerifiedAt = &now
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tokens.RevokeAll(ctx, user.ID); err != nil {
			return err
		}

		return model.Save(ctx, user)
	})
	if err != nil {
		return err
	}
	if user.DeactivatedAt != nil {
		c.Warn("This account is deactivated, and still cannot sign in.")
	}
	c.Successf("%s has a new password, and has to sign in again everywhere.", user.Email)

	return nil
}
