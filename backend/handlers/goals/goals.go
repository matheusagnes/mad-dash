// Package goals manages what the organization wants of its metrics in each period.
package goals

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/block"
	enginemodel "app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/target"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
	"app/timelines"
)

const (
	// maxGoals is what fits in one list.
	maxGoals = 300
	// maxSent is a year of days, with its months and itself.
	maxSent = 400
	// maxValues is ten years of them.
	maxValues = 4000
	// maxParts is what fits when each part has its own, as a year of months of a thousand people.
	maxParts = 20000
)

type summary struct {
	ULID   string `json:"ulid"`
	Name   string `json:"name"`
	Metric string `json:"metric"`
	// MetricLabel is how people know the metric.
	MetricLabel string `json:"metricLabel"`
	Field       string `json:"field"`
	Kind        string `json:"kind"`
	// By is the field with the parts that have their own numbers, or @customer.
	By *string `json:"by"`
	// ByLabel is how people know that field.
	ByLabel string `json:"byLabel,omitzero"`
	Dataset named  `json:"dataset"`
	// Timeline is where the end of each month and year is written. It is left out without one, and
	// for who does not see it.
	Timeline  *named  `json:"timeline,omitzero"`
	CanEdit   bool    `json:"canEdit"`
	UpdatedAt *string `json:"updatedAt"`
	// Values are left out of a list.
	Values []Value `json:"values,omitzero"`
	// Customers are the ones that the parts may be of, when it is by them.
	Customers []customers.Name `json:"customers,omitzero"`
}

type named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// Value is the number of one period, of everything or of one part.
type Value struct {
	Part     string  `json:"part,omitzero"`
	Unit     string  `json:"unit"`
	StartsOn string  `json:"startsOn"`
	Value    float64 `json:"value"`
}

func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("dataset", "sometimes|nullable|string|max:26")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	datasets := content.Query[models.Dataset](r, may)
	if ulid := data.String("dataset"); ulid != "" {
		datasets = datasets.WhereEq("ulid", ulid)
	}
	found, err := tenant.Query[models.Goal](r).WhereIn("dataset_id", datasets.Select("id")).With("dataset").
		OrderBy("name").OrderBy("id").Limit(maxGoals).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	places, err := timelinesOf(r, may, found...)
	if err != nil {
		return web.Fail(err)
	}
	shown := []summary{}
	open := map[int64]bool{} // by the data source
	for i := range found {
		source := found[i].Dataset.DataSourceID
		if _, known := open[source]; !known {
			if open[source], err = readsAll(r, source); err != nil {
				return web.Fail(err)
			}
		}
		if open[source] {
			shown = append(shown, summarize(may, &found[i], places))
		}
	}

	return api.OK(shown)
}

