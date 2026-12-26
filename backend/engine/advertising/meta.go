package advertising

import (
	"cmp"
	"context"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/connector"
	"app/engine/ordered"
)

// whole are the currencies that the network counts without parts.
// https://developers.facebook.com/docs/marketing-api/currencies
var whole = []string{"CLP", "COP", "CRC", "HUF", "ISK", "IDR", "JPY", "KRW", "PYG", "TWD", "VND"}

// Only what can still be turned on or off. The others are in the archive or deleted.
const changeable = `["ACTIVE","PAUSED","IN_PROCESS","WITH_ISSUES"]`

// mostThings is how many campaigns, ads or creatives are offered to choose from.
const mostThings = 500

var numeric = regexp.MustCompile(`^[0-9]{1,40}$`)

const (
	ofCampaign = "id,account_id,name,status,effective_status,daily_budget,lifetime_budget,budget_remaining"
	ofSet      = "status,daily_budget,lifetime_budget,budget_remaining"
	ofAd       = "id,account_id,name,status,effective_status,creative{id,name},campaign{" + ofCampaign + "},adset{" + ofSet + "}"
)

// https://developers.facebook.com/docs/marketing-api/reference/ad-campaign-group
var meta = &Network{
	Name: "meta_ads", Title: "Meta Ads", Docs: "https://developers.facebook.com/docs/marketing-api/overview/authorization",
	Login: connector.MetaLogin("meta_ads_changes", "ads_management"),
	Limit: []connector.Limit{{Requests: 60, Per: time.Minute}}, Approval: true,
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.MetaIdentity(ctx, s, []string{"ads_management"})
	},
	accounts: func(ctx context.Context, s *connector.Session) ([]Account, error) {
		return gathered(ctx, s, "/me/adaccounts", url.Values{"fields": {"account_id,name,currency,timezone_name"}}, math.MaxInt, func(one any) Account {
			return Account{ID: text(one, "account_id"), Name: cmp.Or(text(one, "name"), text(one, "account_id")), Currency: text(one, "currency"), Timezone: text(one, "timezone_name")}
		})
	},
	spent: func(ctx context.Context, s *connector.Session, account string) (Money, error) {
		answer, err := s.Ask(ctx, connector.MetaCall(s, "/act_"+account+"/insights", "", url.Values{"fields": {"spend"}, "date_preset": {"this_month"}}))
		if err != nil {
			return 0, err
		}
		rows, ok := connector.List(answer, "data")
		switch {
		case !ok || len(rows) > 1:
			return 0, connector.Fail(connector.Unexpected, "spend")
		case len(rows) == 0:
			return 0, nil // nothing ran in this month
		}
		spent, err := strconv.ParseFloat(text(rows[0], "spend"), 64)
		if err != nil || spent < 0 || spent > 1e12 {
			return 0, connector.Fail(connector.Unexpected, "spend")
		}

		return Money(math.Round(spent * 100)), nil
	},
	campaigns: func(ctx context.Context, s *connector.Session, account *Account) ([]Thing, error) {
		return gathered(ctx, s, "/act_"+account.ID+"/campaigns", url.Values{"fields": {ofCampaign}, "effective_status": {changeable}}, mostThings, func(one any) Thing {
			return *campaignOf(one, account)
		})
	},
	ads: func(ctx context.Context, s *connector.Session, account *Account, campaign string) ([]Thing, error) {
		if !numeric.MatchString(campaign) {
			return nil, connector.Fail(connector.Missing, "campaign")
		}
		found, err := gathered(ctx, s, "/"+campaign+"/ads", url.Values{"fields": {ofAd}}, mostThings, func(one any) Thing { return *adOf(one, account) })

		return slices.DeleteFunc(found, func(ad Thing) bool { return ad.Account != account.ID }), err
	},
	creatives: func(ctx context.Context, s *connector.Session, account string) ([]Creative, error) {
		found, err := gathered(ctx, s, "/act_"+account+"/adcreatives", url.Values{"fields": {"id,name,title,body,status"}}, mostThings, func(one any) Creative {
			if text(one, "status") == "DELETED" {
				return Creative{}
			}

			return Creative{ID: text(one, "id"), Name: cmp.Or(text(one, "name"), text(one, "title"), text(one, "id")), Text: text(one, "body")}
		})

		return slices.DeleteFunc(found, func(one Creative) bool { return one.ID == "" }), err
	},
	read: func(ctx context.Context, s *connector.Session, account *Account, level Level, id string) (*Thing, error) {
		if !numeric.MatchString(id) {
			return nil, connector.Fail(connector.Missing, "id")
		}
		fields := ofCampaign
		if level == Ad {
			fields = ofAd
		}
		one, err := s.Ask(ctx, connector.MetaCall(s, "/"+id, "", url.Values{"fields": {fields}}))
		if err != nil {
			return nil, err
		}
		if level == Ad {
			return adOf(one, account), nil
		}
		found := campaignOf(one, account)
		if found.Account != account.ID || found.Daily > 0 || found.Left > 0 {
			return found, nil
		}
		// The budget is in the ad sets. The ones that are off stay off when the campaign is turned on.
		sets, err := gathered(ctx, s, "/"+id+"/adsets", url.Values{"fields": {ofSet}}, math.MaxInt, func(one any) Thing {
			daily, left := budgetOf(one, account)

			return Thing{On: text(one, "status") == "ACTIVE", Daily: daily, Left: left}
		})
		if err != nil {
			return nil, err
		}
		for _, set := range sets {
			if set.On {
				found.Daily += set.Daily
				found.Left += set.Left
			}
		}

		return found, nil
	},
	send: func(ctx context.Context, s *connector.Session, change *Change) error {
		if !numeric.MatchString(change.ID) || !Fits(change.Kind, change.Level) {
			return connector.Fail(connector.Refused, "change")
		}
		call := connector.MetaCall(s, "/"+change.ID, "", nil)
		switch change.Kind {
		case Pause:
			call.Form = url.Values{"status": {"PAUSED"}}
		case Resume:
			call.Form = url.Values{"status": {"ACTIVE"}}
		case Replace:
			if !numeric.MatchString(change.Creative) {
				return connector.Fail(connector.Refused, "creative")
			}
			call.Form = url.Values{"creative": {`{"creative_id":"` + change.Creative + `"}`}}
		}
		answer, err := s.Once(ctx, call)
		if err != nil {
			return err
		}
		said, err := ordered.Decode(answer.Body)
		if err != nil || text(said, "success") != "true" {
			return connector.Fail(connector.Unexpected, "success")
		}

		return nil
	},
}

