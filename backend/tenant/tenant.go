// Package tenant is the only door to rows that belong to an organization. The
// organization comes from the context: without one, nothing here reads or writes.
package tenant

import (
	"context"
	"net/http"
	"reflect"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/log"
	"go.laravel.com/model"

	"app/api"
	"app/engine/locale"
	"app/engine/period"
	"app/input"
	"app/models"
)

type key struct{}

// WithMembership returns the context of a member working in an organization.
func WithMembership(ctx context.Context, membership *models.Membership) context.Context {
	if membership.External && membership.Role != models.Viewer {
		// Whatever was written down, people of the customers only read.
		reader := *membership
		reader.Role, membership = models.Viewer, &reader
	}
	if membership.Organization != nil {
		ctx = log.With(ctx, "organization", membership.Organization.ULID)
	}
	if membership.UserID != 0 {
		ctx = log.With(ctx, "user", membership.UserID)
	}

	return context.WithValue(ctx, key{}, membership)
}

// WithOrganization is for what works for an organization without being one of its members,
// as its directory. It has no role, so whatever asks for one refuses it.
func WithOrganization(ctx context.Context, organization *models.Organization) context.Context {
	return WithMembership(ctx, &models.Membership{OrganizationID: organization.ID, Organization: organization})
}

// Organization panics without an organization in the context. That is a route missing
// its middleware, or a job that did not say who it works for: going on would mix the
// data of two clients.
func Organization(ctx context.Context) *models.Organization {
	return membership(ctx).Organization
}

// Today is the day it is for the organization, which periods like "last-30-days" count from.
func Today(ctx context.Context) (period.Day, error) {
	zone, err := Organization(ctx).Clock()
	if err != nil {
		return period.Day{}, err
	}

	return period.Day{Time: period.Today(date.Now(ctx), zone), Week: Organization(ctx).Formats().Week()}, nil
}

// Reader writes numbers and dates for people of the organization who read a language.
func Reader(ctx context.Context, language string) locale.Locale {
	return locale.Of(language).With(Organization(ctx).Formats())
}

// Role is what the member may do in the current organization.
func Role(ctx context.Context) models.Role { return membership(ctx).Role }

// Can tells whether the member may do a part of the work of an administrator.
func Can(ctx context.Context, ability models.Ability) bool { return membership(ctx).Can(ability) }

// External tells whether the member is of a customer, and not of the organization.
func External(ctx context.Context) bool { return membership(ctx).External }

type customerKey struct{}

// WithCustomer leaves only one of the customers of the member, for a list. It only takes away.
func WithCustomer(ctx context.Context, customer int64) context.Context {
	return context.WithValue(ctx, customerKey{}, customer)
}

// Customer is the one of WithCustomer, or 0.
func Customer(ctx context.Context) int64 {
	customer, _ := ctx.Value(customerKey{}).(int64)

	return customer
}

type pageKey struct{}

// WithPage is for a session in the page of another system. Nobody writes SQL there, nor is shown
// any, nor changes who sees something, whatever they may do in the studio.
func WithPage(ctx context.Context) context.Context {
	return context.WithValue(ctx, pageKey{}, true)
}

// InPage tells whether the context is of WithPage.
func InPage(ctx context.Context) bool {
	is, _ := ctx.Value(pageKey{}).(bool)

	return is
}

type databaseKey struct{}

// WithDatabaseOf says which customer a connection is read for, where each one has its own
// database. It comes from who reads, and never from what they send.
func WithDatabaseOf(ctx context.Context, customer int64) context.Context {
	return context.WithValue(ctx, databaseKey{}, customer)
}

// DatabaseOf is the one of WithDatabaseOf, or 0.
func DatabaseOf(ctx context.Context) int64 {
	customer, _ := ctx.Value(databaseKey{}).(int64)

	return customer
}

// IsStaff tells whether a member of the organization is reading, and not a customer or a visitor.
func IsStaff(ctx context.Context) bool {
	m := membership(ctx)

	return m.UserID != 0 && !m.External
}

