package adhealth

import "app/engine/advertising"

// rule looks for one thing that is wrong, or says why it could not look.
type rule struct {
	code string
	look func(*check) (found []Finding, skipped string)
}

// Codes are the names of the rules, in the order that they are looked at.
func Codes() []string {
	codes := make([]string, len(rules))
	for i, rule := range rules {
		codes[i] = rule.code
	}

	return codes
}

// Fix is the change of the ads that may mend what a rule found, or empty when somebody has to look first.
// It is only proposed: a person confirms it.
func Fix(code string) advertising.Kind {
	switch code {
	case "no_ads_running":
		return advertising.Resume
	case "campaign_without_results", "campaign_costs_more":
		return advertising.Pause
	case "click_rate_fell":
		return advertising.Replace
	}

	return ""
}

// The names of the figures.
const (
	Spend          = "spend"
	SpendWeek      = "spend_week"
	SpendUsual     = "spend_usual"
	Results        = "results"
	ResultsBefore  = "results_before"
	ResultsWeek    = "results_week"
	Cost           = "cost_per_result"
	CostBefore     = "cost_per_result_before"
	CostOfAll      = "cost_per_result_of_account"
	ClickRate      = "click_rate"
	ClickRateWas   = "click_rate_before"
	ClickCost      = "cost_per_click"
	ClickCostWas   = "cost_per_click_before"
	Value          = "value"
	DaysWithoutAds = "days_without_ads"
)

var rules = []rule{
	{"no_ads_running", noAds},
	{"results_not_measured", notMeasured},
	{"results_stopped", resultsStopped},
	{"campaign_without_results", withoutResults},
	{"cost_per_result_rose", costRose},
	{"campaign_costs_more", costsMore},
	{"cost_per_click_rose", clickCostRose},
	{"click_rate_fell", clickRateFell},
	{"sells_less_than_it_spends", losesMoney},
	{"spend_jumped", spendJumped},
}

// enough is how many results make a cost that is not chance.
const enough = 10

// seen is how many impressions make a rate of clicks that is not chance.
const seen = 5000

// noAds is for an account that used to spend, and stopped.
func noAds(c *check) ([]Finding, string) {
	const quiet = 3

	if c.last(c.Days, quiet, 0).Spend > 0 {
		return nil, ""
	}
	days := quiet
	for days < span && c.last(c.Days, 1, days).Spend == 0 {
		days++
	}

	return []Finding{{Severity: High, Evidence: []Figure{
		{DaysWithoutAds, float64(days), Count}, {Spend, c.now.Spend, Money},
	}}}, ""
}

// wantsResults tells whether any campaign is after results.
func (c *check) wantsResults() bool {
	if len(c.Campaigns) == 0 {
		return true
	}
	for _, campaign := range c.running() {
		if campaign.forResults() {
			return true
		}
	}

	return false
}

func notMeasured(c *check) ([]Finding, string) {
	if !c.HasResults {
		return nil, NotGiven
	}
	if c.now.Results+c.before.Results > 0 || !c.wantsResults() {
		return nil, ""
	}

	return []Finding{{Severity: Medium, Evidence: []Figure{{Spend, c.now.Spend, Money}, {Results, 0, Count}}}}, ""
}

// resultsStopped is what happens when a tag is taken out of a site: the ads go on, and nothing arrives.
func resultsStopped(c *check) ([]Finding, string) {
	if !c.HasResults {
		return nil, NotGiven
	}
	week, earlier := c.last(c.Days, 7, 0), c.last(c.Days, 21, 7)
	if earlier.Results < enough {
		return nil, FewData
	}
	if week.Results > 0 || week.Spend < earlier.Spend/6 { // half of a usual week
		return nil, ""
	}

	return []Finding{{Severity: High, Since: c.day(6), Until: c.Until, Evidence: []Figure{
		{SpendWeek, week.Spend, Money}, {ResultsWeek, 0, Count}, {ResultsBefore, earlier.Results, Count},
	}}}, ""
}

// withoutResults is for a campaign that already spent what three results of the account cost.
func withoutResults(c *check) ([]Finding, string) {
	if !c.HasResults || c.Campaigns == nil {
		return nil, NotGiven
	}
	if c.now.Results < enough {
		return nil, FewData
	}
	cost := c.now.Spend / c.now.Results
	var found []Finding
	for _, campaign := range c.running() {
		now := c.last(campaign.Days, span, 0)
		if now.Results > 0 || now.Spend < 3*cost || !campaign.forResults() {
			continue
		}
		found = append(found, Finding{Severity: High, Campaign: campaign, Evidence: []Figure{
			{Spend, now.Spend, Money}, {Results, 0, Count}, {CostOfAll, cost, Money},
		}})
	}

	return found, ""
}

