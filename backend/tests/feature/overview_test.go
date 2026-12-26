package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const side = "/api/v1/customers/overview"

type cell struct {
	Status          string
	Value, Previous *float64
	From            []string
}

type sideTotal struct {
	Status            string
	Amounts           []struct{ Value float64 }
	Customers, Failed int
}

type sideBySide struct {
	*clientele
	source, ads, other string
}

// openSides is an agency with what it spent for all its customers in two tables, each row with the
// code of the customer. Kilo is K1 and Zulu is Z9.
func openSides(t *testing.T) *sideBySide {
	t.Helper()
	a := openClientele(t, nil)
	a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"code": "K1"}).AssertOK()
	a.owner.PatchJSON(clients+"/"+a.zulu.ulid, map[string]any{"code": "Z9"}).AssertOK()
	source := connect(t, a.client, a.ana, nil)
	run(t, *source.Database, `CREATE TABLE ads (day TEXT, account TEXT, spend REAL, revenue REAL);
		INSERT INTO ads VALUES ('2027-01-12','K1',10,100), ('2027-01-06','K1',10,50), ('2027-01-05','K1',5,5),
			('2027-01-08','Z9',80,80), ('2027-01-13','K1',9000,9000), ('2027-01-08','N5',700,700);
		CREATE TABLE search (day TEXT, account TEXT, spend REAL, revenue REAL);
		INSERT INTO search VALUES ('2027-01-07','K1',3,30)`)
	s := &sideBySide{clientele: a, source: source.ULID}
	s.ads, s.other = s.spent("Ads", "ads", "BRL"), s.spent("Search", "search", "BRL")

	return s
}

func (s *sideBySide) spent(name, table, currency string) string {
	s.t.Helper()
	money := map[string]any{"currency": currency}
	field := func(column, kind string) map[string]any {
		return map[string]any{"name": column, "type": kind, "table": "a", "column": column}
	}
	amount := func(column string) map[string]any {
		return map[string]any{"name": "in_" + column, "type": "number", "table": "a", "column": column}
	}

	return s.made("/api/v1/datasets", map[string]any{"name": name, "dataSourceUlid": s.source, "definition": map[string]any{
		"primary": "a", "tables": []any{map[string]any{"alias": "a", "name": table}},
		"fields": []any{field("day", "date"), field("account", "string"), amount("spend"), amount("revenue")},
		"metrics": []any{
			map[string]any{"name": "spend", "agg": "sum", "field": "in_spend", "semanticType": "currency", "formatOptions": money},
			map[string]any{"name": "revenue", "agg": "sum", "field": "in_revenue", "semanticType": "currency", "formatOptions": money},
			map[string]any{"name": "usual", "agg": "avg", "field": "in_spend"},
		},
	}})
}

func counted(dataset, metric, by string) map[string]any {
	return map[string]any{"dataset": dataset, "metric": metric, "field": "day", "by": by}
}

func summed(key string, readings ...any) map[string]any {
	return map[string]any{"key": key, "name": "The " + key, "readings": readings}
}

func byFormula(key, formula string) map[string]any {
	return map[string]any{"key": key, "name": "The " + key, "formula": formula}
}

func (s *sideBySide) choose(indicators ...any) {
	s.t.Helper()
	s.owner.PutJSON(side+"/indicators", map[string]any{"indicators": indicators}).AssertOK()
}

// seen are the cells by the customer, and the totals.
func (s *sideBySide) seen(as *laraveltest.Client, query string) (map[string]map[string]cell, map[string]sideTotal) {
	s.t.Helper()
	var page struct {
		Data struct {
			Rows []struct {
				ULID, Name string
				Cells      map[string]cell
			}
		}
	}
	var sum struct {
		Data struct{ Totals map[string]sideTotal }
	}
	if !strings.Contains(query, "days=") {
		query += "&days=7"
	}
	for address, answer := range map[string]any{side + "?" + query: &page, side + "/totals?" + query: &sum} {
		if err := json.Unmarshal([]byte(as.Get(address).AssertOK().Body), answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			s.t.Fatal(err)
		}
	}
	rows := map[string]map[string]cell{}
	for _, row := range page.Data.Rows {
		rows[row.ULID] = row.Cells
	}

	return rows, sum.Data.Totals
}

