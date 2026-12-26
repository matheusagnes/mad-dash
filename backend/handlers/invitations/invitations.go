// Package invitations lets people into an organization by email.
package invitations

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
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
}

func shown(i *models.OrganizationInvitation) invitation {
	result := invitation{i.ULID, i.Email, i.Role, api.Time(&i.ExpiresAt), api.Time(i.AcceptedAt), nil, api.Time(&i.CreatedAt)}
	if i.Inviter != nil {
		result.InvitedBy = &i.Inviter.Name
	}

	return result
}

func Index(r *web.Request) *web.Response {
	open, err := pending(r).With("inviter").OrderByDesc("id").Get(r)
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

	inviter := r.User[models.User]()
	created := models.OrganizationInvitation{
		Email: email, Role: models.Role(data.String("role")), InvitedBy: &inviter.ID, ExpiresAt: deadline(r), Inviter: inviter,
	}
	err = audit.Change(r, models.MemberInvited, audit.Subject{Kind: audit.Member, Name: email}, audit.Details{"role": created.Role}, func(ctx context.Context) error {
		return tenant.Create(ctx, &created)
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := send(r, &created); err != nil {
		return web.Fail(err)
	}

	return api.Created(shown(&created))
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
	found, err := pending(r).With("inviter").WhereEq("ulid", r.PathValue("ulid")).First(r)
	if db.IsNotFound(err) {
		err = api.Fail(http.StatusNotFound, api.ResourceNotFound, "Invitation not found.")
	}

	return found, err
}

func deadline(r *web.Request) time.Time { return date.Now(r).AddDate(0, 0, models.InvitationDays) }

func send(r *web.Request, i *models.OrganizationInvitation) error {
	from, err := appearance.Mail(r, tenant.Organization(r))
	if err != nil {
		return err
	}

	return mail.To(mail.Addr(i.Email)).Queue(r, mails.OrganizationInvitation{
		Organization: tenant.Organization(r).Name,
		AcceptURL:    services.From(r).Settings.StudioURL + "/invitations/" + i.Token,
		Role:         i.Role,
		Inviter:      r.User[models.User]().Name,
		ExpiresAt:    i.ExpiresAt.UTC().Format("Mon, Jan 2, 2006 3:04 PM") + " UTC",
		Brand:        from,
	})
}

func lower(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func refused(message, reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{"email": {reason}})
}