func costRose(c *check) ([]Finding, string) {
	if !c.HasResults {
		return nil, NotGiven
	}
	if c.now.Results < enough || c.before.Results < enough {
		return nil, FewData
	}
	now, before := c.now.Spend/c.now.Results, c.before.Spend/c.before.Results
	severity := Medium
	switch {
	case before == 0 || now < 1.3*before:
		return nil, ""
	case now >= 1.6*before:
		severity = High
	}

	return []Finding{{Severity: severity, Evidence: []Figure{{Cost, now, Money}, {CostBefore, before, Money}, {Results, c.now.Results, Count}}}}, ""
}

// costsMore is for a campaign whose results cost twice the ones of the account, and that is not small.
func costsMore(c *check) ([]Finding, string) {
	if !c.HasResults || c.Campaigns == nil {
		return nil, NotGiven
	}
	if c.now.Results < enough {
		return nil, FewData
	}
	cost := c.now.Spend / c.now.Results
	var found []Finding
	for _, campaign := range c.running() {
		now := c.last(campaign.Days, span, 0)
		if now.Results < enough/2 || now.Spend < c.now.Spend/10 || now.Spend/now.Results < 2*cost || !campaign.forResults() {
			continue
		}
		found = append(found, Finding{Severity: Medium, Campaign: campaign, Evidence: []Figure{
			{Cost, now.Spend / now.Results, Money}, {CostOfAll, cost, Money}, {Spend, now.Spend, Money},
		}})
	}

	return found, ""
}

// clickCostRose is only for an account without results: with them, what a result costs says it better.
func clickCostRose(c *check) ([]Finding, string) {
	if c.now.Results+c.before.Results > 0 {
		return nil, ""
	}
	if c.now.Clicks < 100 || c.before.Clicks < 100 {
		return nil, FewData
	}
	now, before := c.now.Spend/c.now.Clicks, c.before.Spend/c.before.Clicks
	if before == 0 || now < 1.4*before {
		return nil, ""
	}

	return []Finding{{Severity: Medium, Evidence: []Figure{{ClickCost, now, Money}, {ClickCostWas, before, Money}}}}, ""
}

// clickRateFell is for a campaign that people got used to.
func clickRateFell(c *check) ([]Finding, string) {
	if c.Campaigns == nil {
		return nil, NotGiven
	}
	var found []Finding
	compared := false
	for _, campaign := range c.running() {
		now, before := c.last(campaign.Days, span/2, 0), c.last(campaign.Days, span/2, span/2)
		if now.Impressions < seen || before.Impressions < seen {
			continue
		}
		compared = true
		rate, was := over(now.Clicks, now.Impressions), over(before.Clicks, before.Impressions)
		if was == 0 || rate > 0.7*was || c.last(campaign.Days, span, 0).Spend < c.now.Spend/10 {
			continue
		}
		found = append(found, Finding{Severity: Low, Campaign: campaign, Since: c.day(span/2 - 1), Until: c.Until, Evidence: []Figure{
			{ClickRate, rate, Percent}, {ClickRateWas, was, Percent},
		}})
	}
	if !compared {
		return nil, FewData
	}

	return found, ""
}

func losesMoney(c *check) ([]Finding, string) {
	if !c.HasValue {
		return nil, NotGiven
	}
	// Without any value, nobody sends the ones of the sales.
	if c.now.Value == 0 || c.now.Results < enough {
		return nil, FewData
	}
	if c.now.Value >= c.now.Spend {
		return nil, ""
	}

	return []Finding{{Severity: Medium, Evidence: []Figure{{Spend, c.now.Spend, Money}, {Value, c.now.Value, Money}, {Results, c.now.Results, Count}}}}, ""
}

func spendJumped(c *check) ([]Finding, string) {
	if !c.isOld(span) {
		return nil, FewData
	}
	week, usual := c.last(c.Days, 7, 0).Spend, c.last(c.Days, 21, 7).Spend/3
	if usual == 0 || week < 1.5*usual {
		return nil, ""
	}

	return []Finding{{Severity: Low, Since: c.day(6), Until: c.Until, Evidence: []Figure{{SpendWeek, week, Money}, {SpendUsual, usual, Money}}}}, ""
}