func (s *sideBySide) is(what string, got cell, status string, value float64) {
	s.t.Helper()
	if got.Status != status || (got.Value != nil) != (status == "ok") || got.Value != nil && *got.Value != value {
		s.t.Errorf("%s: %+v, and not %s with %v", what, got, status, value)
	}
}

func (s *sideBySide) sums(what string, got sideTotal, value float64, customers, failed int) {
	s.t.Helper()
	if len(got.Amounts) != 1 || got.Amounts[0].Value != value || got.Customers != customers || got.Failed != failed {
		s.t.Errorf("%s: %+v, and not %v of %d without %d", what, got, value, customers, failed)
	}
}

func TestTheOverviewIsOfTheCustomersOfWhoLooks(t *testing.T) {
	s := openSides(t)
	s.choose(
		summed("spend", counted(s.ads, "spend", "account"), counted(s.other, "spend", "account")),
		summed("revenue", counted(s.ads, "revenue", "account")),
		summed("usual", counted(s.ads, "usual", "account")),
		byFormula("return", "revenue / spend"),
	)
	rows, totals := s.seen(s.owner, "")
	kilo, zulu := rows[s.kilo.ulid], rows[s.zulu.ulid]
	s.is("Kilo spent", kilo["spend"], "ok", 23)
	if !slices.Equal(kilo["spend"].From, []string{"Ads", "Search"}) || kilo["spend"].Previous == nil || *kilo["spend"].Previous != 5 {
		t.Errorf("got %+v", kilo["spend"])
	}
	s.is("Zulu spent", zulu["spend"], "ok", 80)
	s.is("Zulu had back", zulu["return"], "ok", 1)
	// Neither the day of today, nor the rows of who is no customer here.
	s.sums("all spent", totals["spend"], 103, 2, 0)
	s.sums("all had back", totals["return"], 230.0/103, 2, 0) // and not the sum of the two
	if totals["usual"].Status != "no_total" {
		t.Errorf("got %+v", totals["usual"])
	}

	// Eva works for Kilo: Zulu is in no row, no total, no name and no count.
	eva := s.as(s.eva)
	rows, totals = s.seen(eva, "")
	if len(rows) != 1 {
		t.Errorf("Eva sees %d customers", len(rows))
	}
	s.is("Kilo for Eva", rows[s.kilo.ulid]["spend"], "ok", 23)
	s.sums("Eva's total", totals["spend"], 23, 1, 0)
	for _, address := range []string{side, side + "/totals", side + "?member=" + s.bob.User.ULID, side + "?page=2"} {
		s.silentAbout("Eva at "+address, eva.Get(address).AssertOK().Body, s.zulu.ulid, "zulu", s.bob.User.ULID, s.bob.User.Name, ":103", ":80")
	}
	if rows, totals = s.seen(s.as(s.carl), ""); len(rows) != 0 || totals["spend"].Customers != 0 || totals["spend"].Status != "none" {
		t.Errorf("Carl sees %+v %+v", rows, totals)
	}
	if rows, totals = s.seen(s.owner, "&member="+s.bob.User.ULID); len(rows) != 1 || rows[s.zulu.ulid] == nil {
		t.Errorf("the ones of Bob are %+v", rows)
	}
	s.sums("the total of Bob's", totals["spend"], 80, 1, 0)

	// The people of the customers, the other organizations and who does not administrate.
	for _, address := range []string{side, side + "/totals", side + "/indicators"} {
		refused(t, s.as(s.pia).Get(address), http.StatusNotFound, "resource.not_found")
	}
	refused(t, eva.Get(side+"/indicators"), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.PutJSON(side+"/indicators", map[string]any{"indicators": []any{}}), http.StatusForbidden, "auth.forbidden")
	other := tests.Join(t, s.client, "other@example.net", models.Owner, nil)
	theirs := s.as(other).Get(side).AssertOK().Body
	contains(t, theirs, `"indicators":[]`)
	s.silentAbout("another organization", theirs, "spend", "kilo", "zulu")
	refused(t, s.as(other).PutJSON(side+"/indicators", map[string]any{"indicators": []any{summed("spend", counted(s.ads, "spend", "account"))}}),
		http.StatusUnprocessableEntity, "validation.failed")

	// An archived customer is not in it, nor in its total.
	s.owner.PostJSON(clients+"/"+s.zulu.ulid+"/archive", nil).AssertOK()
	rows, totals = s.seen(s.owner, "")
	if len(rows) != 1 {
		t.Errorf("an archived customer is there: %+v", rows)
	}
	s.sums("without the archived one", totals["spend"], 23, 1, 0)
}

