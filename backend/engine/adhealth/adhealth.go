// Package adhealth gives a grade to an ad account by rules that anybody can check. Each thing that it
// finds has the numbers that caused it, how many points it takes away and what to do. No language model
// takes part in it, so the same numbers always give the same grade.
package adhealth

import (
	"slices"
	"strings"
	"time"
)

const (
	// span is how many days are judged, against as many before them. Four whole weeks have the same
	// weekends.
	span = 28
	// Reads is how many days of numbers a check needs.
	Reads = 2 * span
	// fewest is how many days there must be to say anything.
	fewest = 14
	// mostOfRule is what one rule takes away at most, however many campaigns it finds.
	mostOfRule = 30
)

// Numbers are the ones of a day or of a period. Results are what the account is after: conversions, or
// leads and purchases.
type Numbers struct {
	Spend, Impressions, Clicks, Results, Value float64
}

func (n *Numbers) add(other Numbers) {
	n.Spend += other.Spend
	n.Impressions += other.Impressions
	n.Clicks += other.Clicks
	n.Results += other.Results
	n.Value += other.Value
}

// Days are numbers by the day, as 2026-01-31. A day without ads is not there.
type Days map[string]Numbers

type Campaign struct {
	ID, Name string
	// Objective is in the words of the network, or empty when it does not say.
	Objective string
	Days      Days
}

// Account is what a network counted.
type Account struct {
	Until time.Time // the last day whose numbers are whole
	Days  Days
	// Campaigns is nil when they are not read.
	Campaigns []Campaign
	// HasResults and HasValue tell whether the network counts them.
	HasResults, HasValue bool
}

type Severity string

const (
	High   Severity = "high"
	Medium Severity = "medium"
	Low    Severity = "low"
)

var points = map[Severity]int{High: 25, Medium: 12, Low: 5}

type Unit string

const (
	Money   Unit = "money"
	Count   Unit = "count"
	Percent Unit = "percent" // 0.5 is 50%
)

// Figure is a number that a finding stands on.
type Figure struct {
	Name  string
	Value float64
	Unit  Unit
}

// Finding is something that is wrong.
type Finding struct {
	Code     string
	Severity Severity
	// Points is what it took away from the score.
	Points int
	// Campaign is nil for the whole account.
	Campaign     *Campaign
	Evidence     []Figure
	Since, Until time.Time // the days that Evidence is about
}

// Why a rule did not look at the account.
const (
	NotGiven = "not_given" // the network does not have the numbers, or they are not read
	FewData  = "few_data"  // there is too little to compare
)

type Skipped struct{ Code, Reason string }

type Report struct {
	// Score goes from 0 to 100. It is nil when there is too little to judge, which is not a zero.
	Score        *int
	Since, Until time.Time
	Findings     []Finding // what takes more points away first
	Checked      []string
	Skipped      []Skipped
}

// Grade is the score in a word, or empty without one.
func (r *Report) Grade() string {
	switch {
	case r.Score == nil:
		return ""
	case *r.Score >= 80:
		return "good"
	case *r.Score >= 50:
		return "fair"
	}

	return "poor"
}

// Check looks at the last four weeks of an account.
func Check(account *Account) *Report {
	c := &check{Account: account}
	c.now, c.before = c.last(account.Days, span, 0), c.last(account.Days, span, span)
	report := &Report{Since: c.day(span - 1), Until: account.Until}
	if c.now.Spend == 0 || !c.isOld(fewest) {
		for _, rule := range rules {
			report.Skipped = append(report.Skipped, Skipped{rule.code, FewData})
		}

		return report
	}
	score := 100
	for _, rule := range rules {
		found, skipped := rule.look(c)
		if skipped != "" {
			report.Skipped = append(report.Skipped, Skipped{rule.code, skipped})

			continue
		}
		report.Checked = append(report.Checked, rule.code)
		slices.SortStableFunc(found, func(a, b Finding) int { return points[b.Severity] - points[a.Severity] })
		left := mostOfRule
		for _, one := range found {
			one.Code, one.Points = rule.code, min(left, points[one.Severity])
			if one.Until.IsZero() {
				one.Since, one.Until = report.Since, report.Until
			}
			left -= one.Points
			score -= one.Points
			report.Findings = append(report.Findings, one)
		}
	}
	slices.SortStableFunc(report.Findings, func(a, b Finding) int { return points[b.Severity] - points[a.Severity] })
	report.Score = new(max(0, score))

	return report
}

type check struct {
	*Account
	now, before Numbers // the four weeks, and the ones before
}

// day is some days before the last one.
func (c *check) day(ago int) time.Time { return c.Until.AddDate(0, 0, -ago) }

// last adds up some days, which end a number of days before the last one.
func (c *check) last(days Days, count, ago int) Numbers {
	var sum Numbers
	for i := range count {
		sum.add(days[c.day(ago+i).Format(time.DateOnly)])
	}

	return sum
}

// isOld tells whether the account had ads that many days ago, or before.
func (c *check) isOld(days int) bool {
	first := c.day(days - 1).Format(time.DateOnly)
	for day, numbers := range c.Days {
		if day <= first && numbers.Spend > 0 {
			return true
		}
	}

	return false
}

// running are the campaigns that spent in the last week. One that somebody already stopped has nothing
// to be done about.
func (c *check) running() []*Campaign {
	var found []*Campaign
	for i := range c.Campaigns {
		if c.last(c.Campaigns[i].Days, 7, 0).Spend > 0 {
			found = append(found, &c.Campaigns[i])
		}
	}

	return found
}

// forResults is false for a campaign that is only after being seen, by what the network calls its
// objective. One without an objective is after results.
func (c *Campaign) forResults() bool {
	objective := strings.ToUpper(c.Objective)

	return !slices.ContainsFunc([]string{"AWARENESS", "REACH", "TRAFFIC", "ENGAGEMENT", "VIDEO", "VIEW", "VISIT", "CONSIDERATION"}, func(word string) bool {
		return strings.Contains(objective, word)
	})
}

// over is a division that has an answer for nothing.
func over(part, whole float64) float64 {
	if whole == 0 {
		return 0
	}

	return part / whole
}
