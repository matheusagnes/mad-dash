package directory

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/saml"
	"app/services"
	"app/tenant"
)

var (
	errRefused = errors.New("the account of this address cannot sign in here")
	errNoRole  = errors.New("none of the groups of this person gives access")
	// ErrUnknown is about somebody new, where nobody is added by signing in.
	ErrUnknown = errors.New("this address is not of a member, and signing in does not add anybody")
)

// IsRefusal tells a person who may not enter from something that broke.
func IsRefusal(err error) bool {
	for _, known := range []error{errRefused, errNoRole, ErrUnknown, ErrElsewhere, ErrNotManaged, ErrLastOwner} {
		if errors.Is(err, known) {
			return true
		}
	}

	return false
}

// Provider is who vouches for a person.
type Provider struct {
	Source models.Source
	// Adds puts somebody new in the organization.
	Adds bool
	// Role is what the groups give. Empty is no access.
	Role func(groups []string) models.Role
}

// decides tells whether the provider answers for the role of a member. Groups that SCIM sent
// also count in the map of SAML, and in no other.
func (p Provider) decides(m *models.Membership) bool {
	return m.ProvisionSource == p.Source || p.Source == models.SAML && m.ProvisionSource != models.Local
}

// Manages tells whether a directory put somebody in any organization. Their company decides
// how they sign in then, and a way in of their own would go around it.
func Manages(ctx context.Context, user int64) (bool, error) {
	return tenant.Unscoped[models.Membership]("tells whether any directory answers for the person").
		WhereEq("user_id", user).WhereNe("provision_source", models.Local).WhereNull("deactivated_at").Exists(ctx)
}

// PersonOf reads who an assertion is about.
func PersonOf(said *saml.Assertion, attributes models.AttributeMap) Person {
	person := Person{Email: said.Email(attributes.Email), Name: said.Name(attributes.Name)}
	if id := said.NameID; id != "" && len([]rune(id)) <= 255 {
		person.ExternalID = &id
	}

	return person
}

// SignIn finds the member that the provider of the organization vouched for, or adds one
// when it is asked to. Somebody whose access was taken away does not get it back by
// signing in, unless it was the directory that took it and now has them again.
func SignIn(ctx context.Context, provider Provider, person Person, groups []string) (*models.User, error) {
	members, err := Members(ctx).
		WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", strings.ToLower(person.Email)).Select("id")).
		Limit(2).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		if !provider.Adds {
			return nil, ErrUnknown
		}
		role := provider.Role(groups)
		if role == "" {
			return nil, errNoRole
		}
		if person.Name == "" {
			person.Name, _, _ = strings.Cut(person.Email, "@")
		}
		added, err := Add(ctx, person, role, provider.Source)
		if err != nil {
			return nil, err
		}

		return added.User, nil
	}

	m := &members[0]
	if len(members) > 1 || m.User.DemoExpiresAt != nil {
		return nil, errRefused
	}
	if m.DeactivatedAt != nil && m.AwaitsDirectory && m.ProvisionSource == provider.Source && provider.Role(groups) != "" {
		if err := Reactivate(ctx, m); err != nil {
			return nil, err
		}
	}
	if m.DeactivatedAt != nil || m.User.DeactivatedAt != nil {
		return nil, errRefused
	}
	if m.ProvisionSource == provider.Source {
		person.Name = cmp.Or(person.Name, m.User.Name)
		if err := Describe(ctx, m, person); err != nil {
			return nil, err
		}
	}
	if !provider.decides(m) || m.Role == models.Owner {
		return m.User, nil
	}
	if len(groups) == 0 && provider.Source == models.SAML {
		known, err := GroupsOf(ctx, []int64{m.UserID})
		if err != nil {
			return nil, err
		}
		for _, group := range known[m.UserID] {
			groups = append(groups, group.DisplayName)
		}
	}
	role := provider.Role(groups)
	if role == "" {
		return nil, errNoRole
	}
	if role != m.Role {
		return m.User, ranked(ctx, m, role)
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

// Farewell is where somebody who left here goes to leave their provider too, or "". Their
// session here ended already, so what goes wrong is only told to the log.
func Farewell(ctx context.Context, session *models.AccessToken) string {
	if session == nil || session.Provider == nil {
		return ""
	}
	connection, err := tenant.Unscoped[models.SsoConnection]("it is the one that the session began with").
		WhereEq("ulid", session.Provider.V.Connection).First(ctx)
	if db.IsNotFound(err) {
		return ""
	}
	var to string
	if err == nil {
		to, err = connection.Farewell(ctx, services.From(ctx).Settings.URL, session.Provider.V.Subject, date.Now(ctx))
	}
	if err != nil {
		slog.WarnContext(ctx, "The provider was not told that somebody left.", "error", err)
	}

	return to
}
