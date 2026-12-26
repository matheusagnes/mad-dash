package invitations

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
	"app/input"
	"app/models"
	"app/passwords"
	"app/signins"
	"app/tenant"
)

// Show says what a link is for, before its reader signs up or in.
func Show(r *web.Request) *web.Response {
	found, err := byToken(r)
	if err != nil {
		return web.Fail(err)
	}
	user, err := owner(r, &found)
	if err != nil {
		return web.Fail(err)
	}
	member := false
	if user != nil {
		if member, err = belongs(r, &found, user); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(struct {
		OrganizationName string      `json:"organizationName"`
		Email            string      `json:"email"`
		Role             models.Role `json:"role"`
		Expired          bool        `json:"expired"`
		AlreadyMember    bool        `json:"alreadyMember"`
		HasAccount       bool        `json:"hasAccount"`
	}{found.To(found.Organization), found.Email, found.Role, !found.Open(r), member, user != nil})
}

type joined struct {
	Token        string                     `json:"token,omitzero"`
	TokenType    string                     `json:"tokenType,omitzero"`
	User         *models.User               `json:"user"`
	Organization models.OrganizationSummary `json:"organization"`
	Role         models.Role                `json:"role"`
}

// Accept takes whoever is signed in into the organization, or creates their account.
func Accept(r *web.Request) *web.Response {
	found, err := byToken(r)
	if err != nil {
		return web.Fail(err)
	}
	if !found.Open(r) {
		return web.Fail(invalid())
	}
	user := r.User[models.User]()
	if user == nil {
		return signUp(r, &found)
	}

	if !found.For(user.Email) {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.InvitationEmailMismatch,
			"This invitation was issued to a different email address.", map[string]string{"email": found.Email}))
	}
	if err := Join(r, &found, user); err != nil {
		return web.Fail(err)
	}

	place, err := entered(r, &found, user)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(joined{User: user, Organization: place, Role: found.Role})
}

