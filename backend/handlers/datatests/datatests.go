// Package datatests manages what is expected of the numbers of a model.
package datatests

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/datatests"
	"app/engine/lake"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
)

func Index(r *web.Request) *web.Response {
	dataset, err := dataset(r)
	if err != nil {
		return web.Fail(err)
	}
	all, err := datatests.Of(r, dataset)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.DataTestSummary, len(all))
	for i := range all {
		shown[i] = all[i].Summary()
	}

	return api.OK(shown)
}

func dataset(r *web.Request) (*models.Dataset, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}

	return datatests.Dataset(r, may, r.PathValue("ulid"))
}

func find(r *web.Request) (*models.Dataset, *models.DataTest, error) {
	of, err := dataset(r)
	if err != nil {
		return nil, nil, err
	}
	test, err := datatests.Find(r, of, r.PathValue("test"))

	return of, test, err
}

func Store(r *web.Request) *web.Response {
	of, err := dataset(r)
	if err != nil {
		return web.Fail(err)
	}
	wish, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	test := &models.DataTest{}
	if err := datatests.Keep(r, of, test, wish); err != nil {
		return web.Fail(err)
	}

	return api.Created(test.Summary())
}

// Update takes the whole test, as Store does.
func Update(r *web.Request) *web.Response {
	of, test, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	wish, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := datatests.Keep(r, of, test, wish); err != nil {
		return web.Fail(err)
	}

	return api.OK(test.Summary())
}

// readable refuses the numbers whose last digits are lost.
var readable = input.Rule{Name: "finite", Check: func(_ context.Context, value any) (bool, error) {
	number, err := strconv.ParseFloat(input.Text(value), 64)

	return math.Abs(number) < 1e14 || err != nil && number == 0, nil // the rule before tells what is not a number
}}

func number(data input.Data, name string) *float64 {
	value, _ := data.Get(name)
	if value == nil {
		return nil
	}
	number, err := strconv.ParseFloat(input.Text(value), 64)
	if err != nil {
		return nil
	}

	return &number
}

func read(r *web.Request) (*datatests.Wish, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:120"),
		input.F("metric", "sometimes|nullable|string|max:191"),
		input.F("segment", "sometimes|nullable|string|max:191"),
		input.F("least", "sometimes|nullable|numeric", readable),
		input.F("most", "sometimes|nullable|numeric", readable),
		input.F("schedule", "sometimes|nullable|array"),
	)
	if err != nil {
		return nil, err
	}
	wish := &datatests.Wish{
		Name: data.String("name"), Metric: data.StringOrNil("metric"), Segment: data.StringOrNil("segment"),
		Least: number(data, "least"), Most: number(data, "most"),
	}
	if chosen, _ := data.Get("schedule"); chosen != nil {
		rhythm, err := lake.ParseRhythm(chosen)
		if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.DataTestInvalid, wrong.Message, map[string]string{"field": wrong.In("schedule"), "reason": "schedule"})
		}
		if err != nil {
			return nil, err
		}
		wish.Rhythm = &rhythm
	}

	return wish, nil
}

func Destroy(r *web.Request) *web.Response {
	_, test, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := datatests.Delete(r, test); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Start looks at the number now, and answers with what it found.
func Start(r *web.Request) *web.Response {
	of, test, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := datatests.Start(r, of, test); err != nil {
		return web.Fail(err)
	}

	return api.OK(test.Summary())
}