// UserID is who the member is.
func UserID(ctx context.Context) int64 { return membership(ctx).UserID }

// Monitors tells whether the member was allowed to follow how the organization is going.
func Monitors(ctx context.Context) bool { return membership(ctx).OperationalMonitoring }

// Author is who a change is written down to, or nil when a command makes it.
func Author(ctx context.Context) *int64 {
	if user := UserID(ctx); user != 0 {
		return &user
	}

	return nil
}

func membership(ctx context.Context) *models.Membership {
	membership, _ := ctx.Value(key{}).(*models.Membership)
	if membership == nil || membership.Organization == nil {
		panic("tenant: there is no organization in the context")
	}

	return membership
}

// Query reads the rows of the current organization that were not deleted.
func Query[M any](ctx context.Context) *model.Builder[M] {
	return present[M]().WhereEq("organization_id", Organization(ctx).ID)
}

// People are the members who are somebody, and not the account of a key.
func People(ctx context.Context) *model.Builder[models.Membership] {
	return Query[models.Membership](ctx).WhereNotIn("user_id", db.Table("users").WhereEq("service", true).Select("id"))
}

// Owner is who answers for something: the member who was sent, or nobody for null, or the one
// of before when nothing was sent.
func Owner(ctx context.Context, data input.Data, from *int64) (*int64, error) {
	if !data.Has("ownerUlid") {
		return from, nil
	}
	if InPage(ctx) {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "This is only changed in the studio.")
	}
	ulid := data.String("ownerUlid")
	if ulid == "" {
		return nil, nil
	}
	member, err := People(ctx).WhereNull("deactivated_at").WhereEq("external", false).
		WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id")).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The owner has to be a member of the organization.",
			map[string]string{"field": "ownerUlid"})
	}

	return &member.UserID, err
}

// WithTrash is Query with the rows that are in the trash too.
func WithTrash[M any](ctx context.Context) *model.Builder[M] {
	return model.Query[M]().WhereEq("organization_id", Organization(ctx).ID)
}

// Unscoped reads the rows of every organization. The reason is for whoever reviews
// the call: why this one cannot leak.
func Unscoped[M any](reason string) *model.Builder[M] { return present[M]() }

// UnscopedWithTrash is Unscoped with the rows that are in the trash too.
func UnscopedWithTrash[M any](reason string) *model.Builder[M] { return model.Query[M]() }

func present[M any]() *model.Builder[M] {
	query := model.Query[M]()
	if _, softDeletes := reflect.TypeFor[M]().FieldByName("DeletedAt"); softDeletes {
		query = query.WhereNull("deleted_at")
	}

	return query
}

// SameMoment is the updated_at of what nobody changed, like the hour of a copy. The moment that the
// row has would not do: an update leaves out what is the same, and says that it was changed now.
var SameMoment = db.Raw("updated_at")

// Lock makes changes that would not be right together wait for each other, until the
// transaction ends. It is for the ones that look at many rows of the organization.
func Lock(ctx context.Context) error {
	return Hold(ctx, "organizations", Organization(ctx).ID)
}

// Hold keeps others from changing a row until the transaction ends. What only points at it is
// stored meanwhile: with LockForUpdate, whoever changed a card and then keeps its version
// would wait for the holder of the organization, who may be waiting for the card.
func Hold(ctx context.Context, table string, id int64) error {
	query := "SELECT id FROM " + table + " WHERE id = ?"
	if db.From(ctx).Dialect() == db.Postgres {
		query += " FOR NO KEY UPDATE"
	}
	_, err := db.SelectOne[struct{ ID int64 }](ctx, query, id)

	return err
}

// Create stores row in the current organization, whatever it said before.
func Create[M any, P interface {
	*M
	SetOrganization(id int64)
}](ctx context.Context, row P) error {
	row.SetOrganization(Organization(ctx).ID)

	return model.Create(ctx, (*M)(row))
}
