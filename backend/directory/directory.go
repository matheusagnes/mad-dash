// Package directory is what an identity provider may do to the people of the current
// organization. SCIM and SAML only change members through it.
//
// An account is one for the whole installation, and a directory answers for one
// organization. So it only decides about accounts that nobody else uses: it cannot adopt
// a person of another organization, nor rename one.
package directory

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/attributes"
	"app/audit"
	"app/models"
	"app/passkeys"
	"app/tenant"
	"app/tokens"
)

var (
	// ErrElsewhere is about an address whose account was made by somebody else. Whoever
	// made it may know its password, so it cannot come in without being invited.
	ErrElsewhere = errors.New("this address already has an account here: invite the person instead")
	ErrLastOwner = errors.New("an organization cannot lose its last owner")
	// ErrNotManaged is about an account somebody else answers for.
	ErrNotManaged = errors.New("the address of this account is not decided by this directory")
)

// Person is what a directory says about somebody.
type Person struct {
	Email      string
	Name       string
	ExternalID *string
}

// Change runs fn alone: two requests of a directory that ran together could each remove
// an owner, and leave none.
func Change[T any](ctx context.Context, fn func(ctx context.Context) (T, error)) (T, error) {
	return db.TransactionValueWithAttempts(ctx, 3, func(ctx context.Context) (T, error) {
		if err := tenant.Lock(ctx); err != nil {
			var none T

			return none, err
		}

		return fn(ctx)
	})
}

// Members reads everybody the organization has, including who lost the access. The people of its
// customers are not of its directory, and signing in at its provider does not make them members.
func Members(ctx context.Context) *model.Builder[models.Membership] {
	return tenant.People(ctx).WhereEq("external", false).With("user")
}

// Add puts somebody new in the organization.
func Add(ctx context.Context, person Person, role models.Role, source models.Source) (*models.Membership, error) {
	return add(ctx, person, role, source, false)
}

func add(ctx context.Context, person Person, role models.Role, source models.Source, external bool) (*models.Membership, error) {
	user, err := adopt(ctx, person)
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	membership := &models.Membership{
		UserID: user.ID, Role: role, External: external, JoinedAt: &now, ProvisionSource: source, ExternalID: person.ExternalID, User: user,
	}

	if err := tenant.Create(ctx, membership); err != nil {
		return nil, err
	}

	return membership, audit.Record(ctx, models.MemberAdded, audit.OfUser(user), audit.Details{"role": role, "by": source})
}

// adopt creates an account, or takes the one that is in no organization. Nobody can sign
// in to it with a password.
func adopt(ctx context.Context, person Person) (*models.User, error) {
	existing, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(person.Email)).
		OrderBy("id").LockForUpdate().Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, user := range existing {
		used, err := tenant.Unscoped[models.Membership]("only tells whether the account is used by anybody").
			WhereEq("user_id", user.ID).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if used || user.DemoExpiresAt != nil {
			return nil, ErrElsewhere
		}
	}

	organization := tenant.Organization(ctx).ID
	user := models.User{Name: person.Name, Email: person.Email, Locale: "en", CurrentOrganizationID: &organization}
	if locale := tenant.Organization(ctx).Locale(); locale != nil {
		user.Locale = *locale
	}
	if len(existing) == 0 {
		err := model.Create(ctx, &user)
		if db.IsUniqueViolation(err) {
			err = ErrElsewhere
		}

		return &user, err
	}
	if err := tokens.RevokeAll(ctx, existing[0].ID); err != nil {
		return nil, err
	}
	if err := passkeys.Forget(ctx, existing[0].ID); err != nil {
		return nil, err
	}

	return &existing[0], model.Update(ctx, &existing[0], db.Values{
		"name": user.Name, "email": user.Email, "password": user.Password,
		"current_organization_id": organization, "deactivated_at": nil,
	})
}

// Describe updates what the directory says about a member. The name of an account it does
// not answer for stays as it is, and a new address for one is an error.
func Describe(ctx context.Context, m *models.Membership, person Person) error {
	if !same(m.ExternalID, person.ExternalID) {
		if err := model.Update(ctx, m, db.Values{"external_id": person.ExternalID}); err != nil {
			return err
		}
	}
	renamed := !strings.EqualFold(m.User.Email, person.Email)
	if !renamed && m.User.Name == person.Name {
		return nil
	}
	if managed, err := answersFor(ctx, m); err != nil || !managed {
		if err == nil && renamed {
			err = ErrNotManaged
		}

		return err
	}
	changes := db.Values{"name": person.Name}
	if renamed {
		taken, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(person.Email)).WhereNe("id", m.UserID).Exists(ctx)
		if err != nil {
			return err
		}
		if taken {
			return ErrElsewhere
		}
		changes["email"] = person.Email
	}

	err := model.Update(ctx, m.User, changes)
	if db.IsUniqueViolation(err) {
		err = ErrElsewhere
	}

	return err
}

// answersFor is true for a person the directory brought, while they are nowhere else.
func answersFor(ctx context.Context, m *models.Membership) (bool, error) {
	if m.ProvisionSource == models.Local {
		return false, nil
	}
	elsewhere, err := tenant.Unscoped[models.Membership]("only tells whether another organization has the person").
		WhereEq("user_id", m.UserID).WhereNe("organization_id", m.OrganizationID).Exists(ctx)

	return !elsewhere, err
}