func TestWhatCannotBeReadIsNoZero(t *testing.T) {
	s := openSides(t)
	s.choose(
		summed("own", counted(s.kiloAds(), "spend", ""), counted(s.ads, "spend", "account")),
		summed("spend", counted(s.ads, "spend", "account")),
		byFormula("again", "own + spend"),
		byFormula("nothing", "spend / (spend - spend)"),
	)
	rows, totals := s.seen(s.owner, "")
	s.is("Kilo", rows[s.kilo.ulid]["own"], "ok", 24)
	s.is("a division by zero", rows[s.kilo.ulid]["nothing"], "empty", 0)
	s.sums("both", totals["own"], 104, 2, 0)

	run(t, *s.kilo.source.Database, "DROP TABLE ads")
	s.client.Travel(48 * time.Hour) // what was kept is too old
	rows, totals = s.seen(s.owner, "")
	s.is("a table that is gone", rows[s.kilo.ulid]["own"], "failed", 0)
	s.is("what is made with it", rows[s.kilo.ulid]["again"], "failed", 0)
	if totals["own"].Failed != 1 || totals["again"].Failed != 1 {
		t.Errorf("got %+v", totals)
	}
	body := s.owner.Get(side + "?days=7").AssertOK().Body
	s.silentAbout("the overview", body, "no such table", "drop", "select")
}

// kiloAds is a model of Kilo itself, with one more day.
func (s *sideBySide) kiloAds() string {
	s.t.Helper()
	run(s.t, *s.kilo.source.Database, "CREATE TABLE ads (day TEXT, account TEXT, spend REAL, revenue REAL); INSERT INTO ads VALUES ('2027-01-09','x',4,4)")
	house := s.source
	s.source = s.kilo.source.ULID
	defer func() { s.source = house }()

	return s.spent("Ads of Kilo", "ads", "BRL")
}

func TestMoneyOfTwoCurrenciesIsNotAddedUp(t *testing.T) {
	s := openSides(t)
	abroad := s.spent("Abroad", "search", "USD")
	s.choose(
		summed("both", counted(s.ads, "spend", "account"), counted(abroad, "spend", "account")),
		summed("home", counted(s.ads, "spend", "account")), summed("abroad", counted(abroad, "spend", "account")),
		byFormula("mixed", "home + abroad"),
	)
	rows, totals := s.seen(s.owner, "")
	s.is("two networks", rows[s.kilo.ulid]["both"], "currencies", 0)
	s.is("one that spent nothing abroad", rows[s.zulu.ulid]["both"], "ok", 80)
	s.is("a formula", rows[s.kilo.ulid]["mixed"], "currencies", 0)
	if totals["both"].Failed != 1 || len(totals["both"].Amounts) != 1 || totals["mixed"].Failed != 2 || len(totals["mixed"].Amounts) != 0 {
		t.Errorf("got %+v", totals)
	}
}

func TestEachCustomerIsReadWhereItsRowsAre(t *testing.T) {
	c := openTemplate(t, nil)
	s := &sideBySide{clientele: c.clientele}
	dataset := c.days()
	reading := map[string]any{"dataset": dataset, "metric": "revenue", "field": "day"}
	s.choose(summed("revenue", reading))
	rows, totals := s.seen(c.owner, "&days=15")
	s.is("Kilo", rows[c.kilo.ulid]["revenue"], "ok", 77)
	s.is("Zulu", rows[c.zulu.ulid]["revenue"], "ok", 99)
	s.sums("both", totals["revenue"], 176, 2, 0)

	// Without a database of its own there is nothing, and not the one of the house.
	c.assign(map[*customer]*customer{c.kilo: c.kilo}).AssertOK()
	rows, totals = s.seen(c.owner, "&days=15")
	s.is("Zulu without one", rows[c.zulu.ulid]["revenue"], "none", 0)
	s.sums("only Kilo", totals["revenue"], 77, 1, 0)
	s.silentAbout("the overview", c.owner.Get(side+"?days=15").AssertOK().Body, ":100")
}

