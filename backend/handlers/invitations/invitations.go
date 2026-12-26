// Package invitations lets people into an organization by email.
package invitations

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/customers"
	"app/input"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

type invitation struct {
	ULID       string      `json:"ulid"`
	Email      string      `json:"email"`
	Role       models.Role `json:"role"`
	ExpiresAt  *string     `json:"expiresAt"`
	AcceptedAt *string     `json:"acceptedAt"`
	InvitedBy  *string     `json:"invitedBy"`
	CreatedAt  *string     `json:"createdAt"`
	// Customer is whose person it is for.
	Customer *customers.Name `json:"customer,omitzero"`
}

func shown(i *models.OrganizationInvitation) invitation {
	result := invitation{i.ULID, i.Email, i.Role, api.Time(&i.ExpiresAt), api.Time(i.AcceptedAt), nil, api.Time(&i.CreatedAt), nil}
	if i.Customer != nil {
		result.Customer = &customers.Name{ULID: i.Customer.ULID, Name: i.Customer.Name}
	}
	if i.Inviter != nil {
		result.InvitedBy = &i.Inviter.Name
	}

	return result
}

func Index(r *web.Request) *web.Response {
	open, err := pending(r).With("inviter", "customer").OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	result := make([]invitation, len(open))
	for i := range open {
		result[i] = shown(&open[i])
	}

	return api.OK(result)
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("email", "required|email|max:255"),
		input.F("role", "required", input.In("admin", "editor", "viewer")),
	)
	if err != nil {
		return web.Fail(err)
	}
	email := lower(data.String("email"))

	member, err := tenant.Query[models.Membership](r).
		WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", email).Select("id")).
		Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if member {
		return web.Fail(refused("Already a member.", "already_member"))
	}
	invited, err := pending(r).WhereRaw("LOWER(email) = ?", email).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if invited {
		return web.Fail(refused("Already invited.", "already_invited"))
	}

	created, err := invite(r, email, models.Role(data.String("role")), nil)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(shown(created))
}

func invite(r *web.Request, email string, role models.Role, customer *models.Customer) (*models.OrganizationInvitation, error) {
	inviter := r.User[models.User]()
	created := &models.OrganizationInvitation{
		Email: email, Role: role, InvitedBy: &inviter.ID, ExpiresAt: deadline(r), Inviter: inviter, Customer: customer,
	}
	details := audit.Details{"role": role}
	if customer != nil {
		created.CustomerID, details["customer"] = &customer.ID, customer.Name
	}
	err := audit.Change(r, models.MemberInvited, audit.Subject{Kind: audit.Member, Name: email}, details, func(ctx context.Context) error {
		return tenant.Create(ctx, created)
	})
	if err != nil {
		return nil, err
	}

	return created, send(r, created)
}

// StorePerson lets somebody of a customer in. Whoever is already of another customer needs no
// invitation, and whoever works for the organization is never of one.
func StorePerson(r *web.Request) *web.Response {
	customer, err := tenant.Query[models.Customer](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("email", "required|email|max:255")); err != nil {
		return web.Fail(err)
	}
	if customer.ArchivedAt != nil {
		return web.Fail(refused("This customer is archived.", "archived"))
	}
	email := lower(data.String("email"))
	member, err := tenant.Query[models.Membership](r).With("user").
		WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", email).Select("id")).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err == nil && member.DeactivatedAt == nil && member.External {
		if err := customers.Admit(r, customer.ID, member.User); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	}
	if err == nil {
		return web.Fail(refused("This person is of the organization.", "staff"))
	}
	invited, err := pending(r).WhereRaw("LOWER(email) = ?", email).
		WhereGroup(func(q *model.Builder[models.OrganizationInvitation]) *model.Builder[models.OrganizationInvitation] {
			return q.WhereNull("customer_id").OrWhereEq("customer_id", customer.ID)
		}).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if invited {
		return web.Fail(refused("Already invited.", "already_invited"))
	}
	created, err := invite(r, email, models.Viewer, &customer)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(shown(created))
}

func Destroy(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.InviteCancelled, audit.Subject{Kind: audit.Member, Name: found.Email}, nil, func(ctx context.Context) error {
		return model.Delete(ctx, &found)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Resend sends the same link again and starts its days over.
func Resend(r *web.Request) *web.Response {
	found, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &found, db.Values{"expires_at": deadline(r)}); err != nil {
		return web.Fail(err)
	}
	if err := send(r, &found); err != nil {
		return web.Fail(err)
	}

	return api.OK(shown(&found))
}

func pending(r *web.Request) *model.Builder[models.OrganizationInvitation] {
	return tenant.Query[models.OrganizationInvitation](r).
		WhereNull("accepted_at").
		Where("expires_at", ">", date.Now(r))
}

func find(r *web.Request) (models.OrganizationInvitation, error) {
	found, err := pending(r).With("inviter", "customer").WhereEq("ulid", r.PathValue("ulid")).First(r)
	if db.IsNotFound(err) {
		err = api.Fail(http.StatusNotFound, api.ResourceNotFound, "Invitation not found.")
	}

	return found, err
}

func deadline(r *web.Request) time.Time { return date.Now(r).AddDate(0, 0, models.InvitationDays) }

func send(r *web.Request, i *models.OrganizationInvitation) error {
	organization, inviter := tenant.Organization(r), r.User[models.User]()
	from, err := appearance.Mail(r, organization, i.Customer)
	if err != nil {
		return err
	}
	language, err := languageFor(r, i, inviter)
	if err != nil {
		return err
	}
	zone, err := organization.Clock()
	if err != nil {
		return err
	}

	return mails.OrganizationInvitation{
		Organization: i.To(organization),
		AcceptURL:    services.From(r).Settings.StudioURL + "/invitations/" + i.Token,
		Role:         i.Role,
		Inviter:      inviter.Name,
		ExpiresAt:    tenant.Reader(r, language).Moment(i.ExpiresAt.In(zone)),
		Brand:        from,
	}.Send(r, i.Email, language)
}

// languageFor is the one that the reader chose, if they have an account already. Whoever has none
// is written to in the one of the organization, or else of who invites.
func languageFor(ctx context.Context, i *models.OrganizationInvitation, inviter *models.User) (string, error) {
	reader, err := owner(ctx, i)
	switch {
	case err != nil:
		return "", err
	case reader != nil:
		return reader.Locale, nil
	}
	if locale := tenant.Organization(ctx).Locale(); locale != nil {
		return *locale, nil
	}

	return inviter.Locale, nil
}

func lower(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func refused(message, reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{"email": {reason}})
}
