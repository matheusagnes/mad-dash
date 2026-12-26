package adchanges

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/audit"
	"app/engine/advertising"
	"app/engine/social"
	"app/models"
	"app/posting"
	"app/tenant"
)

// Proposal is what somebody wants to change. It changes nothing.
type Proposal struct {
	Kind      advertising.Kind
	Level     advertising.Level
	Reference string
	Creative  string
	Why       string
}

// Propose writes down a change with how things are now. The same one again is the one that there is,
// looked at again: a rule and an alert may lead many times to it.
func Propose(ctx context.Context, account *models.AdAccount, asked Proposal) (*models.AdChange, error) {
	if !account.Enabled {
		return nil, notReady([]string{AccountOff})
	}
	if !advertising.Fits(asked.Kind, asked.Level) {
		return nil, refuse("level", "in", "This cannot be changed there.")
	}
	change := drafted(ctx, account, asked.Kind, asked.Level, asked.Reference, asked.Why)

	return change, propose(ctx, account, change, func(in *entered) error {
		if asked.Kind != advertising.Replace {
			return nil
		}
		offered, err := in.network.Creatives(ctx, in.session, account.Reference)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(offered, func(one advertising.Creative) bool { return one.ID == asked.Creative })
		if i < 0 {
			return refuse("creative", "exists", "The account does not have this creative.")
		}
		change.Creative = new(db.NewJSON(offered[i]))

		return nil
	})
}

// Promotion is what somebody wants to spend on a post that is out.
type Promotion struct {
	Place     string // of the post, by its ULID
	Amount    advertising.Money
	Days      int
	Countries []string
	AgeMin    int
	AgeMax    int
	Why       string
}

// ProposeBoost writes down what would be spent on a post. It makes nothing at the network.
func ProposeBoost(ctx context.Context, account *models.AdAccount, asked Promotion) (*models.AdChange, error) {
	if !account.Enabled {
		return nil, notReady([]string{AccountOff})
	}
	network := advertising.Find(account.Network)
	place, post, err := publishedPlace(ctx, asked.Place)
	if err != nil {
		return nil, err
	}
	switch {
	case network == nil || !slices.Contains(network.Places, place.Network) || place.Kind == string(social.Story):
		return nil, refuse("place", "in", "This account cannot promote this kind of post.")
	case !sameCustomer(post.CustomerID, account.CustomerID):
		return nil, refuse("accountUlid", "in", "The post and the ad account are of different customers.")
	case !advertising.Whole(account.Currency, asked.Amount):
		return nil, refuse("amount", "integer", "The currency of the account has no parts.")
	}
	profile, err := tenant.Query[models.PostProfile](ctx).WhereEq("id", *place.PostProfileID).First(ctx)
	if err != nil {
		return nil, err
	}
	boost := advertising.Boost{
		Place: place.Network, Profile: profile.Reference, Post: *place.RemoteID, Name: place.ProfileName, Text: post.Text,
		Amount: asked.Amount, Days: asked.Days, Countries: slices.Compact(slices.Sorted(slices.Values(asked.Countries))), AgeMin: asked.AgeMin, AgeMax: asked.AgeMax,
	}
	if place.SentText != nil {
		boost.Text = *place.SentText
	}
	if place.URL != nil {
		boost.URL = *place.URL
	}
	change := drafted(ctx, account, advertising.Promote, advertising.Campaign, boost.Post, asked.Why)
	change.Boost = new(db.NewJSON(boost))

	return change, propose(ctx, account, change, func(*entered) error { return nil })
}

// publishedPlace is where a post went out, for who works for its customer.
func publishedPlace(ctx context.Context, ulid string) (*models.PostTarget, *models.Post, error) {
	place, err := tenant.Query[models.PostTarget](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	post, err := posting.Posts(ctx).WhereEq("id", place.PostID).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	if place.Status != models.PostPublished || place.RemoteID == nil || place.PostProfileID == nil {
		return nil, nil, refuse("place", "exists", "Only a post that is out, in a page that is still here, can be promoted.")
	}

	return &place, &post, nil
}

func sameCustomer(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func drafted(ctx context.Context, account *models.AdAccount, kind advertising.Kind, level advertising.Level, reference, why string) *models.AdChange {
	return &models.AdChange{
		AdAccountID: &account.ID, CustomerID: account.CustomerID, Network: account.Network, AccountName: account.Name, Currency: account.Currency,
		Kind: kind, Level: level, Reference: reference, Why: strings.TrimSpace(why),
		Status: models.AdDraft, ProposedBy: tenant.Author(ctx),
	}
}

func propose(ctx context.Context, account *models.AdAccount, change *models.AdChange, prepare func(*entered) error) error {
	_, err := ask(ctx, account, func(in *entered) (struct{}, error) {
		if err := prepare(in); err != nil {
			return struct{}{}, err
		}

		return struct{}{}, in.look(ctx, change)
	})
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		drafts, err := tenant.Query[models.AdChange](ctx).WhereEq("ad_account_id", account.ID).WhereEq("reference", change.Reference).
			WhereEq("kind", change.Kind).WhereEq("status", models.AdDraft).Get(ctx)
		if err != nil {
			return err
		}
		for i := range drafts {
			if !reflect.DeepEqual(drafts[i].Boost, change.Boost) || wanted(&drafts[i]).Creative != wanted(change).Creative {
				continue
			}
			values := foundValues(change)
			if change.Why != "" {
				values["why"] = change.Why
			}
			*change = drafts[i]

			return model.Update(ctx, change, values)
		}
		if err := tenant.Create(ctx, change); err != nil {
			return err
		}

		return audit.Record(ctx, models.AdProposed, subject(change), details(change))
	})
}

