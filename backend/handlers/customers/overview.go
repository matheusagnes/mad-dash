package customers

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	"app/customers"
	"app/engine/expr"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/overview"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

const (
	maxIndicators = 12
	maxReadings   = 100
)

type indicator struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type row struct {
	customers.Name
	Cells map[string]overview.Cell `json:"cells"`
}

type table struct {
	Days       int              `json:"days"`
	Period     overview.Span    `json:"period"`
	Before     overview.Span    `json:"before"`
	Indicators []indicator      `json:"indicators"`
	Rows       []row            `json:"rows"`
	Team       []customers.Name `json:"team"`
	Page       int              `json:"page"`
	Pages      int              `json:"pages"`
	Total      int              `json:"total"`
}

// asked is what somebody wants to see of the overview.
type asked struct {
	days, page int
	indicators []models.Indicator
	found      []models.Customer
	team       []models.User
	may        *permissions.Permissions
}

func ask(r *web.Request) (*asked, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r,
		input.F("days", "sometimes|nullable", input.In(overview.Days...)),
		input.F("member", "sometimes|nullable|string|max:26"),
		input.F("page", "sometimes|nullable|integer|min:1|max:10000"),
	)
	if err != nil {
		return nil, err
	}
	a := &asked{days: 30, page: 1}
	if days := data.IntOrNil("days"); days != nil {
		a.days = int(*days)
	}
	if page := data.IntOrNil("page"); page != nil {
		a.page = int(*page)
	}
	if a.indicators, err = overview.Indicators(r); err != nil {
		return nil, err
	}
	if a.found, a.team, err = overview.Customers(r, data.String("member")); err != nil {
		return nil, err
	}
	a.may, err = permissions.Of(r)

	return a, err
}

// Overview has one page of the customers of the member, each with the indicators of the organization.
func Overview(r *web.Request) *web.Response {
	a, err := ask(r)
	if err != nil {
		return web.Fail(err)
	}
	today, err := tenant.Today(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := table{Days: a.days, Indicators: []indicator{}, Rows: []row{}, Team: []customers.Name{}, Page: a.page, Total: len(a.found)}
	shown.Period, shown.Before = overview.Periods(today.Time, a.days)
	shown.Pages = max(1, (len(a.found)+overview.PageSize-1)/overview.PageSize)
	for _, one := range a.indicators {
		shown.Indicators = append(shown.Indicators, indicator{one.Key, one.Name})
	}
	for _, user := range a.team {
		shown.Team = append(shown.Team, customers.Name{ULID: user.ULID, Name: user.Name})
	}
	from := min((a.page-1)*overview.PageSize, len(a.found))
	page := a.found[from:min(from+overview.PageSize, len(a.found))]
	cells, err := overview.Cells(r, a.may, a.indicators, page, a.days)
	if err != nil {
		return web.Fail(err)
	}
	for _, one := range page {
		shown.Rows = append(shown.Rows, row{customers.Name{ULID: one.ULID, Name: one.Name}, cells[one.ID]})
	}

	return api.OK(shown)
}

// Totals are of all the customers that the member may see, in every page.
func Totals(r *web.Request) *web.Response {
	a, err := ask(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(a.found) > overview.MaxTotal {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many customers for a total.",
			map[string]any{"reason": "too_many_customers", "max": overview.MaxTotal}))
	}
	cells, err := overview.Cells(r, a.may, a.indicators, a.found, a.days)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]any{"totals": overview.Totals(a.indicators, cells)})
}

type reading struct {
	models.Reading
	// DatasetName is empty for a model that is not there any more.
	DatasetName string `json:"datasetName"`
}

type definition struct {
	models.Indicator
	Readings []reading `json:"readings"`
}

// Indicators is how each one is read, for who may change them.
func Indicators(r *web.Request) *web.Response {
	found, err := overview.Indicators(r)
	if err != nil {
		return web.Fail(err)
	}

	return showIndicators(r, found)
}

func showIndicators(ctx context.Context, found []models.Indicator) *web.Response {
	may, err := permissions.Of(ctx)
	if err != nil {
		return web.Fail(err)
	}
	ulids := []string{}
	for _, one := range found {
		for _, reading := range one.Readings {
			ulids = append(ulids, reading.Dataset)
		}
	}
	datasets, err := content.Query[models.Dataset](ctx, may).WhereIn("ulid", ulids).Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	names := map[string]string{}
	for _, one := range datasets {
		names[one.ULID] = one.Name
	}
	shown := make([]definition, len(found))
	for i, one := range found {
		shown[i] = definition{one, []reading{}}
		for _, part := range one.Readings {
			shown[i].Readings = append(shown[i].Readings, reading{part, names[part.Dataset]})
		}
	}

	return api.OK(shown)
}

var indicatorKey = regexp.MustCompile(`\A[a-z][a-z0-9_]{0,39}\z`)

