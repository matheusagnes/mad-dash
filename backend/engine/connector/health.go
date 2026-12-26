package connector

import "slices"

// The tables about how an ad account is doing.
const (
	Health   = "health"
	Findings = "health_findings"
)

// Tables are what can be read of an account, and what is made here of it. An account of ads whose totals
// are read by day also has its health.
func Tables(service Connector, account *Account) ([]Table, error) {
	tables, err := service.Tables(account)
	if err != nil || service.Spec().Category != Ads || !slices.ContainsFunc(tables, func(t Table) bool { return t.Name == "totals" && t.Column("spend") != nil }) {
		return tables, err
	}
	text := func(name string) Column { return Column{Name: name, Type: Text} }
	day := Column{Name: "date", Type: Date}

	return append(slices.Clip(tables), Table{
		Name: Health, Here: true, Mode: Daily, Date: "date", Key: []string{"date"}, Columns: []Column{
			day, {Name: "health_score", Type: Integer}, text("health_grade"), {Name: "findings", Type: Integer}, {Name: "severe_findings", Type: Integer},
		},
	}, Table{
		Name: Findings, Here: true, Mode: Whole, Key: []string{"finding_code", "campaign_id"}, Columns: []Column{
			day, text("severity"), text("finding"), text("campaign"), text("evidence"), text("advice"), {Name: "points", Type: Integer}, text("finding_code"), text("campaign_id"),
		},
	}), nil
}
