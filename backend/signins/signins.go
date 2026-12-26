// Package signins starts sessions, remembers who tried to, and slows down whoever guesses
// a password.
package signins

import (
	"context"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/audit"
	"app/models"
	"app/tenant"
	"app/tokens"
)

// Start opens a session for a person, and returns its token. OnlyIn is the one
// organization that whoever vouched for them answers for, or nil.
func Start(r *web.Request, user *models.User, method models.Method, onlyIn *int64) (string, error) {
	return Open(r, user, tokens.Session{Method: method, OnlyIn: onlyIn})
}

// StartSAML opens one that ends when the provider says so.
func StartSAML(r *web.Request, user *models.User, onlyIn int64, provider models.ProviderSession) (string, error) {
	return Open(r, user, tokens.Session{Method: models.BySAML, OnlyIn: &onlyIn, Provider: &provider})
}

// Open is Start for any session, also one that does not do all that the person may.
func Open(r *web.Request, user *models.User, session tokens.Session) (string, error) {
	if err := Record(r, &user.ID, session.Method, models.SignedIn, session.OnlyIn); err != nil {
		return "", err
	}
	if err := tell(r, user, session.Method, session.OnlyIn); err != nil {
		return "", err
	}
	session.IP, session.Device = r.IP(), tokens.Device(r)

	return tokens.Issue(r, user, session)
}

// tell adds the sign-in to the trail of every organization that it opens.
func tell(ctx context.Context, user *models.User, method models.Method, onlyIn *int64) error {
	memberships := tenant.Unscoped[models.Membership]("each organization is told about its own member").
		WhereEq("user_id", user.ID).WhereNull("deactivated_at").With("organization")
	if onlyIn != nil {
		memberships = memberships.WhereEq("organization_id", *onlyIn)
	}
	found, err := memberships.Get(ctx)
	if err != nil {
		return err
	}
	for i := range found {
		if found[i].Organization == nil {
			continue
		}
		inside := tenant.WithMembership(ctx, &found[i])
		if err := audit.Record(inside, models.SignedInAction, audit.OfOrganization(inside), audit.Details{"method": method}); err != nil {
			return err
		}
	}

	return nil
}

// Record writes down an attempt. One at an address that nobody has is written too, without
// a user: otherwise the time of the answer would tell which addresses have an account.
func Record(r *web.Request, user *int64, method models.Method, outcome models.Outcome, onlyIn *int64) error {
	attempt := models.SignIn{UserID: user, OnlyIn: onlyIn, Method: method, Outcome: outcome}
	if ip := r.IP(); ip != "" {
		attempt.IPAddress = &ip
	}
	if device := tokens.Device(r); device != "" {
		attempt.Device = &device
	}

	return model.Create(r, &attempt)
}

// Mine are the attempts that a person may see from the session they are in.
func Mine(user *models.User) *model.Builder[models.SignIn] {
	query := model.Query[models.SignIn]().WhereEq("user_id", user.ID).OrderByDesc("id")
	if user.OnlyIn != 0 {
		query = query.WhereEq("only_in", user.OnlyIn)
	}

	return query
}

// Here are the attempts of the members of the current organization, since each one is in
// it. What a provider of another organization vouched for is not told.
func Here(ctx context.Context) *model.Builder[models.SignIn] {
	here := tenant.Organization(ctx).ID

	return model.Query[models.SignIn]().
		WhereRaw(`EXISTS (SELECT 1 FROM organization_user m WHERE m.organization_id = ? AND m.user_id = sign_ins.user_id AND m.created_at <= sign_ins.created_at)`, here).
		WhereRaw("(only_in IS NULL OR only_in = ?)", here).
		OrderByDesc("id")
}
