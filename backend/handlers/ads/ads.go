// Package ads shows and makes the changes of the ads of the customers.
package ads

import (
	"context"
	"net/http"
	"regexp"
	"strconv"

	"go.laravel.com/model"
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

// isID accepts the ids of the network, which go in its addresses.
var isID = input.Matching(regexp.MustCompile(`\A[0-9]+\z`).MatchString)

var isCountry = input.Matching(regexp.MustCompile(`\A[A-Z]{2}\z`).MatchString)

// shown writes money as people do. It leaves here as a number of the currency.
func shown(money advertising.Money) float64 { return float64(money) / 100 }

func shownOrNil(money *advertising.Money) *float64 {
	if money == nil {
		return nil
	}

	return new(shown(*money))
}

type thing struct {
	Level        advertising.Level `json:"level"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	CampaignID   string            `json:"campaignId"`
	CampaignName string            `json:"campaignName"`
	On           bool              `json:"on"`
	State        string            `json:"state"` // in the words of the network
	// Daily is what it may spend in a day, and Left what remains of a budget for all of its time.
	Daily        float64 `json:"daily"`
	Left         float64 `json:"left"`
	CreativeID   string  `json:"creativeId"`
	CreativeName string  `json:"creativeName"`
}

func thingOf(t *advertising.Thing) thing {
	return thing{t.Level, t.ID, t.Name, t.CampaignID, t.CampaignName, t.On, t.State, shown(t.Daily), shown(t.Left), t.CreativeID, t.CreativeName}
}

// boost is a post that is promoted, with money for all of its days.
type boost struct {
	Network   string   `json:"network"`
	Name      string   `json:"name"`
	Text      string   `json:"text"`
	URL       string   `json:"url"`
	Amount    float64  `json:"amount"`
	Days      int      `json:"days"`
	Countries []string `json:"countries"`
	AgeMin    int      `json:"ageMin"`
	AgeMax    int      `json:"ageMax"`
}

type change struct {
	ULID        string                `json:"ulid"`
	Network     string                `json:"network"`
	Account     *string               `json:"accountUlid"` // null when it was taken away
	AccountName string                `json:"accountName"`
	Customer    *customers.Name       `json:"customer"`
	Currency    string                `json:"currency"`
	Kind        advertising.Kind      `json:"kind"`
	Status      models.AdStatus       `json:"status"`
	Found       thing                 `json:"found"`
	Creative    *advertising.Creative `json:"creative"`
	Boost       *boost                `json:"boost"`
	Why         string                `json:"why"`
	Error       *string               `json:"error"`
	ErrorReason *string               `json:"errorReason"`
	ProposedBy  *string               `json:"proposedBy"`
	ConfirmedBy *string               `json:"confirmedBy"`
	ConfirmedAt *string               `json:"confirmedAt"`
	DoneAt      *string               `json:"doneAt"`
	CreatedAt   *string               `json:"createdAt"`
}

// whole is a change with what a person looks at before they confirm it.
type whole struct {
	change
	ReadAt *string `json:"readAt"`
	// The next ones are of what spends: what the network says that the account spent in this month, what
	// the campaigns turned on from here may still spend in it, what this one may, and the most that an
	// administrator lets it.
	Spent      *float64 `json:"spent"`
	Counted    float64  `json:"counted"`
	MaySpend   float64  `json:"maySpend"`
	MonthlyCap *float64 `json:"monthlyCap"`
	Digest     string   `json:"digest"`
	Problems   []string `json:"problems"`
	// CanConfirm is whether who asks may make it: a person in the studio.
	CanConfirm bool `json:"canConfirm"`
	// Asking is whether the network is still being asked what became of it.
	Asking bool `json:"asking"`
}

func list(ctx context.Context, found []models.AdChange) ([]change, error) {
	owners, people, accounts := make([]*int64, len(found)), []int64{}, []int64{}
	for i, one := range found {
		owners[i] = one.CustomerID
		for _, id := range []*int64{one.ProposedBy, one.ConfirmedBy} {
			if id != nil {
				people = append(people, *id)
			}
		}
		if one.AdAccountID != nil {
			accounts = append(accounts, *one.AdAccountID)
		}
	}
	names, err := customers.Names(ctx, owners)
	if err != nil {
		return nil, err
	}
	called, ulids := map[int64]*string{}, map[int64]*string{}
	if len(people) > 0 {
		users, err := model.Query[models.User]().WhereIn("id", people).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range users {
			called[users[i].ID] = &users[i].Name
		}
	}
	if len(accounts) > 0 {
		stored, err := tenant.Query[models.AdAccount](ctx).WhereIn("id", accounts).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range stored {
			ulids[stored[i].ID] = &stored[i].ULID
		}
	}
	of := func(from map[int64]*string, id *int64) *string {
		if id == nil {
			return nil
		}

		return from[*id]
	}
	all := make([]change, len(found))
	for i := range found {
		one := &found[i]
		all[i] = change{
			ULID: one.ULID, Network: one.Network, Account: of(ulids, one.AdAccountID), AccountName: one.AccountName, Currency: one.Currency, Kind: one.Kind, Status: one.Status,
			Found: thingOf(&one.Found.V), Why: one.Why, Error: one.Error, ErrorReason: one.ErrorReason, ProposedBy: of(called, one.ProposedBy), ConfirmedBy: of(called, one.ConfirmedBy),
			ConfirmedAt: api.Time(one.ConfirmedAt), DoneAt: api.Time(one.DoneAt), CreatedAt: api.Time(&one.CreatedAt),
		}
		if one.Creative != nil {
			all[i].Creative = &one.Creative.V
		}
		if one.Boost != nil {
			b := &one.Boost.V
			all[i].Boost = &boost{b.Place, b.Name, b.Text, b.URL, shown(b.Amount), b.Days, b.Countries, b.AgeMin, b.AgeMax}
		}
		if one.CustomerID != nil {
			all[i].Customer = names[*one.CustomerID]
		}
	}

	return all, nil
}

func show(r *web.Request, w *adchanges.Whole, answer func(any) *web.Response) *web.Response {
	listed, err := list(r, []models.AdChange{*w.AdChange})
	if err != nil {
		return web.Fail(err)
	}
	isPerson, err := posting.IsPerson(r)
	if err != nil {
		return web.Fail(err)
	}
	all := whole{
		change: listed[0], ReadAt: api.Time(&w.ReadAt), Spent: shownOrNil(w.Spent), Counted: shown(w.Counted), MaySpend: shown(w.MaySpend), Digest: w.Digest, Problems: w.Problems,
		CanConfirm: isPerson && w.IsOpen(), Asking: w.Status == models.AdIsUnknown && w.NextAt != nil,
	}
	if w.Account != nil {
		all.MonthlyCap = shownOrNil(w.Account.MonthlyCap)
	}

	return answer(all)
}

func texts[T ~string](from []T) []string {
	all := make([]string, len(from))
	for i, one := range from {
		all[i] = string(one)
	}

	return all
}

// Index lists the changes, the newest first.
func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("status", "sometimes|nullable|string", input.In(texts(models.AdStatuses)...)), input.F("account", "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	query := adchanges.Changes(r)
	if status := data.String("status"); status != "" {
		query = query.WhereEq("status", status)
	}
	if ulid := data.String("account"); ulid != "" {
		query = query.WhereIn("ad_account_id", adchanges.Accounts(r).WhereEq("ulid", ulid).Select("id"))
	}
	page, err := query.OrderByDesc("id").Paginate(r, r.Page(50))
	if err != nil {
		return web.Fail(err)
	}
	all, err := list(r, page.Items())
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, all)
}

// Store proposes a change. It changes nothing at the network.
func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("accountUlid", "required|string|max:26"),
		input.F("kind", "required|string", input.In(texts(advertising.Kinds)...)),
		input.F("level", "required|string", input.In(texts(advertising.Levels)...)),
		input.F("id", "required|string|max:40", isID),
		input.F("creativeId", "sometimes|nullable|string|max:40"),
		input.F("why", "sometimes|nullable|string|max:500"),
	)
	if err != nil {
		return web.Fail(err)
	}
	account, err := adchanges.FindAccount(r, data.String("accountUlid"))
	if err != nil {
		return web.Fail(err)
	}
	made, err := adchanges.Propose(r, account, adchanges.Proposal{
		Kind: advertising.Kind(data.String("kind")), Level: advertising.Level(data.String("level")), Reference: data.String("id"), Creative: data.String("creativeId"), Why: data.String("why"),
	})
	if err != nil {
		return web.Fail(err)
	}

	return opened(r, made, api.Created)
}

// StoreBoost proposes to promote a post that is out. It makes nothing at the network.
func StoreBoost(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("accountUlid", "required|string|max:26"),
		input.F("place", "required|string|max:26"),
		input.F("amount", "required|numeric|min:0.01|max:1000000000"),
		input.F("days", "required|integer|min:1|max:"+strconv.Itoa(advertising.MostDays)),
		input.F("countries", "required|array|min:1|max:25"),
		input.F("countries.*", "required|string", isCountry),
		input.F("ageMin", "sometimes|integer|min:18|max:65"),
		input.F("ageMax", "sometimes|integer|min:18|max:65"),
		input.F("why", "sometimes|nullable|string|max:500"),
	)
	if err != nil {
		return web.Fail(err)
	}
	account, err := adchanges.FindAccount(r, data.String("accountUlid"))
	if err != nil {
		return web.Fail(err)
	}
	asked := adchanges.Promotion{
		Place: data.String("place"), Amount: *money(data, "amount"), Days: int(*data.IntOrNil("days")), Countries: data.Strings("countries"), AgeMin: 18, AgeMax: 65, Why: data.String("why"),
	}
	if age := data.IntOrNil("ageMin"); age != nil {
		asked.AgeMin = int(*age)
	}
	if age := data.IntOrNil("ageMax"); age != nil {
		asked.AgeMax = int(*age)
	}
	if asked.AgeMin > asked.AgeMax {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The oldest is younger than the youngest.", map[string][]string{"ageMax": {"gte"}}))
	}
	made, err := adchanges.ProposeBoost(r, account, asked)
	if err != nil {
		return web.Fail(err)
	}

	return opened(r, made, api.Created)
}

func opened(r *web.Request, found *models.AdChange, answer func(any) *web.Response) *web.Response {
	w, err := adchanges.Open(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, w, answer)
}

func Show(r *web.Request) *web.Response {
	found, err := adchanges.Find(r, r.PathValue("change"))
	if err != nil {
		return web.Fail(err)
	}

	return opened(r, found, api.OK)
}

// Refresh looks at the network again, so that a person confirms what is there now.
func Refresh(r *web.Request) *web.Response {
	found, err := adchanges.Find(r, r.PathValue("change"))
	if err != nil {
		return web.Fail(err)
	}
	if err := adchanges.Refresh(r, found); err != nil {
		return web.Fail(err)
	}

	return opened(r, found, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	found, err := adchanges.Find(r, r.PathValue("change"))
	if err != nil {
		return web.Fail(err)
	}
	if err := adchanges.Discard(r, found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Confirm makes the change. Only a person in the studio does it, for exactly what they saw.
func Confirm(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("digest", "required|string|size:64")); err != nil {
		return web.Fail(err)
	}

	return decided(r, func(found *models.AdChange) (*adchanges.Whole, error) {
		return adchanges.Confirm(r, found, data.String("digest"))
	})
}

// Look asks the network again what became of a change whose answer was lost.
func Look(r *web.Request) *web.Response {
	return decided(r, func(found *models.AdChange) (*adchanges.Whole, error) { return adchanges.LookAgain(r, found) })
}

// Resolve is what a person saw at the network.
func Resolve(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("isDone", "required|boolean")); err != nil {
		return web.Fail(err)
	}

	return decided(r, func(found *models.AdChange) (*adchanges.Whole, error) {
		return adchanges.Resolve(r, found, data.Bool("isDone"))
	})
}

func decided(r *web.Request, decide func(*models.AdChange) (*adchanges.Whole, error)) *web.Response {
	found, err := adchanges.Find(r, r.PathValue("change"))
	if err != nil {
		return web.Fail(err)
	}
	w, err := decide(found)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, w, api.OK)
}
