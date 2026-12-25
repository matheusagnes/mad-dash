package directory

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/saml"
	"app/tenant"
)

var errRefused = errors.New("the account of this address cannot sign in here")

// PersonOf reads who an assertion is about.
func PersonOf(said *saml.Assertion, attributes models.AttributeMap) Person {
	person := Person{Email: said.Email(attributes.Email), Name: said.Name(attributes.Name)}
	if id := said.NameID; id != "" && len([]rune(id)) <= 255 {
		person.ExternalID = &id
	}

	return person
}

// SignIn finds the member that the provider of the organization vouched for, or adds one
// when the connection says so. Somebody whose access was taken away does not get it back by
// signing in.
func SignIn(ctx context.Context, connection *models.SsoConnection, person Person, groups []string) (*models.User, error) {
	members, err := Members(ctx).
		WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", strings.ToLower(person.Email)).Select("id")).
		Limit(2).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		if !connection.JITProvisioning {
			return nil, errors.New("this address is not of a member, and signing in does not add anybody")
		}
		if person.Name == "" {
			person.Name, _, _ = strings.Cut(person.Email, "@")
		}
		added, err := Add(ctx, person, connection.Role(groups), models.SAML)
		if err != nil {
			return nil, err
		}

		return added.User, nil
	}

	m := &members[0]
	if len(members) > 1 || m.DeactivatedAt != nil || m.User.DeactivatedAt != nil || m.User.DemoExpiresAt != nil {
		return nil, errRefused
	}
	if m.ProvisionSource == models.SAML {
		person.Name = cmp.Or(person.Name, m.User.Name)
		if err := Describe(ctx, m, person); err != nil {
			return nil, err
		}
	}
	if m.ProvisionSource == models.Local || m.Role == models.Owner {
		return m.User, nil
	}
	if len(groups) == 0 {
		known, err := GroupsOf(ctx, []int64{m.UserID})
		if err != nil {
			return nil, err
		}
		for _, group := range known[m.UserID] {
			groups = append(groups, group.DisplayName)
		}
	}
	if role := connection.Role(groups); role != m.Role {
		return m.User, model.Update(ctx, m, db.Values{"role": role})
	}

	return m.User, nil
}

// ApplyMap gives everybody that is in a group of the directory the role it means now. The
// groups that only come when somebody signs in are applied then.
func ApplyMap(ctx context.Context) error {
	members, err := model.Query[models.ScimGroupMember]().
		WhereIn("scim_group_id", db.Table("scim_groups").WhereEq("organization_id", tenant.Organization(ctx).ID).Select("id")).
		Get(ctx)
	if err != nil {
		return err
	}
	users := make([]int64, len(members))
	for i, member := range members {
		users[i] = member.UserID
	}
	slices.Sort(users)

	return ApplyRoles(ctx, slices.Compact(users))
}
