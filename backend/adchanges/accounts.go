package adchanges

import (
	"context"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/advertising"
	"app/models"
	"app/posting"
	"app/tenant"
	"app/webhooks"
)

func Accounts(ctx context.Context) *model.Builder[models.AdAccount] {
	return customers.Known(ctx, tenant.Query[models.AdAccount](ctx))
}

func FindAccount(ctx context.Context, ulid string) (*models.AdAccount, error) {
	found, err := Accounts(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// Available are the ad accounts that a login opens.
func Available(ctx context.Context, login *models.PostLogin) ([]advertising.Account, error) {
	network := advertising.Find(login.Service)
	if network == nil {
		return nil, api.NotFound()
	}
	s, err := posting.Enter(ctx, login, "")
	var found []advertising.Account
	if err == nil {
		found, err = network.Accounts(ctx, s)
	}
	if err != nil {
		return nil, posting.Explained(ctx, login, err)
	}

	return found, nil
}

// AddAccount takes in an ad account of a login, turned off.
func AddAccount(ctx context.Context, login *models.PostLogin, reference string, customer *int64) (*models.AdAccount, error) {
	available, err := Available(ctx, login)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(available, func(one advertising.Account) bool { return one.ID == reference })
	if i < 0 {
		return nil, api.NotFound()
	}
	one := available[i]
	account := &models.AdAccount{
		PostLoginID: login.ID, CustomerID: customer, Network: login.Service, Reference: one.ID, Name: one.Name, Currency: one.Currency, Timezone: one.Timezone,
	}

	return account, audit.Change(ctx, models.AdAccountChanged, ofAccount(account), audit.Details{"network": account.Network, "change": "added"}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		had, err := tenant.Query[models.AdAccount](ctx).WhereEq("network", account.Network).WhereEq("reference", account.Reference).First(ctx)
		if db.IsNotFound(err) {
			return tenant.Create(ctx, account)
		}
		if err != nil {
			return err
		}
		if !same(had.CustomerID, customer) {
			return refuse("reference", "taken", "This account is already of another customer.")
		}
		// The same account through another login, as after somebody left.
		*account = had

		return model.Update(ctx, account, db.Values{"post_login_id": login.ID, "name": one.Name, "currency": one.Currency, "timezone": one.Timezone})
	})
}

func same(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func ofAccount(account *models.AdAccount) audit.Subject {
	return audit.Subject{Kind: audit.AdAccount, Ref: account.ULID, Name: account.Name}
}

// Settings are what an administrator says of an account. Nil leaves it as it is.
type Settings struct {
	Enabled    *bool
	MonthlyCap **advertising.Money
	Customer   **int64
}

func ChangeAccount(ctx context.Context, account *models.AdAccount, to Settings) error {
	values, said := db.Values{}, audit.Details{"network": account.Network}
	if to.Enabled != nil && *to.Enabled != account.Enabled {
		values["enabled"], said["enabled"] = *to.Enabled, *to.Enabled
		if values["enabled_by"] = nil; *to.Enabled {
			values["enabled_by"] = tenant.Author(ctx)
		}
	}
	if to.MonthlyCap != nil {
		values["monthly_cap"], said["monthlyCap"], said["currency"] = *to.MonthlyCap, nil, account.Currency
		if most := *to.MonthlyCap; most != nil {
			said["monthlyCap"] = float64(*most) / 100
		}
	}
	moves := to.Customer != nil && !same(*to.Customer, account.CustomerID)
	if moves {
		values["customer_id"], said["customer"] = *to.Customer, "changed"
	}
	if len(values) == 0 {
		return nil
	}

	return audit.Change(ctx, models.AdAccountChanged, ofAccount(account), said, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if moves {
			if err := posting.AdsNotInUse(ctx, []int64{account.ID}); err != nil {
				return err
			}
		}

		return model.Update(ctx, account, values)
	})
}

func RemoveAccount(ctx context.Context, account *models.AdAccount) error {
	return audit.Change(ctx, models.AdAccountChanged, ofAccount(account), audit.Details{"network": account.Network, "change": "removed"}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := posting.AdsNotInUse(ctx, []int64{account.ID}); err != nil {
			return err
		}
		_, err := tenant.Query[models.AdAccount](ctx).WhereEq("id", account.ID).Delete(ctx)

		return err
	})
}

// ask reads something of an account, with its errors as the API says them.
func ask[T any](ctx context.Context, account *models.AdAccount, read func(*entered) (T, error)) (found T, err error) {
	in, err := enter(ctx, account)
	if err == nil {
		found, err = read(in)
	}
	if err != nil && in != nil && in.login != nil {
		err = posting.Explained(ctx, in.login, err)
	}

	return found, err
}

// Things are the campaigns of an account, or the ads of one of them.
func Things(ctx context.Context, account *models.AdAccount, campaign string) ([]advertising.Thing, error) {
	return ask(ctx, account, func(in *entered) ([]advertising.Thing, error) {
		if campaign == "" {
			return in.network.Campaigns(ctx, in.session, in.at())
		}

		return in.network.Ads(ctx, in.session, in.at(), campaign)
	})
}

func Creatives(ctx context.Context, account *models.AdAccount) ([]advertising.Creative, error) {
	return ask(ctx, account, func(in *entered) ([]advertising.Creative, error) {
		return in.network.Creatives(ctx, in.session, account.Reference)
	})
}

// Same is the account where the ads of one that is read can be changed, or nil. It has to be on, and of
// the customer of the data source.
func Same(ctx context.Context, read *models.ConnectorAccount, customer *int64) (*models.AdAccount, error) {
	found, err := Accounts(ctx).WhereEq("network", read.Connector).WhereEq("reference", read.Reference).WhereEq("enabled", true).First(ctx)
	if db.IsNotFound(err) || err == nil && !same(found.CustomerID, customer) {
		return nil, nil
	}

	return &found, err
}

// PageOf is where somebody proposes a change of the ads that a data source has the numbers of, or empty.
// An alert puts it in its message: it opens a page, and changes nothing.
func PageOf(ctx context.Context, source *models.DataSource) (string, error) {
	if source == nil {
		return "", nil
	}
	read, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("data_source_id", source.ID).WhereIn("connector", names()).Limit(2).Get(ctx)
	if err != nil || len(read) != 1 {
		return "", err
	}
	account, err := Same(ctx, &read[0], source.CustomerID)
	if err != nil || account == nil {
		return "", err
	}

	return webhooks.Page(ctx, "/campaigns/new?account="+account.ULID), nil
}

func names() []string {
	all := make([]string, len(advertising.All))
	for i, one := range advertising.All {
		all[i] = one.Name
	}

	return all
}
