package ads

import (
	"math"
	"slices"
	"strconv"

	"go.laravel.com/web"

	"app/adchanges"
	"app/api"
	"app/customers"
	"app/engine/advertising"
	"app/input"
	"app/models"
	"app/posting"
	"app/tenant"
)

type account struct {
	ULID     string          `json:"ulid"`
	Network  string          `json:"network"`
	Name     string          `json:"name"`
	Currency string          `json:"currency"`
	Customer *customers.Name `json:"customer"`
	Enabled  bool            `json:"enabled"`
	// MonthlyCap is the most that the account may have spent in a month for something that spends to begin
	// from here. Without one, nothing does.
	MonthlyCap *float64 `json:"monthlyCap"`
	// Works is whether its login still lets us in.
	Works bool `json:"works"`
}

func IndexAccounts(r *web.Request) *web.Response {
	found, err := adchanges.Accounts(r).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	all, err := accounts(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(all)
}

func accounts(r *web.Request, found []models.AdAccount) ([]account, error) {
	owners, logins := make([]*int64, len(found)), make([]int64, len(found))
	for i, one := range found {
		owners[i], logins[i] = one.CustomerID, one.PostLoginID
	}
	names, err := customers.Names(r, owners)
	if err != nil {
		return nil, err
	}
	var broken []int64
	if len(logins) > 0 {
		if broken, err = tenant.Query[models.PostLogin](r).WhereIn("id", logins).WhereEq("status", models.ConnectionReconnect).Pluck[int64](r, "id"); err != nil {
			return nil, err
		}
	}
	all := make([]account, len(found))
	for i, one := range found {
		all[i] = account{
			ULID: one.ULID, Network: one.Network, Name: one.Name, Currency: one.Currency, Enabled: one.Enabled, MonthlyCap: shownOrNil(one.MonthlyCap), Works: !slices.Contains(broken, one.PostLoginID),
		}
		if one.CustomerID != nil {
			all[i].Customer = names[*one.CustomerID]
		}
	}

	return all, nil
}

func oneAccount(r *web.Request, stored *models.AdAccount, answer func(any) *web.Response) *web.Response {
	all, err := accounts(r, []models.AdAccount{*stored})
	if err != nil {
		return web.Fail(err)
	}

	return answer(all[0])
}

type available struct {
	Reference string `json:"reference"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Added     bool   `json:"added"`
}

// Available lists the ad accounts that a login opens.
func Available(r *web.Request) *web.Response {
	login, err := posting.FindLogin(r, r.PathValue("login"))
	if err != nil {
		return web.Fail(err)
	}
	found, err := adchanges.Available(r, login)
	if err != nil {
		return web.Fail(err)
	}
	had, err := tenant.Query[models.AdAccount](r).WhereEq("network", login.Service).Pluck[string](r, "reference")
	if err != nil {
		return web.Fail(err)
	}
	all := make([]available, len(found))
	for i, one := range found {
		all[i] = available{one.ID, one.Name, one.Currency, slices.Contains(had, one.ID)}
	}

	return api.OK(all)
}

// StoreAccount takes in an account of a login. It begins turned off, and without money.
func StoreAccount(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("login", "required|string|max:26"), input.F("reference", "required|string|max:255"), input.F(customers.Field, "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	login, err := posting.FindLogin(r, data.String("login"))
	if err != nil {
		return web.Fail(err)
	}
	customer, err := customers.Chosen(r, data, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	added, err := adchanges.AddAccount(r, login, data.String("reference"), customer)
	if err != nil {
		return web.Fail(err)
	}

	return oneAccount(r, added, api.Created)
}

func UpdateAccount(r *web.Request) *web.Response {
	stored, err := adchanges.FindAccount(r, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("enabled", "sometimes|boolean"), input.F("monthlyCap", "sometimes|nullable|numeric|min:0|max:1000000000"), input.F(customers.Field, "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var to adchanges.Settings
	if data.Has("enabled") {
		to.Enabled = new(data.Bool("enabled"))
	}
	if data.Has("monthlyCap") {
		to.MonthlyCap = new(money(data, "monthlyCap"))
	}
	if data.Has(customers.Field) {
		chosen, err := customers.Chosen(r, data, stored.CustomerID, false)
		if err != nil {
			return web.Fail(err)
		}
		to.Customer = &chosen
	}
	if err := adchanges.ChangeAccount(r, stored, to); err != nil {
		return web.Fail(err)
	}

	return oneAccount(r, stored, api.OK)
}

// money gives nil for null.
func money(data input.Data, field string) *advertising.Money {
	sent, _ := data.Get(field)
	value, err := strconv.ParseFloat(input.Text(sent), 64)
	if sent == nil || err != nil {
		return nil
	}

	return new(advertising.Money(math.Round(value * 100)))
}

func DestroyAccount(r *web.Request) *web.Response {
	stored, err := adchanges.FindAccount(r, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	if err := adchanges.RemoveAccount(r, stored); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// IndexCampaigns asks the network for the campaigns that can be changed, or for the ads of one of them.
func IndexCampaigns(r *web.Request) *web.Response {
	stored, err := adchanges.FindAccount(r, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("campaign", "sometimes|nullable|string|max:40|regex:/^[0-9]+$/")); err != nil {
		return web.Fail(err)
	}
	found, err := adchanges.Things(r, stored, data.String("campaign"))
	if err != nil {
		return web.Fail(err)
	}
	all := make([]thing, len(found))
	for i := range found {
		all[i] = thingOf(&found[i])
	}

	return api.OK(all)
}

// IndexCreatives asks the network for what the ads of the account may show.
func IndexCreatives(r *web.Request) *web.Response {
	stored, err := adchanges.FindAccount(r, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	found, err := adchanges.Creatives(r, stored)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(found)
}
