// Package adchanges pauses campaigns and ads, turns them on again and changes what an ad shows.
// engine/advertising knows the networks, and posting has the logins that may write.
//
// It keeps what package posting keeps: nothing is changed without a person who signed in to the studio
// having confirmed exactly that, and nothing that may have been done is done again. What a rule, an
// alert, a key, a program or the assistant may do ends in a proposal. Besides, what spends is checked
// against the most that an administrator let the account spend in the month, with what the network says
// at that moment that it spent.
package adchanges

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/advertising"
	"app/engine/connector"
	"app/models"
	"app/posting"
	"app/tenant"
)

// Why a change cannot be confirmed, or was not made.
const (
	AccountOff   = "off" // or taken away
	AlreadyDone  = "already"
	NoCap        = "no_cap"
	OverCap      = "over_cap"
	NoBudget     = "no_budget"
	Late         = "late"
	Changed      = "changed"
	Archived     = "archived"
	Reconnect    = "reconnect"
	NoPermission = "person"
	NotDone      = "not_done" // the network shows it as it was
	NoAnswer     = "no_answer"
	ofTheNetwork = "network_"
)

// Changes are the ones of the organization and of the customers that the member works for.
func Changes(ctx context.Context) *model.Builder[models.AdChange] {
	return customers.Known(ctx, tenant.Query[models.AdChange](ctx))
}