func signUp(r *web.Request, found *models.OrganizationInvitation) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:255"),
		input.F("password", passwords.Rules(r)...),
		input.F("locale", "sometimes|string|max:8"),
	)
	if err != nil {
		return web.Fail(err)
	}
	existing, err := owner(r, found)
	if err != nil {
		return web.Fail(err)
	}
	if existing != nil {
		return web.Fail(refused("This email already has an account.", "already_registered"))
	}

	result, err := db.TransactionValue(r, func(ctx context.Context) (joined, error) {
		user := models.User{Name: data.String("name"), Email: found.Email, Locale: "en"}
		if locale := data.StringOrNil("locale"); locale != nil {
			user.Locale = *locale
		}
		if err := user.SetPassword(ctx, data.String("password")); err != nil {
			return joined{}, err
		}
		if err := model.Create(ctx, &user); err != nil {
			return joined{}, err
		}
		if err := Join(ctx, found, &user); err != nil {
			return joined{}, err
		}
		place, err := entered(ctx, found, &user)
		if err != nil {
			return joined{}, err
		}
		token, err := signins.Start(r.WithContext(ctx), &user, models.ByPassword, nil)

		return joined{token, "Bearer", &user, place, found.Role}, err
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(result)
}

// entered is what they are told about the organization that they are in now.
func entered(ctx context.Context, found *models.OrganizationInvitation, user *models.User) (models.OrganizationSummary, error) {
	member, err := tenant.Unscoped[models.Membership]("limited to the organization of the link").
		WhereEq("organization_id", found.OrganizationID).WhereEq("user_id", user.ID).With("organization").First(ctx)
	if err != nil {
		return models.OrganizationSummary{}, err
	}
	place, _, err := customers.Door(ctx, &member)

	return place, err
}

// Pending is the last invitation an address can still accept, or nil.
func Pending(ctx context.Context, email string) (*models.OrganizationInvitation, error) {
	found, err := tenant.Unscoped[models.OrganizationInvitation]("limited to who the address belongs to").
		WhereRaw("LOWER(email) = ?", lower(email)).
		WhereNull("accepted_at").
		Where("expires_at", ">", date.Now(ctx)).
		WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).
		WhereGroup(func(q *model.Builder[models.OrganizationInvitation]) *model.Builder[models.OrganizationInvitation] {
			return q.WhereNull("customer_id").OrWhereGroup(func(q *model.Builder[models.OrganizationInvitation]) *model.Builder[models.OrganizationInvitation] {
				return q.WhereIn("customer_id", db.Table("customers").WhereNull("archived_at").Select("id"))
			})
		}).
		With("organization", "customer").
		OrderByDesc("id").
		First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

// Join puts a person in the organization that invited them. It closes the invitation and
// every other one of the same address to the same organization: a second link could give
// back a role that was taken away. Who is already a member keeps the role they have.
func Join(ctx context.Context, found *models.OrganizationInvitation, user *models.User) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		member, err := belongs(ctx, found, user)
		if err != nil {
			return err
		}
		if !member {
			membership := &models.Membership{
				OrganizationID: found.OrganizationID, UserID: user.ID, Role: found.Role,
				InvitedAt: &found.CreatedAt, JoinedAt: &now, Organization: found.Organization, External: found.CustomerID != nil,
			}
			if err := model.Create(ctx, membership); err != nil {
				return err
			}
			details := audit.Details{"role": found.Role, "by": "invitation"}
			if found.CustomerID != nil {
				customer, err := tenant.Query[models.Customer](tenant.WithMembership(ctx, membership)).WhereEq("id", *found.CustomerID).First(ctx)
				if err != nil {
					return err
				}
				details["customer"] = customer.Name
			}
			err := audit.Record(tenant.WithMembership(ctx, membership), models.MemberAdded, audit.OfUser(user), details)
			if err != nil {
				return err
			}
		}
		if found.CustomerID != nil {
			err := customers.Admit(tenant.WithOrganization(ctx, found.Organization), *found.CustomerID, user)
			if err != nil {
				return err
			}
		}
		if err := model.Update(ctx, found, db.Values{"accepted_at": now}); err != nil {
			return err
		}
		others := tenant.Unscoped[models.OrganizationInvitation]("limited to the organization of the link").
			WhereEq("organization_id", found.OrganizationID).
			WhereRaw("LOWER(email) = ?", lower(found.Email)).
			Where("id", "<>", found.ID)
		if found.CustomerID != nil {
			// The ones of other customers still open what this one does not.
			others = others.WhereGroup(func(q *model.Builder[models.OrganizationInvitation]) *model.Builder[models.OrganizationInvitation] {
				return q.WhereNull("customer_id").OrWhereEq("customer_id", *found.CustomerID)
			})
		}
		_, err = others.Delete(ctx)
		if err != nil || user.CurrentOrganizationID != nil {
			return err
		}

		return model.Update(ctx, user, db.Values{"current_organization_id": found.OrganizationID})
	})
}

func byToken(r *web.Request) (models.OrganizationInvitation, error) {
	found, err := tenant.Unscoped[models.OrganizationInvitation]("the token is the credential, and its reader is in no organization yet").
		WhereEq("token", r.PathValue("token")).
		With("organization", "customer").
		First(r)
	if db.IsNotFound(err) || err == nil && (found.Organization == nil || found.Organization.DeletedAt != nil ||
		found.Customer != nil && found.Customer.ArchivedAt != nil) {
		err = invalid()
	}

	return found, err
}

// owner is the account with the address of the invitation, or nil.
func owner(ctx context.Context, found *models.OrganizationInvitation) (*models.User, error) {
	user, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", lower(found.Email)).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &user, err
}

func belongs(ctx context.Context, found *models.OrganizationInvitation, user *models.User) (bool, error) {
	return tenant.Unscoped[models.Membership]("limited to the organization of the link").
		WhereEq("organization_id", found.OrganizationID).
		WhereEq("user_id", user.ID).
		Exists(ctx)
}

func invalid() error {
	return api.Fail(http.StatusNotFound, api.InvitationInvalid, "This invitation link is no longer valid.")
}
