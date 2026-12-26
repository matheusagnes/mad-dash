package members

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/factors"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// ShowFactor says whether a member has a second factor, and whether it may be reset here.
func ShowFactor(r *web.Request) *web.Response {
	member, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	factor, err := factors.Of(r, member.UserID)
	if err != nil {
		return web.Fail(err)
	}
	mine, err := factors.Applies(r, member.User, member.OrganizationID)
	if err != nil {
		return web.Fail(err)
	}
	shown := struct {
		On    bool    `json:"on"`
		Mine  bool    `json:"mine"` // false when who vouches for the member answers for it
		Since *string `json:"since"`
		Kept  *string `json:"kept"` // why it may not be reset, or nil
	}{On: factor != nil, Mine: mine}
	if factor != nil {
		shown.Since = api.Time(factor.ConfirmedAt)
		if shown.Kept, err = kept(r, member); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(shown)
}

// ResetFactor lets a member who lost their phone sign in with only the password.
func ResetFactor(r *web.Request) *web.Response {
	member, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	reason, err := kept(r, member)
	if err != nil {
		return web.Fail(err)
	}
	if reason != nil {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This second factor cannot be reset here.",
			map[string]string{"reason": *reason}))
	}
	by, here := r.User[models.User](), tenant.Organization(r).ID
	gone, err := db.TransactionValue(r, func(ctx context.Context) (bool, error) {
		gone, err := factors.Remove(ctx, member.UserID)
		if !gone || err != nil {
			return false, err
		}

		err = model.Create(ctx, &models.SignIn{
			UserID: &member.UserID, ByID: &by.ID, OnlyIn: &here, Method: models.ByAdministrator, Outcome: models.FactorReset,
		})
		if err != nil {
			return false, err
		}

		return true, audit.Record(ctx, models.FactorWasReset, audit.OfUser(member.User), nil)
	})
	if err != nil {
		return web.Fail(err)
	}
	if !gone {
		return web.Fail(api.NotFound())
	}
	if settings := services.From(r).Settings; settings.SendsEmail {
		from, err := appearance.DoorstepMail(r)
		if err == nil {
			err = mails.SecondFactor(r, from, member.User, models.FactorReset, settings.StudioURL)
		}
		if err != nil {
			return web.Fail(err)
		}
	}

	return web.NoContent()
}

// kept is why the second factor of a member is not for this administrator to reset.
func kept(r *web.Request, member models.Membership) (*string, error) {
	switch {
	case member.UserID == r.User[models.User]().ID:
		// Their own asks for the password and a code.
		return new("yourself"), nil
	case member.Role == models.Owner && tenant.Role(r) != models.Owner:
		return new("owner"), nil
	}
	// It also protects the other organizations of the person, which did not ask for this.
	elsewhere, err := tenant.Unscoped[models.Membership]("only tells whether the person also works somewhere else").
		WhereEq("user_id", member.UserID).WhereNe("organization_id", member.OrganizationID).WhereNull("deactivated_at").Exists(r)
	if elsewhere {
		return new("elsewhere"), err
	}

	return nil, err
}