// UpdateIndicators changes all of them at once.
func UpdateIndicators(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("indicators", "present|array|list|max:"+strconv.Itoa(maxIndicators)),
		input.F("indicators.*", "required|array:key,name,readings,formula,percent"),
		input.F("indicators.*.key", "required|string|distinct", input.Matching(indicatorKey.MatchString)),
		input.F("indicators.*.name", "required|string|max:100", input.Matching(input.OneLine)),
		input.F("indicators.*.readings", "sometimes|array|list|max:"+strconv.Itoa(maxReadings)),
		input.F("indicators.*.readings.*", "required|array:dataset,metric,field,by"),
		input.F("indicators.*.readings.*.dataset", "required|string|size:26"),
		input.F("indicators.*.readings.*.metric", "required|string|max:255"),
		input.F("indicators.*.readings.*.field", "required|string|max:255"),
		input.F("indicators.*.readings.*.by", "sometimes|nullable|string|max:255"),
		input.F("indicators.*.formula", "sometimes|nullable|string|max:500"),
		input.F("indicators.*.percent", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	chosen := []models.Indicator{}
	for _, sent := range listOf(data, "indicators") {
		one := models.Indicator{
			Key: sent.String("key"), Name: strings.TrimSpace(sent.String("name")), Formula: strings.TrimSpace(sent.String("formula")),
			Percent: sent.Bool("percent"), Readings: []models.Reading{},
		}
		for _, part := range listOf(sent, "readings") {
			one.Readings = append(one.Readings, models.Reading{
				Dataset: part.String("dataset"), Metric: part.String("metric"), Field: part.String("field"), By: part.String("by"),
			})
		}
		chosen = append(chosen, one)
	}
	if err := check(r, chosen); err != nil {
		return web.Fail(err)
	}
	names := make([]string, len(chosen))
	for i, one := range chosen {
		names[i] = one.Name
	}
	err = audit.Change(r, models.OverviewChanged, audit.OfOrganization(r), audit.Details{"indicators": names}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		found, err := tenant.Query[models.CustomerOverview](ctx).Get(ctx)
		if err != nil {
			return err
		}
		next := models.CustomerOverview{Indicators: db.JSON[[]models.Indicator]{V: chosen}}
		if len(found) > 0 {
			return model.Update(ctx, &found[0], db.Values{"indicators_json": next.Indicators})
		}

		return tenant.Create(ctx, &next)
	})
	if err != nil {
		return web.Fail(err)
	}

	return showIndicators(r, chosen)
}

func listOf(data input.Data, name string) []input.Data {
	sent, _ := data.Get(name)
	items, _ := ordered.Simplify(sent).([]any)
	list := make([]input.Data, len(items))
	for i, item := range items {
		list[i] = input.NewData(item)
	}

	return list
}

// check refuses what could never be read, and what would show the numbers of all the customers as
// the ones of each.
func check(ctx context.Context, chosen []models.Indicator) error {
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	keys := map[string]models.Indicator{}
	for _, one := range chosen {
		keys[one.Key] = one
	}
	readings := 0
	for i, one := range chosen {
		at := "indicators." + strconv.Itoa(i)
		if (one.Formula == "") == (len(one.Readings) == 0) {
			return wrong(at, "readings_or_formula")
		}
		if one.Formula != "" {
			if err := checkFormula(at+".formula", one, keys); err != nil {
				return err
			}

			continue
		}
		if readings += len(one.Readings); readings > maxReadings {
			return wrong(at+".readings", "max")
		}
		for n, reading := range one.Readings {
			if err := checkReading(ctx, may, at+".readings."+strconv.Itoa(n), reading, len(one.Readings) > 1); err != nil {
				return err
			}
		}
	}

	return nil
}

func checkFormula(at string, one models.Indicator, keys map[string]models.Indicator) error {
	tree, err := expr.ParseMetric(one.Formula)
	if err != nil {
		return err
	}
	names, totals := expr.Metrics(tree)
	if len(names) == 0 || len(totals) > 0 {
		return wrong(at, "formula")
	}
	for _, name := range names {
		if other, isThere := keys[name]; !isThere || other.Formula != "" {
			return wrong(at, "unknown_indicator")
		}
	}

	return nil
}

func checkReading(ctx context.Context, may *permissions.Permissions, at string, reading models.Reading, isSum bool) error {
	dataset, err := content.Find[models.Dataset](ctx, may, reading.Dataset)
	if db.IsNotFound(err) {
		return wrong(at+".dataset", "exists")
	}
	if err != nil {
		return err
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return err
	}
	metric := m.Metric(reading.Metric)
	if metric == nil {
		return wrong(at+".metric", "exists")
	}
	if isSum && !metric.Adds() {
		return wrong(at+".metric", "adds")
	}
	if !hasType(m, reading.Field, enginemodel.Date, enginemodel.Datetime) {
		return wrong(at+".field", "exists")
	}
	if reading.By != "" && !hasType(m, reading.By, enginemodel.String, enginemodel.Number) {
		return wrong(at+".by", "exists")
	}
	if reading.By != "" {
		return nil
	}
	tells, err := overview.TellsCustomers(ctx, dataset)
	if err == nil && !tells {
		err = wrong(at+".by", "customers_mixed")
	}

	return err
}

func hasType(m *sqlgen.Model, name string, types ...enginemodel.FieldType) bool {
	field := m.Field(name)

	return field != nil && slices.Contains(types, field.Type)
}

func wrong(field, rule string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{field: {rule}})
}
