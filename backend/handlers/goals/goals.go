// Package goals manages what the organization wants of its metrics in each period.
package goals

import (
	"cmp"
	"context"
	"math"
	"net/http"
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
)

const (
	// maxGoals is what fits in one list.
	maxGoals = 300
	// maxSent is a year of days, with its months and itself.
	maxSent = 400
	// maxValues is ten years of them.
	maxValues = 4000
)

type summary struct {
	ULID   string `json:"ulid"`
	Name   string `json:"name"`
	Metric string `json:"metric"`
	// MetricLabel is how people know the metric.
	MetricLabel string  `json:"metricLabel"`
	Field       string  `json:"field"`
	Kind        string  `json:"kind"`
	Dataset     named   `json:"dataset"`
	CanEdit     bool    `json:"canEdit"`
	UpdatedAt   *string `json:"updatedAt"`
	// Values are left out of a list.
	Values []Value `json:"values,omitzero"`
}

type named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// Value is the number of one period.
type Value struct {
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
			shown = append(shown, summarize(may, &found[i]))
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

func summarize(may *permissions.Permissions, goal *models.Goal) summary {
	return summary{
		ULID: goal.ULID, Name: goal.Name, Metric: goal.Metric, MetricLabel: labelOf(goal), Field: goal.Field, Kind: goal.Kind,
		Dataset: named{goal.Dataset.ULID, goal.Dataset.Name}, CanEdit: may.EditContent(boards.PlaceOf(goal.Dataset)),
		UpdatedAt: api.Time(&goal.UpdatedAt),
	}
}

// labelOf is the name of the metric when the model has no label for it, or cannot be read.
func labelOf(goal *models.Goal) string {
	m, err := semantic.Open(goal.Dataset)
	if err != nil {
		return goal.Metric
	}
	if metric := m.Metric(goal.Metric); metric != nil {
		return cmp.Or(metric.Label, goal.Metric)
	}

	return goal.Metric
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
	stored, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).OrderBy("starts_on").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	shown := summarize(may, goal)
	shown.Values = make([]Value, len(stored))
	for i, one := range stored {
		shown.Values[i] = Value{one.Unit, one.StartsOn, one.Value}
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
	fill(goal, data)
	if err := check(r, may, goal); err != nil {
		return web.Fail(err)
	}
	if err := model.Save(r, goal); err != nil {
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
		input.F("values.*", "required|array:unit,startsOn,value"),
		input.F("values.*.unit", "required|string", input.In(target.Units...)),
		input.F("values.*.startsOn", "required|string|size:10"),
		input.F("values.*.value", "present|nullable|numeric|min:0"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var written []db.Values
	gone := map[string][]string{}
	seen := map[[2]string]bool{}
	for i, sent := range entries(data, "values") {
		one := input.NewData(sent)
		unit, startsOn := one.String("unit"), one.String("startsOn")
		at := "values." + strconv.Itoa(i)
		day, err := time.Parse(time.DateOnly, startsOn)
		if err != nil || !period.Start(day, unit).Equal(day) {
			return web.Fail(invalid(at+".startsOn", "first_day"))
		}
		if seen[[2]string{unit, startsOn}] {
			return web.Fail(invalid(at+".startsOn", "distinct"))
		}
		seen[[2]string{unit, startsOn}] = true
		value, _ := one.Get("value")
		if value == nil {
			gone[unit] = append(gone[unit], startsOn)
			continue
		}
		number, ok := block.Number(value)
		if !ok || math.Abs(number) >= target.Most {
			return web.Fail(invalid(at+".value", "max"))
		}
		written = append(written, db.Values{
			"organization_id": goal.OrganizationID, "goal_id": goal.ID, "unit": unit, "starts_on": startsOn, "value": number,
		})
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		for unit, days := range gone {
			if _, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).WhereEq("unit", unit).WhereIn("starts_on", days).Delete(ctx); err != nil {
				return err
			}
		}
		if len(written) > 0 {
			if _, err := db.Table("goal_targets").Upsert(ctx, written, []string{"goal_id", "unit", "starts_on"}, []string{"value"}); err != nil {
				return err
			}
		}
		count, err := tenant.Query[models.GoalTarget](ctx).WhereEq("goal_id", goal.ID).Count(ctx)
		if err != nil {
			return err
		}
		if count > maxValues {
			return tooMany(maxValues)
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
	}
}

func fill(goal *models.Goal, data input.Data) {
	goal.Name = cmp.Or(strings.TrimSpace(data.String("name")), goal.Name)
	goal.Metric = cmp.Or(data.String("metric"), goal.Metric)
	goal.Field = cmp.Or(data.String("field"), goal.Field)
	goal.Kind = cmp.Or(data.String("kind"), goal.Kind, string(target.Reach))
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
