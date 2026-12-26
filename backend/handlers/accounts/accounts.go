// Package accounts signs people up, in and out.
package accounts

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/customers"
	"app/directory"
	"app/input"
	"app/models"
	"app/passwords"
	"app/permissions"
	"app/referrals"
	"app/services"
	"app/signins"
	"app/tenant"
	"app/tokens"
)

type session struct {
	Token     string       `json:"token"`
	TokenType string       `json:"tokenType"`
	User      *models.User `json:"user"`
}

func Register(r *web.Request) *web.Response {
	if !services.From(r).Settings.RegistrationEnabled {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthRegistrationClosed,
			"New workspaces are disabled. Ask an administrator for an invitation."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:255"),
		input.F("email", "required|email|max:255", input.Unique("users", "email", nil, nil)),
		input.F("password", passwords.Rules(r)...),
		input.F("organizationName", "required|string|max:255"),
		input.F("locale", "sometimes|string|max:8"),
		input.F("referral", "sometimes|nullable|string|max:64"),
		captchaField,
	)
	if err != nil {
		return web.Fail(err)
	}
	if err := person(r, data); err != nil {
		return web.Fail(err)
	}

	created, err := db.TransactionValue(r, func(ctx context.Context) (session, error) {
		user := models.User{Name: data.String("name"), Email: data.String("email"), Locale: "en"}
		if locale := data.StringOrNil("locale"); locale != nil {
			user.Locale = *locale
		}
		if err := user.SetPassword(ctx, data.String("password")); err != nil {
			return session{}, err
		}
		name := data.String("organizationName")
		if err := Open(ctx, &user, name, name, data.String("referral")); err != nil {
			return session{}, err
		}

		return start(r.WithContext(ctx), &user, models.ByPassword)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(created)
}

// Open creates an account and an organization that it owns. The referral is the code of the link
// that the person came with, or nothing.
func Open(ctx context.Context, user *models.User, organizationName, slug, referral string) error {
	slug, err := models.OrganizationSlug(ctx, slug)
	if err != nil {
		return err
	}
	organization := models.Organization{Name: organizationName, Slug: slug}
	if err := model.Create(ctx, &organization); err != nil {
		return err
	}
	user.CurrentOrganizationID = &organization.ID
	if err := model.Create(ctx, user); err != nil {
		return err
	}
	now := date.Now(ctx)
	if err := model.Create(ctx, &models.Membership{OrganizationID: organization.ID, UserID: user.ID, Role: models.Owner, JoinedAt: &now}); err != nil {
		return err
	}

	return referrals.Record(ctx, referral, organization.ID)
}

func Login(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("email", "required|email"), input.F("password", "required|string"), captchaField)
	if err != nil {
		return web.Fail(err)
	}
	if err := person(r, data); err != nil {
		return web.Fail(err)
	}

	guard := signins.NewGuard(r, data.String("email"))
	blocked := guard.Attempt()
	user, err := model.Query[models.User]().WhereEq("email", data.String("email")).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	var known *int64
	if user.ID != 0 {
		known = &user.ID
	}
	if blocked != nil {
		if err := signins.Record(r, known, models.ByPassword, models.TooMany, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(blocked)
	}
	// Takes the same time with and without an account, and answers the same.
	found, method := &user, models.ByPassword
	if !hash.From(r).CheckLogin(data.String("password"), user.Password) || user.DeactivatedAt != nil || user.Service {
		method = models.ByLDAP
		if found, err = inDirectory(r, data.String("email"), data.String("password")); err != nil {
			return web.Fail(err)
		}
	}
	if found == nil {
		if err := signins.Record(r, known, models.ByPassword, models.WrongPassword, nil); err != nil {
			return web.Fail(err)
		}

		return web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Invalid credentials."))
	}

	challenge, err := Challenge(r, found, method)
	if err != nil {
		return web.Fail(err)
	}
	if challenge != "" {
		if err := guard.Forget(); err != nil {
			return web.Fail(err)
		}

		return api.OK(map[string]string{"challenge": challenge})
	}

	return enter(r, guard, found, method)
}

func enter(r *web.Request, guard signins.Guard, user *models.User, method models.Method) *web.Response {
	if err := guard.Forget(); err != nil {
		return web.Fail(err)
	}
	if method == models.ByPassword && passwords.Expired(r, user) {
		renewal, err := passwords.Renewal(r, user)
		if err != nil {
			return web.Fail(err)
		}

		return api.OK(map[string]string{"renewal": renewal})
	}
	unusual, err := signins.Unusual(r, guard, user)
	if err != nil {
		return web.Fail(err)
	}
	started, err := start(r, user, method)
	if err != nil {
		return web.Fail(err)
	}
	if unusual {
		if err := signins.Tell(r, user); err != nil {
			return web.Fail(err)
		}
	}
	response := api.OK(started)
	if guard.Known {
		return response
	}
	remembered, err := guard.Remember()
	if err != nil {
		return web.Fail(err)
	}

	return response.WithCookie(remembered)
}

func Logout(r *web.Request) *web.Response {
	session, err := tokens.Revoke(r)
	if err != nil {
		return web.Fail(err)
	}
	if to := directory.Farewell(r, session); to != "" {
		return api.OK(map[string]string{"providerUrl": to})
	}

	return web.NoContent()
}

func Me(r *web.Request) *web.Response {
	user := r.User[models.User]()
	memberships, err := access.Memberships(user).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	selected := r.Header.Get("X-Organization")
	current := access.Current(user, memberships, selected)
	if current == nil && r.Header.Values("X-Organization") != nil {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "Organization not found."))
	}

	type organization struct {
		models.OrganizationSummary
		Role    models.Role `json:"role"`
		Current bool        `json:"current"`
		// Downloads is false when a group of theirs keeps results from leaving in a file.
		Downloads bool `json:"downloads"`
		// Abilities are the parts of administration that their groups lend them.
		Abilities []models.Ability `json:"abilities"`
		// The person has to turn on a second factor before entering.
		SecondFactorMissing bool `json:"secondFactorMissing,omitzero"`
		// Another rule of the organization keeps the person out now, by its code.
		RefusedBy string `json:"refusedBy,omitzero"`
		// External is for the people of the customers, and Customers are theirs.
		External  bool             `json:"external,omitzero"`
		Customers []customers.Open `json:"customers,omitzero"`
		// Can is what a session in the page of another system was given.
		Can []string `json:"can,omitzero"`
		// SpaceOf is the organization that this one is a space of.
		SpaceOf string `json:"spaceOf,omitzero"`
	}
	organizations := make([]organization, len(memberships))
	for i, m := range memberships {
		ctx := r.Context()
		var can []string
		if user.Inside != nil {
			can, m.Role = user.Inside.Given(&m), user.Inside.Role(&m)
			ctx = tenant.WithCustomer(ctx, user.Inside.Customer)
		}
		refusal, err := access.Refusal(r, user, &m)
		if err != nil {
			return web.Fail(err)
		}
		missing := refusal == api.AuthSecondFactorRequired
		if missing {
			refusal = ""
		}
		door, mine, err := customers.Door(ctx, &m)
		if err != nil {
			return web.Fail(err)
		}
		downloads, err := permissions.MayDownload(tenant.WithMembership(ctx, &m))
		if err != nil {
			return web.Fail(err)
		}
		if user.Inside == nil {
			if err := access.Lend(r, &m); err != nil {
				return web.Fail(err)
			}
		}
		abilities := []models.Ability{}
		for _, ability := range models.LentAbilities {
			if m.Can(ability) {
				abilities = append(abilities, ability)
			}
		}
		organizations[i] = organization{
			OrganizationSummary: door, Role: m.Role, Current: current != nil && m.ID == current.ID, Downloads: downloads, Abilities: abilities,
			SecondFactorMissing: missing, RefusedBy: refusal, External: m.External, Customers: mine,
		}
		if of := m.Organization.SpaceOf; of != nil {
			if home := slices.IndexFunc(memberships, func(one models.Membership) bool { return one.OrganizationID == *of }); home >= 0 {
				organizations[i].SpaceOf = memberships[home].Organization.ULID
			}
		}
		if user.Inside != nil {
			organizations[i].Can = can
			organizations[i].Downloads = downloads && slices.Contains(can, models.CanDownload)
		}
	}

	type account struct {
		*models.User
		Demo *models.DemoSummary `json:"demo,omitzero"`
	}
	me := account{User: user}
	if demo := access.DemoSession(r); demo != nil {
		me.Demo = demo.Summary()
	}

	return api.OK(struct {
		User          account        `json:"user"`
		Organizations []organization `json:"organizations"`
	}{me, organizations})
}

func start(r *web.Request, user *models.User, method models.Method) (session, error) {
	token, err := signins.Start(r, user, method, nil)

	return session{token, "Bearer", user}, err
}