func text(record any, path string) string { return connector.Plain(connector.At(record, path)) }

// gathered reads the pages of a list, up to a number of records.
func gathered[T any](ctx context.Context, s *connector.Session, path string, query url.Values, most int, of func(record any) T) ([]T, error) {
	query.Set("limit", "100")
	found := []T{}
	_, err := s.Each(ctx, connector.MetaCall(s, path, "", query), "data", connector.Paging{Kind: connector.ByCursor, Param: "after", Next: "paging.cursors.after"}, "", func(page any, records []any) (bool, error) {
		for _, record := range records {
			found = append(found, of(record))
		}

		return connector.At(page, "paging.next") != nil && len(found) < most, nil
	})

	return found, err
}

func campaignOf(one any, account *Account) *Thing {
	daily, left := budgetOf(one, account)

	return &Thing{
		Level: Campaign, ID: text(one, "id"), Name: text(one, "name"), Account: text(one, "account_id"), CampaignID: text(one, "id"), CampaignName: text(one, "name"),
		On: text(one, "status") == "ACTIVE", State: strings.ToLower(text(one, "effective_status")), Daily: daily, Left: left,
	}
}

// adOf has the budget that the ad spends from, which it may share with others.
func adOf(one any, account *Account) *Thing {
	campaign := campaignOf(connector.At(one, "campaign"), account)
	if campaign.Daily == 0 && campaign.Left == 0 {
		campaign.Daily, campaign.Left = budgetOf(connector.At(one, "adset"), account)
	}

	return &Thing{
		Level: Ad, ID: text(one, "id"), Name: text(one, "name"), Account: text(one, "account_id"), CampaignID: campaign.ID, CampaignName: campaign.Name,
		On: text(one, "status") == "ACTIVE", State: strings.ToLower(text(one, "effective_status")), Daily: campaign.Daily, Left: campaign.Left,
		CreativeID: text(one, "creative.id"), CreativeName: cmp.Or(text(one, "creative.name"), text(one, "creative.id")),
	}
}

// budgetOf reads one budget: by the day, or for all of its time.
func budgetOf(one any, account *Account) (daily, left Money) {
	amount := func(path string) Money {
		n, err := strconv.ParseInt(text(one, path), 10, 64)
		if err != nil || n < 0 || n > 1e14 {
			return 0
		}
		if slices.Contains(whole, account.Currency) {
			n *= 100
		}

		return Money(n)
	}
	if amount("lifetime_budget") > 0 {
		return 0, amount("budget_remaining")
	}

	return amount("daily_budget"), 0
}
