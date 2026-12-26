package directory

import (
	"cmp"
	"context"
	"strings"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

// Vouch finds the member that the own system of the organization says somebody is, or adds one
// when it may. External is for the people of the customers, and nobody is of both.
//
// Whoever has the secret of that system decides who comes in, so it never opens an owner: an
// administrator, who may read it, would become one.
func Vouch(ctx context.Context, person Person, external, adds bool) (*models.User, error) {
	members, err := tenant.People(ctx).With("user").
		WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", strings.ToLower(person.Email)).Select("id")).
		Limit(2).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		if !adds {
			return nil, ErrUnknown
		}
		if person.Name == "" {
			person.Name, _, _ = strings.Cut(person.Email, "@")
		}
		added, err := add(ctx, person, models.Viewer, models.Host, external)
		if err != nil {
			return nil, err
		}

		return added.User, nil
	}
	m := &members[0]
	if len(members) > 1 || m.Role == models.Owner || m.External != external ||
		m.DeactivatedAt != nil || m.User.DeactivatedAt != nil || m.User.DemoExpiresAt != nil {
		return nil, errRefused
	}
	if m.ProvisionSource != models.Host {
		return m.User, nil
	}
	person.Name = cmp.Or(person.Name, m.User.Name)
	person.ExternalID = m.ExternalID

	return m.User, Describe(ctx, m, person)
}
