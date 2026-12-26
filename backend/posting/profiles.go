package posting

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/social"
	"app/models"
	"app/tenant"
)

// perDay is how many posts a new profile takes in a day.
const perDay = 10

func FindProfile(ctx context.Context, ulid string) (*models.PostProfile, error) {
	found, err := Profiles(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// Available are the pages and channels that a login opens.
func Available(ctx context.Context, login *models.PostLogin) ([]social.Profile, error) {
	network := social.Find(login.Service)
	if network == nil {
		return nil, api.NotFound()
	}
	s, _, err := enter(ctx, login, "")
	var found []social.Profile
	if err == nil {
		found, err = network.Profiles(ctx, s)
	}
	if err != nil {
		return nil, explained(ctx, login, err)
	}

	return found, nil
}

// AddProfile takes in a page of a login, turned off.
func AddProfile(ctx context.Context, login *models.PostLogin, reference string, customer *int64) (*models.PostProfile, error) {
	available, err := Available(ctx, login)
	if err != nil {
		return nil, err
	}
	for _, one := range available {
		if one.ID != reference {
			continue
		}
		network := social.Find(login.Service)
		profile := &models.PostProfile{
			PostLoginID: login.ID, CustomerID: customer, Network: network.Name, Reference: short(one.ID, 255), Name: short(one.Name, 255), Details: db.NewJSON(one.Details), PerDay: most(network, perDay),
		}

		return profile, audit.Change(ctx, models.PostProfileChange, audit.Subject{Kind: audit.Profile, Name: profile.Name}, audit.Details{"network": network.Name, "change": "added"}, func(ctx context.Context) error {
			if err := tenant.Lock(ctx); err != nil {
				return err
			}
			had, err := tenant.Query[models.PostProfile](ctx).WhereEq("network", network.Name).WhereEq("reference", profile.Reference).First(ctx)
			if db.IsNotFound(err) {
				return tenant.Create(ctx, profile)
			}
			if err != nil {
				return err
			}
			if !same(had.CustomerID, customer) {
				return refuse("reference", "taken", "This page is already of another customer.")
			}
			// The same page through another login, as after somebody left.
			*profile = had

			return model.Update(ctx, profile, db.Values{"post_login_id": login.ID, "name": short(one.Name, 255)})
		})
	}

	return nil, api.NotFound()
}

func most(network *social.Network, wanted int) int {
	if network != nil && network.PerDay > 0 {
		return min(wanted, network.PerDay)
	}

	return wanted
}

// ChangeProfile turns a profile on or off, says how much goes there in a day, or whose it is.
func ChangeProfile(ctx context.Context, profile *models.PostProfile, enabled *bool, daily *int, customer **int64) error {
	values, details := db.Values{}, audit.Details{"network": profile.Network}
	if enabled != nil && *enabled != profile.Enabled {
		values["enabled"], details["enabled"] = *enabled, *enabled
		if values["enabled_by"] = nil; *enabled {
			values["enabled_by"] = tenant.Author(ctx)
		}
	}
	if daily != nil {
		if limit := most(social.Find(profile.Network), *daily); limit != profile.PerDay {
			values["per_day"], details["perDay"] = limit, limit
		}
	}
	if customer != nil && !same(*customer, profile.CustomerID) {
		if err := notInUse(ctx, []int64{profile.ID}); err != nil {
			return err
		}
		values["customer_id"], details["customer"] = *customer, "changed"
	}
	if len(values) == 0 {
		return nil
	}

	return audit.Change(ctx, models.PostProfileChange, audit.Subject{Kind: audit.Profile, Ref: profile.ULID, Name: profile.Name}, details, func(ctx context.Context) error {
		return model.Update(ctx, profile, values)
	})
}

func RemoveProfile(ctx context.Context, profile *models.PostProfile) error {
	return audit.Change(ctx, models.PostProfileChange, audit.Subject{Kind: audit.Profile, Ref: profile.ULID, Name: profile.Name}, audit.Details{"network": profile.Network, "change": "removed"}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := notInUse(ctx, []int64{profile.ID}); err != nil {
			return err
		}
		_, err := tenant.Query[models.PostProfile](ctx).WhereEq("id", profile.ID).Delete(ctx)

		return err
	})
}

// Choices asks the network what a profile may choose now, as its boards.
func Choices(ctx context.Context, profile *models.PostProfile) (map[string][]social.Choice, error) {
	login, err := loginOf(ctx, profile)
	if err != nil {
		return nil, err
	}
	network := social.Find(profile.Network)
	if network == nil {
		return nil, api.NotFound()
	}
	s, _, err := enter(ctx, login, profile.Reference)
	var found map[string][]social.Choice
	if err == nil {
		found, err = network.Choices(ctx, s, &social.Profile{ID: profile.Reference, Name: profile.Name, Details: profile.Details.V})
	}
	if err != nil {
		return nil, explained(ctx, login, err)
	}

	return found, nil
}

func loginOf(ctx context.Context, profile *models.PostProfile) (*models.PostLogin, error) {
	login, err := tenant.Query[models.PostLogin](ctx).WhereEq("id", profile.PostLoginID).First(ctx)

	return &login, err
}

// Snippets are the ones that the member may see.
func Snippets(ctx context.Context) *model.Builder[models.PostSnippet] {
	return customers.Known(ctx, tenant.Query[models.PostSnippet](ctx))
}
