package tools

import (
	"encoding/json/jsontext"
	"net/url"

	"go.laravel.com/web"

	"app/access"
	"app/engine/advertising"
	"app/handlers/ads"
	"app/models"
)

// advertised has the tools about changing ads. They end in a proposal: there is none that confirms one,
// or that says what became of it, and there must never be one.
var advertised = []Tool{{
	Name: "list_ads",
	Description: "The ads that can be changed from here. Without arguments, the ad accounts, with the most that each may spend in a month. " +
		"With accountUlid, its campaigns as the network has them now: whether each is on, and its budget. With campaignId too, the ads of that campaign and the creative of each.",
	Minimum:   models.Editor,
	Arguments: []Argument{{Name: "accountUlid", Type: text}, {Name: "campaignId", Type: text}},
	run: func(c *call) (any, error) {
		if c.text("accountUlid") == "" {
			found, err := c.send(c, request{handler: ads.IndexAccounts})

			return map[string]jsontext.Value{"accounts": found.Data}, err
		}
		query, what := url.Values{}, "campaigns"
		if campaign := c.text("campaignId"); campaign != "" {
			query.Set("campaign", campaign)
			what = "ads"
		}

		return c.given(what, request{handler: ads.IndexCampaigns, limits: asksAds, path: c.adAccount(), query: query})
	},
}, {
	Name:        "list_ad_creatives",
	Description: "What the ads of an account may show: the creatives that it already has. None is made here.",
	Minimum:     models.Editor,
	Arguments:   []Argument{account},
	run: func(c *call) (any, error) {
		return c.given("creatives", request{handler: ads.IndexCreatives, limits: asksAds, path: c.adAccount()})
	},
}, {
	Name: "propose_ad_change",
	Description: "Propose to pause a campaign or an ad, to turn it on again, or to put another creative in an ad. It changes NOTHING at the network: a person opens the proposal in the studio, " +
		"looks at how it is, how it will be and what it may spend, and confirms it there. You cannot do that for them. Say so when you finish, and never say that the ad was changed.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		account, {Name: "kind", Type: text, Required: true, Enum: names(advertising.Kinds)}, {Name: "level", Type: text, Required: true, Enum: names(advertising.Levels)},
		{Name: "id", Type: text, Required: true, Description: "Of the campaign or of the ad, as list_ads gives it."},
		{Name: "creativeId", Type: text, Description: "Only for the kind creative, which is only for an ad."},
		{Name: "why", Type: text, Description: "The reason in a sentence, with its numbers. The person reads it."},
	},
	run: func(c *call) (any, error) {
		return c.given("change", request{handler: ads.Store, limits: asksAds, body: c.only("accountUlid", "kind", "level", "id", "creativeId", "why")})
	},
}, {
	Name: "propose_ad_boost",
	Description: "Propose to spend money on a post that is out, so that more people see it. It spends NOTHING: a person opens the proposal in the studio, looks at the account, the amount, the days and who sees it, " +
		"and confirms it there. You cannot do that for them. Say so when you finish, and never say that the post is being promoted. It is not for posts about credit, jobs, housing, elections or politics.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		account, {Name: "place", Type: text, Required: true, Description: "The ulid of one of the places of a published post, as get_post gives it. Facebook or Instagram."},
		{Name: "amount", Type: number, Required: true, Description: "For all of the days together, in the currency of the account."},
		{Name: "days", Type: integer, Required: true, Description: "From 1 to 30."},
		{Name: "countries", Type: list, Required: true, Description: "Codes of two letters, such as BR."},
		{Name: "ageMin", Type: integer, Description: "From 18, which is also what is used without it."}, {Name: "ageMax", Type: integer, Description: "Up to 65, which means 65 or more."},
		{Name: "why", Type: text, Description: "The reason in a sentence, with its numbers. The person reads it."},
	},
	run: func(c *call) (any, error) {
		return c.given("change", request{handler: ads.StoreBoost, limits: asksAds, body: c.only("accountUlid", "place", "amount", "days", "countries", "ageMin", "ageMax", "why")})
	},
}, {
	Name:        "list_ad_changes",
	Description: "The changes of the ads that were proposed and made, the newest first, with who confirmed each one and what became of it.",
	Minimum:     models.Editor,
	Arguments:   append([]Argument{{Name: "status", Type: text, Enum: names(models.AdStatuses)}}, paged...),
	run: func(c *call) (any, error) {
		query := url.Values{}
		if status := c.text("status"); status != "" {
			query.Set("status", status)
		}

		return c.index("changes", ads.Index, query, pick("ulid", "accountName", "customer", "kind", "status", "found", "creative", "boost", "why", "error", "confirmedBy", "doneAt"))
	},
}}

var asksAds = []web.Middleware{access.ThrottleAds{}}

func (c *call) adAccount() map[string]string {
	return map[string]string{"account": c.text("accountUlid")}
}