// readsAll tells whether the member reads all the rows of a source. A goal is about all of them,
// and says how much there is to whoever may only read some.
func readsAll(ctx context.Context, sourceID int64) (bool, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", sourceID).First(ctx)
	if err != nil {
		return false, ignoreMissing(err)
	}
	restricted, err := rowaccess.Restricted(ctx, &source)

	return !restricted, err
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

func summarize(may *permissions.Permissions, goal *models.Goal, places map[int64]*named) summary {
	var place *named
	if goal.TimelineID != nil {
		place = places[*goal.TimelineID]
	}
	metric, by := labelsOf(goal)

	return summary{
		ULID: goal.ULID, Name: goal.Name, Metric: goal.Metric, MetricLabel: metric, ByLabel: by, Field: goal.Field, Kind: goal.Kind, By: goal.By,
		Dataset: named{goal.Dataset.ULID, goal.Dataset.Name}, CanEdit: may.EditContent(boards.PlaceOf(goal.Dataset)),
		UpdatedAt: api.Time(&goal.UpdatedAt), Timeline: place,
	}
}

// timelinesOf are the ones of the goals that the member may know of, by their ids.
func timelinesOf(ctx context.Context, may *permissions.Permissions, goals ...models.Goal) (map[int64]*named, error) {
	var ids []int64
	for i := range goals {
		if goals[i].TimelineID != nil {
			ids = append(ids, *goals[i].TimelineID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	found, err := timelines.Query(ctx, may).WhereIn("id", ids).Get(ctx)
	places := map[int64]*named{}
	for i := range found {
		places[found[i].ID] = &named{found[i].ULID, found[i].Name}
	}

	return places, err
}

// labelsOf are the names of the metric and of the field of the parts, when the model has no labels for
// them, or cannot be read.
func labelsOf(goal *models.Goal) (metric, by string) {
	metric = goal.Metric
	if goal.By != nil && !byCustomer(goal) {
		by = *goal.By
	}
	m, err := semantic.Open(goal.Dataset)
	if err != nil {
		return metric, by
	}
	if found := m.Metric(metric); found != nil {
		metric = cmp.Or(found.Label, metric)
	}
	if found := m.Field(by); found != nil {
		by = cmp.Or(found.Label, by)
	}

	return metric, by
}

// Now tells how the goal is doing. It asks the data source, so a list is shown without it.
func Now(r *web.Request) *web.Response {
	goal, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := tenant.Query[models.DataSource](r).WhereEq("id", goal.Dataset.DataSourceID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	now, err := boards.Now(r, goal, &source)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(now)
}

func Show(r *web.Request) *web.Response {
	goal, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, goal, api.OK)
}

func show(ctx context.Context, may *permissions.Permissions, goal *models.Goal, answer func(any) *web.Response) *web.Response {
	stored, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).OrderBy("part").OrderBy("starts_on").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	places, err := timelinesOf(ctx, may, *goal)
	if err != nil {
		return web.Fail(err)
	}
	shown := summarize(may, goal, places)
	if shown.Customers, err = customersOf(ctx, goal); err != nil {
		return web.Fail(err)
	}
	shown.Values = []Value{}
	for _, one := range stored {
		// Whoever does not work for a customer does not hear what is wanted of them.
		if one.Part == "" || !byCustomer(goal) || isOf(shown.Customers, one.Part) {
			shown.Values = append(shown.Values, Value{one.Part, one.Unit, one.StartsOn, one.Value})
		}
	}
	slices.SortStableFunc(shown.Values, func(a, b Value) int {
		return cmp.Compare(slices.Index(target.Units, a.Unit), slices.Index(target.Units, b.Unit))
	})

	return answer(shown)
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, append(fields("required"), input.F("dataset", "required|string|max:26"))...); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	dataset, err := content.Find[models.Dataset](r, may, data.String("dataset"))
	if err != nil {
		return web.Fail(err)
	}
	goal := models.Goal{DatasetID: dataset.ID, Dataset: dataset, CreatedBy: tenant.Author(r)}
	fill(&goal, data)
	if err := check(r, may, &goal); err != nil {
		return web.Fail(err)
	}
	if err := follow(r, may, &goal, data); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		count, err := tenant.Query[models.Goal](ctx).Count(ctx)
		if err != nil {
			return err
		}
		if count >= maxGoals {
			return tooMany(maxGoals)
		}

		return tenant.Create(ctx, &goal)
	})
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, &goal, api.Created)
}

func Update(r *web.Request) *web.Response {
	goal, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, fields("sometimes")...); err != nil {
		return web.Fail(err)
	}
	before := goal.By
	fill(goal, data)
	if err := check(r, may, goal); err != nil {
		return web.Fail(err)
	}
	if err := follow(r, may, goal, data); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if !reflect.DeepEqual(before, goal.By) { // the parts are values of the other field
			if _, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).Where("part", "<>", "").Delete(ctx); err != nil {
				return err
			}
		}

		return model.Save(ctx, goal)
	})
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, goal, api.OK)
}