// Deactivate takes away the access of a member and leaves what they made, which belongs to
// the organization.
func Deactivate(ctx context.Context, m *models.Membership) error {
	if m.DeactivatedAt != nil {
		return nil
	}
	if m.Role == models.Owner {
		another, err := tenant.Query[models.Membership](ctx).
			WhereEq("role", models.Owner).WhereNull("deactivated_at").WhereNe("user_id", m.UserID).Exists(ctx)
		if err != nil {
			return err
		}
		if !another {
			return ErrLastOwner
		}
	}

	now := date.Now(ctx)
	if err := audit.Record(ctx, models.MemberRemoved, audit.OfUser(m.User), audit.Details{"by": m.ProvisionSource}); err != nil {
		return err
	}
	err := model.Update(ctx, m, db.Values{
		"deactivated_at": now, "awaits_directory": false, "operational_monitoring": false, "monitoring_granted_at": nil, "monitoring_granted_by": nil,
	})
	if err != nil {
		return err
	}
	// Whoever comes back does not get the old permissions back.
	for _, table := range []string{"access_group_members", "access_grants", "data_source_row_grants"} {
		if _, err := db.Table(table).WhereEq("organization_id", m.OrganizationID).WhereEq("user_id", m.UserID).Delete(ctx); err != nil {
			return err
		}
	}

	if err := attributes.Set(ctx, m.UserID, models.Local, nil); err != nil {
		return err
	}

	// Their sessions stop working in this organization on the next request. The ones they
	// have in other organizations are not for this directory to end.
	sessions, err := tokens.In(ctx, m.UserID)
	if err != nil {
		return err
	}
	if err := tokens.EndIn(ctx, m.UserID, sessions); err != nil {
		return err
	}
	elsewhere, err := tenant.Unscoped[models.Membership]("only tells whether the person still works somewhere").
		WhereEq("user_id", m.UserID).WhereNull("deactivated_at").Exists(ctx)
	if err != nil || elsewhere {
		return err
	}
	if err := tokens.RevokeAll(ctx, m.UserID); err != nil {
		return err
	}

	return model.Update(ctx, m.User, db.Values{"deactivated_at": now})
}

// Reactivate gives the membership back. The person signs in again.
func Reactivate(ctx context.Context, m *models.Membership) error {
	if m.DeactivatedAt == nil {
		return nil
	}
	if err := model.Update(ctx, m, db.Values{"deactivated_at": nil, "awaits_directory": false}); err != nil {
		return err
	}
	if err := audit.Record(ctx, models.MemberAdded, audit.OfUser(m.User), audit.Details{"role": m.Role, "by": m.ProvisionSource}); err != nil {
		return err
	}

	return model.Update(ctx, m.User, db.Values{"deactivated_at": nil})
}

// ranked gives a member another role.
func ranked(ctx context.Context, m *models.Membership, role models.Role) error {
	details := audit.Details{"from": m.Role, "role": role, "by": m.ProvisionSource}

	return audit.Change(ctx, models.MemberRole, audit.OfUser(m.User), details, func(ctx context.Context) error {
		return model.Update(ctx, m, db.Values{"role": role})
	})
}

func same(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// Connection is how the organization trusts its provider, or an empty one.
func Connection(ctx context.Context) (models.SsoConnection, error) {
	connection, err := tenant.Query[models.SsoConnection](ctx).First(ctx)
	if db.IsNotFound(err) {
		err = nil
	}

	return connection, err
}

// GroupsOf reads the groups of the directory each person is in.
func GroupsOf(ctx context.Context, users []int64) (map[int64][]models.ScimGroup, error) {
	members, err := model.Query[models.ScimGroupMember]().WhereIn("user_id", users).
		WhereIn("scim_group_id", db.Table("scim_groups").WhereEq("organization_id", tenant.Organization(ctx).ID).Select("id")).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(members))
	for i, member := range members {
		ids[i] = member.ScimGroupID
	}
	found, err := tenant.Query[models.ScimGroup](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	groups := map[int64]models.ScimGroup{}
	for _, group := range found {
		groups[group.ID] = group
	}

	of := map[int64][]models.ScimGroup{}
	for _, member := range members {
		of[member.UserID] = append(of[member.UserID], groups[member.ScimGroupID])
	}
	for _, list := range of {
		slices.SortFunc(list, func(a, b models.ScimGroup) int { return cmp.Compare(a.DisplayName, b.DisplayName) })
	}

	return of, nil
}

// ApplyRoles gives each person the role of their groups. It never touches an owner, who is
// the one that can fix a wrong map, nor who was put here by hand.
func ApplyRoles(ctx context.Context, users []int64) error {
	if len(users) == 0 {
		return nil
	}
	connection, err := Connection(ctx)
	if err != nil {
		return err
	}
	groups, err := GroupsOf(ctx, users)
	if err != nil {
		return err
	}
	members, err := tenant.Query[models.Membership](ctx).WhereIn("user_id", users).
		WhereNe("provision_source", models.Local).WhereNe("role", models.Owner).With("user").Get(ctx)
	if err != nil {
		return err
	}
	for i := range members {
		var names []string
		for _, group := range groups[members[i].UserID] {
			names = append(names, group.DisplayName)
		}
		if role := connection.Role(names); role != members[i].Role {
			if err := ranked(ctx, &members[i], role); err != nil {
				return err
			}
		}
	}

	return nil
}