// Refresh looks again at how things are, while nobody confirmed the change.
func Refresh(ctx context.Context, change *models.AdChange) error {
	whole, err := Open(ctx, change)
	if err != nil {
		return err
	}
	if !whole.IsOpen() || whole.Account == nil {
		return nil
	}
	if _, err := ask(ctx, whole.Account, func(in *entered) (struct{}, error) { return struct{}{}, in.look(ctx, change) }); err != nil {
		return err
	}
	_, err = tenant.Query[models.AdChange](ctx).WhereEq("id", change.ID).WhereIn("status", open).Update(ctx, foundValues(change))

	return err
}

var open = []models.AdStatus{models.AdDraft, models.AdFailed}

// Discard forgets a change that nobody confirmed, or that was not made.
func Discard(ctx context.Context, change *models.AdChange) error {
	return audit.Change(ctx, models.AdDiscarded, subject(change), details(change), func(ctx context.Context) error {
		count, err := Changes(ctx).WhereEq("id", change.ID).WhereEq("status", models.AdDraft).Delete(ctx)
		if err == nil && count == 0 {
			err = isOut("Only a proposal that nobody confirmed can be discarded.")
		}

		return err
	})
}

func notReady(problems []string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.AdNotReady, "This change cannot be made now.", map[string][]string{"problems": problems})
}

// Confirm is the word of a person that a change is made. They send the digest of what was on their
// screen, and the network is asked again how things are: a yes is only worth for that.
func Confirm(ctx context.Context, change *models.AdChange, seen string) (*Whole, error) {
	if err := mustBePerson(ctx); err != nil {
		return nil, err
	}
	if !slices.Contains(open, change.Status) {
		return nil, isOut("This change was confirmed before.")
	}
	if err := Refresh(ctx, change); err != nil {
		return nil, err
	}
	var whole *Whole
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		fresh, err := Changes(ctx).WhereEq("id", change.ID).First(ctx)
		if err != nil {
			return err
		}
		*change = fresh
		if whole, err = Open(ctx, change); err != nil {
			return err
		}
		if !whole.IsOpen() {
			return isOut("This change was confirmed before.")
		}
		if whole.Account == nil || !whole.Account.Enabled {
			return notReady([]string{AccountOff})
		}
		if seen != whole.Digest {
			return api.Fail(http.StatusConflict, api.AdChanged, "Something changed after you opened this. Look at it again before you confirm.")
		}
		if len(whole.Problems) > 0 {
			return notReady(whole.Problems)
		}
		busy, err := tenant.Query[models.AdChange](ctx).WhereEq("ad_account_id", whole.Account.ID).WhereEq("reference", change.Reference).Where("id", "<>", change.ID).
			WhereIn("status", []models.AdStatus{models.AdWaiting, models.AdSending, models.AdIsUnknown}).Exists(ctx)
		if err != nil {
			return err
		}
		if busy {
			return isOut("Another change of the same thing is on its way, or nobody knows what became of it.")
		}
		now := date.Now(ctx)
		err = model.Update(ctx, change, db.Values{
			"status": models.AdWaiting, "digest": whole.Digest, "confirmed_by": tenant.UserID(ctx), "confirmed_at": now, "next_at": now,
			"attempts": 0, "looks": 0, "sent_at": nil, "done_at": nil, "error": nil, "error_reason": nil,
		})
		if err != nil {
			return err
		}

		return audit.Record(ctx, models.AdConfirmed, subject(change), details(change))
	})
	if err != nil {
		return nil, err
	}
	if _, err := queue.Dispatch(ctx, Apply{change.ID}); err != nil {
		return nil, err // the schedule finds it within a minute
	}

	return again(ctx, change)
}

// again opens a change as it is now: the queue may have finished with it.
func again(ctx context.Context, change *models.AdChange) (*Whole, error) {
	fresh, err := Changes(ctx).WhereEq("id", change.ID).First(ctx)
	if err != nil {
		return nil, err
	}

	return Open(ctx, &fresh)
}

// LookAgain asks the network once more, because a person wants to know.
func LookAgain(ctx context.Context, change *models.AdChange) (*Whole, error) {
	if err := mustBePerson(ctx); err != nil {
		return nil, err
	}
	count, err := tenant.Query[models.AdChange](ctx).WhereEq("id", change.ID).WhereEq("status", models.AdIsUnknown).WhereNull("next_at").
		Update(ctx, db.Values{"looks": len(looks) - 1, "next_at": date.Now(ctx)})
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, isOut("The network is being asked, or it is known what became of it.")
	}
	if _, err := queue.Dispatch(ctx, Apply{change.ID}); err != nil {
		return nil, err
	}

	return again(ctx, change)
}

// Resolve is what a person says of a change that the network does not say whether it made.
func Resolve(ctx context.Context, change *models.AdChange, isDone bool) (*Whole, error) {
	if err := mustBePerson(ctx); err != nil {
		return nil, err
	}
	err := audit.Change(ctx, models.AdResolved, subject(change), audit.Details{"account": change.AccountName, "isDone": isDone}, func(ctx context.Context) error {
		values := db.Values{"status": models.AdFailed, "error": NotDone, "error_reason": nil, "next_at": nil}
		if isDone {
			values = db.Values{"status": models.AdDone, "done_at": change.SentAt, "error": nil, "error_reason": nil, "next_at": nil}
		}
		count, err := tenant.Query[models.AdChange](ctx).WhereEq("id", change.ID).WhereEq("status", models.AdIsUnknown).Update(ctx, values)
		if err == nil && count == 0 {
			err = isOut("It is known what became of it.")
		}

		return err
	})
	if err != nil {
		return nil, err
	}

	return again(ctx, change)
}