func Destroy(r *web.Request) *web.Response {
	goal, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(boards.PlaceOf(goal.Dataset)); err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, goal, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.Author(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// UpdateValues writes the periods that are sent, and leaves the others as they are. One without
// a number has none any more.
func UpdateValues(r *web.Request) *web.Response {
	goal, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(boards.PlaceOf(goal.Dataset)); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("values", "present|array|list|max:"+strconv.Itoa(maxSent)),
		input.F("values.*", "required|array:part,unit,startsOn,value"),
		input.F("values.*.part", "sometimes|nullable|string|max:191"),
		input.F("values.*.unit", "required|string", input.In(target.Units...)),
		input.F("values.*.startsOn", "required|string|size:10"),
		input.F("values.*.value", "present|nullable|numeric|min:0"),
	)
	if err != nil {
		return web.Fail(err)
	}
	theirs, err := customersOf(r, goal)
	if err != nil {
		return web.Fail(err)
	}
	m, err := semantic.Open(goal.Dataset)
	if err != nil {
		return web.Fail(err)
	}
	var written []db.Values
	gone := map[[2]string][]string{}
	seen := map[[3]string]bool{}
	for i, sent := range entries(data, "values") {
		one := input.NewData(sent)
		unit, startsOn := one.String("unit"), one.String("startsOn")
		at := "values." + strconv.Itoa(i)
		day, err := time.Parse(time.DateOnly, startsOn)
		if err != nil || !period.Week(0).Start(day, unit).Equal(day) {
			return web.Fail(invalid(at+".startsOn", "first_day"))
		}
		part := one.String("part")
		if part != "" {
			switch {
			case goal.By == nil:
				part = ""
			case byCustomer(goal):
				if !isOf(theirs, part) {
					part = ""
				}
			default:
				part = boards.PartOf(part, m.Field(*goal.By))
			}
			if part == "" {
				return web.Fail(invalid(at+".part", "exists"))
			}
		}
		if seen[[3]string{part, unit, startsOn}] {
			return web.Fail(invalid(at+".startsOn", "distinct"))
		}
		seen[[3]string{part, unit, startsOn}] = true
		value, _ := one.Get("value")
		if value == nil {
			gone[[2]string{part, unit}] = append(gone[[2]string{part, unit}], startsOn)
			continue
		}
		number, ok := block.Number(value)
		if !ok || math.Abs(number) >= target.Most {
			return web.Fail(invalid(at+".value", "max"))
		}
		written = append(written, db.Values{
			"organization_id": goal.OrganizationID, "goal_id": goal.ID, "part": part, "unit": unit, "starts_on": startsOn, "value": number,
		})
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		for of, days := range gone {
			if _, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).WhereEq("part", of[0]).WhereEq("unit", of[1]).
				WhereIn("starts_on", days).Delete(ctx); err != nil {
				return err
			}
		}
		if len(written) > 0 {
			if _, err := db.Table("goal_targets").Upsert(ctx, written, []string{"goal_id", "part", "unit", "starts_on"}, []string{"value"}); err != nil {
				return err
			}
		}
		count, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).Count(ctx)
		if err != nil {
			return err
		}
		most := int64(maxValues)
		if goal.By != nil {
			most = maxParts
		}
		if int64(count) > most {
			return tooMany(int(most))
		}

		return model.Update(ctx, goal, db.Values{"updated_at": date.Now(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, goal, api.OK)
}

func entries(data input.Data, name string) []any {
	sent, _ := data.Get(name)
	var list []any
	for _, one := range ordered.Entries(sent) {
		list = append(list, one)
	}

	return list
}

func fields(need string) []input.Field {
	return []input.Field{
		input.F("name", need+"|string|max:120"),
		input.F("metric", need+"|string|max:255"),
		input.F("field", need+"|string|max:255"),
		input.F("kind", "sometimes|string", input.In(string(target.Reach), string(target.Limit), string(target.Minimum))),
		input.F("by", "sometimes|nullable|string|max:255"),
		input.F("timeline", "sometimes|nullable|string|size:26"),
	}
}

func byCustomer(goal *models.Goal) bool { return goal.By != nil && *goal.By == boards.EachCustomer }

// customersOf are the customers that a goal by them may have numbers of, as far as the member knows.
func customersOf(ctx context.Context, goal *models.Goal) ([]customers.Name, error) {
	if !byCustomer(goal) {
		return nil, nil
	}
	found, err := customers.Visible(ctx).WhereNull("archived_at").OrderBy("name").Get(ctx)
	names := make([]customers.Name, len(found))
	for i, one := range found {
		names[i] = customers.Name{ULID: one.ULID, Name: one.Name}
	}

	return names, err
}

func isOf(names []customers.Name, ulid string) bool {
	return slices.ContainsFunc(names, func(one customers.Name) bool { return one.ULID == ulid })
}

func fill(goal *models.Goal, data input.Data) {
	goal.Name = cmp.Or(strings.TrimSpace(data.String("name")), goal.Name)
	goal.Metric = cmp.Or(data.String("metric"), goal.Metric)
	goal.Field = cmp.Or(data.String("field"), goal.Field)
	goal.Kind = cmp.Or(data.String("kind"), goal.Kind, string(target.Reach))
	if data.Has("by") {
		goal.By = nil
		if by := data.String("by"); by != "" {
			goal.By = &by
		}
	}
}

// follow chooses the timeline where the end of each period is written, with what this member reads.
func follow(ctx context.Context, may *permissions.Permissions, goal *models.Goal, data input.Data) error {
	if !data.Has("timeline") {
		return nil
	}
	goal.TimelineID, goal.MarksAsUserID = nil, nil
	ulid := data.String("timeline")
	if ulid == "" {
		return nil
	}
	t, err := timelines.Query(ctx, may).WhereEq("ulid", ulid).With("dashboard").With("dataset").First(ctx)
	if db.IsNotFound(err) {
		return invalid("timeline", "exists")
	}
	if err != nil {
		return err
	}
	if err := timelines.MustEdit(may, &t); err != nil {
		return err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", goal.Dataset.DataSourceID).First(ctx)
	if err != nil {
		return err
	}
	if source.PerCustomer { // there is no number of everybody together
		return invalid("timeline", "one_database_for_each_customer")
	}
	whose, err := customers.Whose(ctx, goal.Dataset.CollectionID, customers.Parts{Models: []string{goal.Dataset.ULID}})
	if err != nil {
		return err
	}
	if _, err := timelines.Whose(ctx, &t, whose); err != nil {
		return err
	}
	goal.TimelineID, goal.MarksAsUserID = &t.ID, tenant.Author(ctx)

	return nil
}

// check refuses who may not change the model, and names that it does not have.
func check(ctx context.Context, may *permissions.Permissions, goal *models.Goal) error {
	if err := may.MustEditContent(boards.PlaceOf(goal.Dataset)); err != nil {
		return err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", goal.Dataset.DataSourceID).First(ctx)
	if err != nil {
		return err
	}
	if err := rowaccess.MustReadAll(ctx, &source); err != nil {
		return err
	}
	m, err := semantic.Open(goal.Dataset)
	if err != nil {
		return err
	}
	if m.Metric(goal.Metric) == nil {
		return invalid("metric", "exists")
	}
	if field := m.Field(goal.Field); field == nil || field.Type != enginemodel.Date && field.Type != enginemodel.Datetime {
		return invalid("field", "exists")
	}
	if goal.By == nil {
		return nil
	}
	if byCustomer(goal) {
		if !source.PerCustomer {
			return invalid("by", "exists")
		}

		return nil
	}
	if by := m.Field(*goal.By); by == nil || by.Type != enginemodel.String && by.Type != enginemodel.Number {
		return invalid("by", "exists")
	}

	return nil
}

// find gives a goal of a model that the member sees, and whose rows they may all read.
func find(r *web.Request) (*models.Goal, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	goal, err := tenant.Query[models.Goal](r).WhereEq("ulid", r.PathValue("goal")).
		WhereIn("dataset_id", content.Query[models.Dataset](r, may).Select("id")).With("dataset").First(r)
	if err != nil {
		return nil, nil, err
	}
	if all, err := readsAll(r, goal.Dataset.DataSourceID); err != nil || !all {
		return nil, nil, cmp.Or[error](err, api.NotFound())
	}

	return &goal, may, nil
}

func invalid(field, rule string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{field: {rule}})
}

func tooMany(most int) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many goals.", map[string]int{"max": most})
}
