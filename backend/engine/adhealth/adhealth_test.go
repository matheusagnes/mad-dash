package adhealth

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var until = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

// even has the same numbers in each day, from some days ago to others.
func even(from, to int, each Numbers) Days {
	days := Days{}
	for ago := from; ago >= to; ago-- {
		days[until.AddDate(0, 0, -ago).Format(time.DateOnly)] = each
	}

	return days
}

func (d Days) with(other Days) Days {
	for day, numbers := range other {
		d[day] = numbers
	}

	return d
}

func codes(report *Report) string {
	var found []string
	for _, finding := range report.Findings {
		name := finding.Code
		if finding.Campaign != nil {
			name += "/" + finding.Campaign.ID
		}
		found = append(found, name)
	}

	return strings.Join(found, " ")
}

func TestWhatEachRuleFinds(t *testing.T) {
	usual := Numbers{Spend: 100, Impressions: 10000, Clicks: 200, Results: 5, Value: 300}
	none := usual
	none.Results, none.Value = 0, 0
	account := func(days Days, campaigns ...Campaign) *Account {
		return &Account{Until: until, Days: days, Campaigns: campaigns, HasResults: true, HasValue: true}
	}
	change := func(how func(*Numbers)) Numbers {
		changed := usual
		how(&changed)

		return changed
	}
	small := Campaign{ID: "small", Days: even(55, 0, Numbers{Spend: 3, Impressions: 100, Clicks: 1})}
	for name, one := range map[string]struct {
		account *Account
		found   string
		score   int
	}{
		"all is well":           {account(even(55, 0, usual)), "", 100},
		"it stopped":            {account(even(55, 3, usual)), "no_ads_running", 75},
		"two days without ads":  {account(even(55, 2, usual)), "", 100},
		"no results ever":       {account(even(55, 0, none)), "results_not_measured", 88},
		"only to be seen":       {account(even(55, 0, none), Campaign{ID: "a", Objective: "OUTCOME_AWARENESS", Days: even(55, 0, none)}), "", 100},
		"the tag is gone":       {account(even(55, 7, usual).with(even(6, 0, none))), "results_stopped cost_per_result_rose", 63},
		"it got expensive":      {account(even(55, 28, usual).with(even(27, 0, change(func(n *Numbers) { n.Spend = 140 })))), "cost_per_result_rose", 88},
		"it got very expensive": {account(even(55, 28, usual).with(even(27, 0, change(func(n *Numbers) { n.Spend = 160 })))), "cost_per_result_rose", 75},
		"it sells little":       {account(even(55, 0, change(func(n *Numbers) { n.Value = 99 }))), "sells_less_than_it_spends", 88},
		"it spends more":        {account(even(55, 7, usual).with(even(6, 0, change(func(n *Numbers) { n.Spend, n.Results = 150, 7.5 })))), "spend_jumped", 95},
		"a campaign for nothing": {
			account(even(55, 0, usual), Campaign{ID: "a", Days: even(55, 0, change(func(n *Numbers) { n.Spend, n.Results = 10, 0 }))}, small),
			"campaign_without_results/a campaign_without_results/small", 70, // 84 is more than 3 × 20 too
		},
		"one that somebody paused": {
			account(even(55, 0, usual), Campaign{ID: "a", Days: even(55, 7, change(func(n *Numbers) { n.Spend, n.Results = 10, 0 }))}), "", 100,
		},
		"a dear campaign": {
			account(even(55, 0, usual), Campaign{ID: "a", Days: even(55, 0, change(func(n *Numbers) { n.Spend, n.Results = 40, 1 }))}), "campaign_costs_more/a", 88,
		},
		"people got used to it": {
			account(even(55, 0, usual), Campaign{ID: "a", Days: even(27, 14, usual).with(even(13, 0, change(func(n *Numbers) { n.Clicks = 100 })))}), "click_rate_fell/a", 95,
		},
	} {
		report := Check(one.account)
		if report.Score == nil || *report.Score != one.score || codes(report) != one.found {
			t.Errorf("%s: %q %v, and not %q %d", name, codes(report), report.Score, one.found, one.score)
		}
	}

	// Without results, what a click costs is what there is to compare.
	clicks := account(even(55, 28, none).with(even(27, 0, Numbers{Spend: 150, Impressions: 10000, Clicks: 200})))
	clicks.HasResults, clicks.HasValue = false, false
	report := Check(clicks)
	if codes(report) != "cost_per_click_rose" || !slices.Contains(report.Skipped, Skipped{"cost_per_result_rose", NotGiven}) || slices.Contains(report.Checked, "cost_per_result_rose") {
		t.Errorf("%+v", report)
	}
}

// Many campaigns with the same problem are one problem.
func TestARuleTakesAwayOnlySoMuch(t *testing.T) {
	usual := Numbers{Spend: 100, Impressions: 10000, Clicks: 200, Results: 5}
	account := &Account{Until: until, Days: even(55, 0, usual), HasResults: true}
	for _, id := range []string{"a", "b", "c", "d"} {
		account.Campaigns = append(account.Campaigns, Campaign{ID: id, Days: even(55, 0, Numbers{Spend: 20})})
	}
	report := Check(account)
	taken := 0
	for _, finding := range report.Findings {
		taken += finding.Points
	}
	if len(report.Findings) != 4 || taken != mostOfRule || *report.Score != 100-mostOfRule {
		t.Errorf("%d findings, %d points, %d", len(report.Findings), taken, *report.Score)
	}
}

func TestTooLittleIsNotAZero(t *testing.T) {
	for name, days := range map[string]Days{
		"nothing": nil, "a week": even(6, 0, Numbers{Spend: 10}), "long ago": even(55, 28, Numbers{Spend: 10}),
	} {
		if report := Check(&Account{Until: until, Days: days, HasResults: true}); report.Score != nil || report.Grade() != "" || len(report.Findings) > 0 || len(report.Skipped) != len(rules) {
			t.Errorf("%s: %+v", name, report)
		}
	}
}

func TestEverythingIsSaidInFourLanguages(t *testing.T) {
	for _, language := range []string{"en", "pt-BR", "es", "fr"} {
		for _, code := range Codes() {
			if Title(code, language) == "" || Advice(code, language) == "" || Looks(code, language) == "" {
				t.Errorf("%s has no words in %s", code, language)
			}
		}
		for name, label := range figures {
			if label.in(language) == "" {
				t.Errorf("%s has no words in %s", name, language)
			}
		}
	}
	finding := Finding{Evidence: []Figure{{Spend, 1234.5, Money}, {Results, 0, Count}, {ClickRate, 0.0123, Percent}}}
	if got := finding.Sentence("pt-BR", "BRL"); got != "Investimento: R$\u00a01.234,50 · Resultados: 0 · Cliques por impressão em 14 dias: 1,23%" {
		t.Error(got)
	}
	if got := finding.Sentence("en", ""); !strings.HasPrefix(got, "Spend: 1,234.50 · ") {
		t.Error(got)
	}
}
