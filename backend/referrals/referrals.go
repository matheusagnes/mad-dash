// Package referrals keeps which organization brought which other one. It only counts: nothing here
// pays anybody, nor changes a price.
package referrals

import (
	"context"
	"crypto/rand"
	"net/url"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

// Param is how the code comes in the address of the page to sign up.
const Param = "ref"

// Address is the link of an organization that has a code.
func Address(ctx context.Context, code string) string {
	return services.From(ctx).Settings.StudioURL + "/register?" + Param + "=" + url.QueryEscape(code)
}

// Join gives an organization its code. It keeps the one that it has, which is in links already.
func Join(ctx context.Context, organization *models.Organization) error {
	if organization.ReferralCode != nil {
		return nil
	}
	code := strings.ToLower(rand.Text()[:16])
	// Of two people who ask at once, the first one decides.
	if _, err := model.Query[models.Organization]().WhereEq("id", organization.ID).WhereNull("referral_code").
		Update(ctx, db.Values{"referral_code": code}); err != nil {
		return err
	}
	now, err := model.Query[models.Organization]().WhereEq("id", organization.ID).First(ctx)
	organization.ReferralCode = now.ReferralCode

	return err
}

// Record writes down that a new organization came with a code. A code of nobody is left alone:
// nobody is kept from signing up because of a link.
func Record(ctx context.Context, code string, brought int64) error {
	if code == "" || !services.From(ctx).Settings.Referrals {
		return nil
	}
	by, err := model.Query[models.Organization]().WhereEq("referral_code", code).WhereNull("deleted_at").First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}

	return model.Create(ctx, &models.Referral{OrganizationID: by.ID, BroughtID: brought, CreatedAt: date.Now(ctx)})
}
