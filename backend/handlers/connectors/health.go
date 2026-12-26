package connectors

import (
	"slices"
	"time"

	"go.laravel.com/web"

	"app/adchanges"
	"app/api"
	"app/connectors"
	"app/engine/adhealth"
	"app/engine/advertising"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// health is the check of an ad account, with the numbers behind each thing that it found.
type health struct {
	// Score is nil when there is too little to judge.
	Score    *int      `json:"score"`
	Grade    *string   `json:"grade"` // good, fair, poor
	Since    string    `json:"since"`
	Until    string    `json:"until"`
	Currency *string   `json:"currency"`
	Findings []finding `json:"findings"`
	Checks   []check   `json:"checks"`
	// Changes is the account where the ads can be changed, when an administrator let that be done from here.
	Changes *string `json:"adAccountUlid"`
}

type finding struct {
	Code     string            `json:"code"`
	Severity adhealth.Severity `json:"severity"`
	Points   int               `json:"points"`
	Title    string            `json:"title"`
	Advice   string            `json:"advice"`
	Campaign *campaign         `json:"campaign"`
	Evidence []figure          `json:"evidence"`
	Since    string            `json:"since"`
	Until    string            `json:"until"`
	// Fix is the change of the ads that may mend it, or empty. A person looks at it and confirms it.
	Fix advertising.Kind `json:"fix"`
}

type campaign struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type figure struct {
	Name  string        `json:"name"`
	Label string        `json:"label"`
	Value float64       `json:"value"`
	Unit  adhealth.Unit `json:"unit"`
	Text  string        `json:"text"`
}

// check is a rule, with what became of it: found, passed, not_given or few_data.
type check struct {
	Code   string `json:"code"`
	Title  string `json:"title"`
	Looks  string `json:"looks"`
	Result string `json:"result"`
}

// ShowHealth is for editors: it has what the account spends, whatever the dashboards show of it.
func ShowHealth(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	account, err := connectors.Account(r, may, r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}
	report, err := connectors.Health(r, account)
	if err != nil {
		return web.Fail(err)
	}

	shown := healthOf(report, account, r.User[models.User]().Locale)
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", account.DataSourceID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	changes, err := adchanges.Same(r, account, source.CustomerID)
	if err != nil {
		return web.Fail(err)
	}
	if changes != nil {
		shown.Changes = &changes.ULID
	}

	return api.OK(shown)
}

func healthOf(report *adhealth.Report, account *models.ConnectorAccount, language string) *health {
	if language == "" {
		language = "en"
	}
	day := func(at time.Time) string { return at.Format(time.DateOnly) }
	currency := ""
	if account.Currency != nil {
		currency = *account.Currency
	}
	shown := &health{
		Score: report.Score, Since: day(report.Since), Until: day(report.Until), Currency: account.Currency,
		Findings: make([]finding, len(report.Findings)), Checks: []check{},
	}
	if grade := report.Grade(); grade != "" {
		shown.Grade = &grade
	}
	results := map[string]string{}
	for i, one := range report.Findings {
		results[one.Code] = "found"
		found := finding{
			Code: one.Code, Severity: one.Severity, Points: one.Points, Title: adhealth.Title(one.Code, language), Advice: adhealth.Advice(one.Code, language),
			Evidence: make([]figure, len(one.Evidence)), Since: day(one.Since), Until: day(one.Until), Fix: adhealth.Fix(one.Code),
		}
		if one.Campaign != nil {
			found.Campaign = &campaign{one.Campaign.ID, one.Campaign.Name}
		}
		for n, number := range one.Evidence {
			found.Evidence[n] = figure{number.Name, adhealth.Label(number.Name, language), number.Value, number.Unit, number.Written(language, currency)}
		}
		shown.Findings[i] = found
	}
	for _, skipped := range report.Skipped {
		results[skipped.Code] = skipped.Reason
	}
	for _, code := range adhealth.Codes() {
		if slices.Contains(report.Checked, code) && results[code] == "" {
			results[code] = "passed"
		}
		shown.Checks = append(shown.Checks, check{code, adhealth.Title(code, language), adhealth.Looks(code, language), results[code]})
	}

	return shown
}