func Find(ctx context.Context, ulid string) (*models.AdChange, error) {
	found, err := Changes(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// Whole is a change with everything that a person confirms.
type Whole struct {
	*models.AdChange
	Account *models.AdAccount // nil when it was taken away
	// Counted is what the campaigns that were turned on from here may still spend in this month.
	Counted advertising.Money
	// Digest is of exactly what is on the screen.
	Digest   string
	Problems []string
}

// IsOpen tells whether it can still be confirmed.
func (w *Whole) IsOpen() bool { return w.Status == models.AdDraft || w.Status == models.AdFailed }

func Open(ctx context.Context, change *models.AdChange) (*Whole, error) {
	whole := &Whole{AdChange: change, Problems: []string{}}
	if change.AdAccountID != nil {
		account, err := tenant.Query[models.AdAccount](ctx).WhereEq("id", *change.AdAccountID).First(ctx)
		if err != nil {
			return nil, err
		}
		whole.Account = &account
	}
	if whole.Account == nil {
		whole.Problems = append(whole.Problems, AccountOff)

		return whole, nil
	}
	whole.Digest = digest(whole.Account, change)
	if !whole.Account.Enabled {
		whole.Problems = append(whole.Problems, AccountOff)
	}
	if wanted(change).IsDone(&change.Found.V) {
		whole.Problems = append(whole.Problems, AlreadyDone)
	}
	if change.Kind != advertising.Resume {
		return whole, nil
	}
	var err error
	if whole.Counted, err = counted(ctx, whole.Account, change); err != nil {
		return nil, err
	}
	switch most := whole.Account.MonthlyCap; {
	case change.MaySpend == 0:
		whole.Problems = append(whole.Problems, NoBudget)
	case most == nil || change.Spent == nil:
		whole.Problems = append(whole.Problems, NoCap)
	case *change.Spent+whole.Counted+change.MaySpend > *most:
		whole.Problems = append(whole.Problems, OverCap)
	}

	return whole, nil
}

func wanted(change *models.AdChange) *advertising.Change {
	made := &advertising.Change{Kind: change.Kind, Level: change.Level, ID: change.Reference}
	if change.Creative != nil {
		made.Creative = change.Creative.V.ID
	}

	return made
}

// digest has what a person looks at before they say yes. The money is in it only when the change
// spends: what is left of a budget goes down by itself while a campaign runs.
func digest(account *models.AdAccount, change *models.AdChange) string {
	thing := change.Found.V
	parts := []any{
		account.Network, account.Reference, account.Name, account.Currency, change.Kind, change.Level, change.Reference,
		thing.Name, thing.CampaignID, thing.CampaignName, thing.On, thing.CreativeID,
	}
	if change.Creative != nil {
		parts = append(parts, change.Creative.V)
	}
	if change.Kind == advertising.Resume {
		parts = append(parts, thing.Daily, thing.Left, account.MonthlyCap)
	}
	// Only texts and numbers come here.
	written, _ := json.Marshal(parts, json.Deterministic(true))
	sum := sha256.Sum256(written)

	return hex.EncodeToString(sum[:])
}

func zoneOf(account *models.AdAccount) *time.Location {
	zone, err := time.LoadLocation(account.Timezone)
	if err != nil {
		return time.UTC
	}

	return zone
}

// monthOf is when the month of the account began, and how many days it still has with today.
func monthOf(account *models.AdAccount, now time.Time) (began time.Time, days int) {
	now = now.In(zoneOf(account))
	began = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	last := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	return began, last - now.Day() + 1
}

// counted is what was turned on from here in this month, and may still spend in it besides what the
// network already counts. A campaign counts once, however many of its ads were turned on, and no more
// after it was paused from here. What this change turns on is not in it.
func counted(ctx context.Context, account *models.AdAccount, change *models.AdChange) (advertising.Money, error) {
	began, days := monthOf(account, date.Now(ctx))
	made, err := tenant.Query[models.AdChange](ctx).WhereEq("ad_account_id", account.ID).Where("id", "<>", change.ID).Where("confirmed_at", ">=", began).
		WhereIn("kind", []advertising.Kind{advertising.Pause, advertising.Resume}).
		WhereIn("status", []models.AdStatus{models.AdWaiting, models.AdSending, models.AdDone, models.AdIsUnknown}).
		OrderBy("confirmed_at").OrderBy("id").Get(ctx)
	if err != nil {
		return 0, err
	}
	running := map[string]advertising.Money{}
	for _, one := range made {
		campaign := one.Found.V.CampaignID
		switch {
		case one.Kind == advertising.Resume:
			running[campaign] = max(running[campaign], one.Found.V.MostIn(days))
		case one.Level == advertising.Campaign && one.Status == models.AdDone:
			delete(running, campaign)
		}
	}
	delete(running, change.Found.V.CampaignID)
	sum := advertising.Money(0)
	for _, money := range running {
		sum += money
	}

	return sum, nil
}

// entered is the way into an account, with its network.
type entered struct {
	account *models.AdAccount
	login   *models.PostLogin
	network *advertising.Network
	session *connector.Session
}

func enter(ctx context.Context, account *models.AdAccount) (*entered, error) {
	network := advertising.Find(account.Network)
	if network == nil {
		return nil, api.NotFound()
	}
	login, err := tenant.Query[models.PostLogin](ctx).WhereEq("id", account.PostLoginID).First(ctx)
	if err != nil {
		return nil, err
	}
	s, err := posting.Enter(ctx, &login, account.Reference)

	return &entered{account, &login, network, s}, err
}

func (e *entered) at() *advertising.Account {
	return &advertising.Account{ID: e.account.Reference, Name: e.account.Name, Currency: e.account.Currency, Timezone: e.account.Timezone}
}

// look reads how a thing is now, and for what spends also how much the account spent.
func (e *entered) look(ctx context.Context, change *models.AdChange) error {
	thing, err := e.network.Read(ctx, e.session, e.at(), change.Level, change.Reference)
	if err != nil {
		return err
	}
	now := date.Now(ctx)
	change.Found, change.ReadAt, change.Spent, change.MaySpend = db.NewJSON(*thing), now, nil, 0
	if change.Kind != advertising.Resume {
		return nil
	}
	spent, err := e.network.Spent(ctx, e.session, e.account.Reference)
	if err != nil {
		return err
	}
	_, days := monthOf(e.account, now)
	change.Spent, change.MaySpend = &spent, thing.MostIn(days)

	return nil
}

func foundValues(change *models.AdChange) db.Values {
	return db.Values{"found": change.Found, "read_at": change.ReadAt, "spent": change.Spent, "may_spend": change.MaySpend}
}

func subject(change *models.AdChange) audit.Subject {
	return audit.Subject{Kind: audit.AdChange, Ref: change.ULID, Name: change.Found.V.Name}
}

func details(change *models.AdChange) audit.Details {
	said := audit.Details{"account": change.AccountName, "network": change.Network, "change": string(change.Kind), "level": string(change.Level), "reference": change.Reference}
	if change.Found.V.CampaignName != "" {
		said["campaign"] = change.Found.V.CampaignName
	}
	if change.Creative != nil {
		said["creative"] = change.Creative.V.Name
	}
	if change.Kind == advertising.Resume {
		said["currency"], said["daily"], said["total"] = change.Currency, float64(change.Found.V.Daily)/100, float64(change.Found.V.Left)/100
	}

	return said
}

func refuse(field, reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{field: {reason}})
}

func isOut(message string) error { return api.Fail(http.StatusConflict, api.AdIsOut, message) }

func mustBePerson(ctx context.Context) error {
	is, err := posting.IsPerson(ctx)
	if err != nil || is {
		return err
	}

	return api.Fail(http.StatusForbidden, api.AdNeedsPerson, "Only a person who signed in to the studio changes the ads.")
}