func TestTheOverviewFollowsTheCopiesOfATemplate(t *testing.T) {
	a := openClientele(t, nil)
	p := pattern(t, a)
	s := &sideBySide{clientele: a}
	house, err := model.Query[models.DataSource]().WhereEq("ulid", p.source).First(a.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []models.DataSource{house, a.kilo.source, a.zulu.source} {
		run(t, *source.Database, "ALTER TABLE orders ADD COLUMN day TEXT DEFAULT '2027-01-10'")
	}
	definition := sales()
	definition["fields"] = append(definition["fields"].([]any), map[string]any{"name": "day", "type": "date", "table": "o", "column": "day"})
	a.owner.PatchJSON("/api/v1/datasets/"+p.dataset, map[string]any{"definition": definition}).AssertOK()
	reading := map[string]any{"dataset": p.dataset, "metric": "revenue", "field": "day"}
	contains(t, a.owner.PutJSON(side+"/indicators", map[string]any{"indicators": []any{summed("sold", reading)}}).
		AssertStatus(http.StatusUnprocessableEntity).Body, "customers_mixed")
	p.apply(a.kilo)
	s.choose(summed("sold", reading))
	rows, _ := s.seen(a.owner, "")
	s.is("Kilo has a copy", rows[a.kilo.ulid]["sold"], "ok", 35)
	s.is("Zulu has none", rows[a.zulu.ulid]["sold"], "none", 0)
	p.apply(a.zulu)
	rows, totals := s.seen(a.as(a.bob), "")
	s.is("Zulu has one now", rows[a.zulu.ulid]["sold"], "ok", 35)
	s.sums("Bob's", totals["sold"], 35, 1, 0)
}

func TestWhichIndicatorsAnOverviewTakes(t *testing.T) {
	s := openSides(t)
	fine := summed("spend", counted(s.ads, "spend", "account"))
	for word, indicators := range map[string][]any{
		"customers_mixed":     {summed("spend", counted(s.ads, "spend", ""))},
		"adds":                {summed("usual", counted(s.ads, "usual", "account"), counted(s.other, "usual", "account"))},
		"readings_or_formula": {summed("spend")},
		"unknown_indicator":   {fine, byFormula("ratio", "spend / clicks")},
		"0.metric":            {summed("spend", counted(s.ads, "secret", "account"))},
		"0.field":             {summed("spend", map[string]any{"dataset": s.ads, "metric": "spend", "field": "account", "by": "account"})},
		"0.by":                {summed("spend", counted(s.ads, "spend", "day"))},
		"1.key":               {fine, fine},
		"formula":             {fine, byFormula("ratio", "total(spend)")},
	} {
		contains(t, s.owner.PutJSON(side+"/indicators", map[string]any{"indicators": indicators}).AssertStatus(http.StatusUnprocessableEntity).Body, word)
	}
	s.choose(fine)
	contains(t, s.owner.Get(side+"/indicators").AssertOK().Body, `"datasetName":"Ads"`)
	contains(t, s.owner.Get("/api/v1/organizations/current/audit").AssertOK().Body, "customer_overview_changed")
}

// TestACodeIsOfOneCustomer: with the code of another one, a customer would have its rows.
func TestACodeIsOfOneCustomer(t *testing.T) {
	s := openSides(t)
	for _, code := range []string{"K1", "k1", " K1 "} {
		refused(t, s.owner.PatchJSON(clients+"/"+s.zulu.ulid, map[string]any{"code": code}), http.StatusUnprocessableEntity, "validation.failed")
		refused(t, s.owner.PostJSON(clients, map[string]any{"name": "Third", "code": code}), http.StatusUnprocessableEntity, "validation.failed")
	}
	s.owner.PatchJSON(clients+"/"+s.kilo.ulid, map[string]any{"code": "K1", "name": "Kilo again"}).AssertOK()
	s.owner.PatchJSON(clients+"/"+s.kilo.ulid, map[string]any{"code": nil}).AssertOK()
	s.choose(summed("spend", counted(s.ads, "spend", "account")))
	rows, _ := s.seen(s.owner, "")
	s.is("without a code", rows[s.kilo.ulid]["spend"], "none", 0)
}
