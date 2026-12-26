package connectors

import (
	"context"
	"iter"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/engine/adhealth"
	"app/engine/connector"
	"app/models"
	"app/services"
	"app/tenant"
	"app/uploads"
)

// The columns of the networks that adhealth reads. What an account is after is in the first of the two lists
// that has anything in the period: a network that counts conversions counts leads and purchases in them.
var (
	conversions = []string{"conversions"}
	sales       = []string{"leads", "purchases"}
	worth       = []string{"conversion_value", "purchase_value"}
	measured    = slices.Concat([]string{"spend", "impressions", "clicks"}, worth, conversions, sales)
)

// Health judges an ad account by the days that were read. Everybody gets the same answer until the next
// reading, the cards included.
func Health(ctx context.Context, account *models.ConnectorAccount) (*adhealth.Report, error) {
	described, err := Described(account)
	if err != nil {
		return nil, err
	}
	if _, ok := described[connector.Health]; !ok {
		return nil, api.NotFound()
	}
	tables, err := TablesOf(ctx, account.ID)
	if err != nil {
		return nil, err
	}
	// A table that is not read any more has old numbers.
	read := map[string]*models.ConnectorTable{}
	for i := range tables {
		if tables[i].Enabled && tables[i].SyncedAt != nil {
			read[tables[i].Stream] = &tables[i]
		}
	}
	totals := read["totals"]
	if totals == nil || totals.Mark == nil {
		return adhealth.Check(&adhealth.Account{Until: dayOf(date.Now(ctx).In(engineOf(account).Zone())).AddDate(0, 0, -1)}), nil
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", account.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}
	judged := &adhealth.Account{Until: totals.Mark.UTC().AddDate(0, 0, -described["totals"].Settles)}
	store := &uploads.Store{Databases: services.From(ctx).Databases}
	ask := func(asked uploads.Summary) ([]uploads.Total, error) {
		asked.Of = map[string]string{accountID: account.Reference}

		return store.Summarize(ctx, &source, &asked)
	}
	period := &uploads.Period{Column: "date", From: connector.Day(judged.Until.AddDate(0, 0, 1-adhealth.Reads)), To: connector.Day(judged.Until.AddDate(0, 0, 1))}

	days, err := ask(uploads.Summary{Table: totals.Name, By: []string{"date"}, Sums: measured, Period: period})
	if err != nil {
		return nil, err
	}
	results := resultsIn(days)
	judged.Days = adhealth.Days{}
	for _, day := range days {
		judged.Days[day.Texts[0]] = numbersOf(day, results)
	}
	judged.HasResults, judged.HasValue = isGiven(days, slices.Concat(conversions, sales)), isGiven(days, worth)

	byDay := read["by_campaign"]
	if byDay == nil {
		byDay = read["performance"]
	}
	if byDay == nil {
		return adhealth.Check(judged), nil
	}
	objectives := map[string]string{}
	if list := read["campaigns"]; list != nil {
		found, err := ask(uploads.Summary{Table: list.Name, By: []string{"campaign_id"}, Tags: []string{"objective"}})
		if err != nil {
			return nil, err
		}
		for _, one := range found {
			objectives[one.Texts[0]] = one.Texts[1]
		}
	}
	rows, err := ask(uploads.Summary{Table: byDay.Name, By: []string{"campaign_id", "date"}, Tags: []string{"campaign", "objective"}, Sums: measured, Period: period})
	if err != nil {
		return nil, err
	}
	judged.Campaigns = []adhealth.Campaign{}
	at := map[string]int{}
	for _, row := range rows {
		id := row.Texts[0]
		if _, ok := at[id]; !ok {
			at[id] = len(judged.Campaigns)
			judged.Campaigns = append(judged.Campaigns, adhealth.Campaign{ID: id, Objective: objectives[id], Days: adhealth.Days{}})
		}
		campaign := &judged.Campaigns[at[id]]
		campaign.Name, campaign.Objective = cmpOr(row.Texts[2], campaign.Name), cmpOr(campaign.Objective, row.Texts[3])
		campaign.Days[row.Texts[1]] = numbersOf(row, results)
	}

	return adhealth.Check(judged), nil
}

func numberOf(row uploads.Total, name string) (float64, bool) {
	sum := row.Sums[slices.Index(measured, name)]

	return sum.Float64, sum.Valid
}

func isGiven(rows []uploads.Total, names []string) bool {
	return slices.ContainsFunc(rows, func(row uploads.Total) bool {
		return slices.ContainsFunc(names, func(name string) bool { _, ok := numberOf(row, name); return ok })
	})
}

func resultsIn(days []uploads.Total) []string {
	if slices.ContainsFunc(days, func(day uploads.Total) bool { n, _ := numberOf(day, conversions[0]); return n > 0 }) {
		return conversions
	}

	return sales
}

func numbersOf(row uploads.Total, results []string) adhealth.Numbers {
	sum := func(names ...string) float64 {
		all := 0.0
		for _, name := range names {
			n, _ := numberOf(row, name)
			all += n
		}

		return all
	}

	return adhealth.Numbers{Spend: sum("spend"), Impressions: sum("impressions"), Clicks: sum("clicks"), Results: sum(results...), Value: max(sum(worth[0]), sum(worth[1]))}
}

// here fills a table that is made of the others of the account, once all of them were read.
func (j *job) here(service connector.Connector, table *connector.Table) error {
	others, err := tenant.Query[models.ConnectorTable](j.ctx).WhereEq("connector_account_id", j.account.ID).WhereNotIn("stream", []string{connector.Health, connector.Findings}).Pluck[int64](j.ctx, "id")
	if err != nil {
		return err
	}
	busy, err := tenant.Query[models.ConnectorRun](j.ctx).WhereIn("open_table_id", others).Exists(j.ctx)
	if err != nil {
		return err
	}
	if busy {
		if _, err := j.reading().Update(j.ctx, db.Values{"status": models.RunWaiting, "ready_at": date.Now(j.ctx).Add(time.Minute), "slot": nil}); err != nil {
			return err
		}

		return StartWaiting(j.ctx)
	}
	report, err := Health(j.ctx, j.account)
	if err != nil {
		return err
	}
	language, err := j.language()
	if err != nil {
		return err
	}
	today := dayOf(date.Now(j.ctx).In(engineOf(j.account).Zone()))
	var made [][]any
	delivery := j.delivery(service, table, table.Columns)
	if table.Name == connector.Health {
		made = [][]any{scoreRow(connector.Day(today), report, language)}
		delivery.Mode, delivery.Period = uploads.WindowRows, &uploads.Period{Column: table.Date, From: connector.Day(today), To: connector.Day(today.AddDate(0, 0, 1))}
	} else {
		made = findingRows(connector.Day(today), report, language, engineOf(j.account).Currency)
	}
	var rows iter.Seq2[[]any, error] = func(yield func([]any, error) bool) {
		for _, row := range made {
			if !yield(append([]any{j.account.Reference, j.account.Name}, row...), nil) {
				return
			}
		}
	}
	receipt, err := (&uploads.Store{Databases: services.From(j.ctx).Databases}).Deliver(j.ctx, j.source, delivery, rows)
	if err != nil {
		return err
	}
	if err := j.keep(receipt.Arrived); err != nil {
		return err
	}

	return j.finish(service, table, receipt.Rows, "") // only a file has a version
}

// scoreRow and findingRows are in the order of the columns of connector.Tables.
func scoreRow(day string, report *adhealth.Report, language string) []any {
	severe := 0
	for _, finding := range report.Findings {
		if finding.Severity == adhealth.High {
			severe++
		}
	}
	row := []any{day, nil, nil, len(report.Findings), severe}
	if report.Score != nil {
		row[1], row[2] = *report.Score, adhealth.GradeIn(report.Grade(), language)
	}

	return row
}

func findingRows(day string, report *adhealth.Report, language, currency string) [][]any {
	rows := make([][]any, len(report.Findings))
	for i, finding := range report.Findings {
		campaign := adhealth.Campaign{}
		if finding.Campaign != nil {
			campaign = *finding.Campaign
		}
		rows[i] = []any{
			day, finding.Severity.In(language), adhealth.Title(finding.Code, language), campaign.Name, finding.Sentence(language, currency),
			adhealth.Advice(finding.Code, language), finding.Points, finding.Code, campaign.ID,
		}
	}

	return rows
}
