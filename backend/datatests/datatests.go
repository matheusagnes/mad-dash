// Package datatests looks at the numbers of the models from time to time, and tells when one of them is
// not what somebody expects.
package datatests

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/lake"
	enginemodel "app/engine/model"
	"app/engine/result"
	"app/engine/schedule"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

const (
	most   = 50 // of one model
	origin = "data_test"
)

func refused(field, reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.DataTestInvalid, message, map[string]string{"field": field, "reason": reason})
}

// Dataset gives a model to who may see and change its tests: a test tells a number of every row, so it is
// for who may edit the model and has nothing of it hidden from them.
func Dataset(ctx context.Context, may *permissions.Permissions, ulid string) (*models.Dataset, error) {
	dataset, err := content.Find[models.Dataset](ctx, may, ulid)
	if err != nil {
		return nil, err
	}

	return dataset, mayTest(ctx, may, dataset)
}

func mayTest(ctx context.Context, may *permissions.Permissions, dataset *models.Dataset) error {
	if err := may.MustEditContent(boards.PlaceOf(dataset)); err != nil {
		return err
	}
	source, err := sourceOf(ctx, dataset)
	if err != nil {
		return err
	}

	return semantic.MustKnowAll(ctx, source, dataset)
}

// sourceOf gives the connection of a model whose numbers are the same for everybody.
func sourceOf(ctx context.Context, dataset *models.Dataset) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil, refused("dataset", "no_source", "The connection of this model is not there any more.")
	}
	if err != nil {
		return nil, err
	}
	if source.RowSecurityEnabled {
		return nil, rowaccess.Refused("row_scope_not_copied")
	}
	if source.PerCustomer {
		return nil, refused("dataset", "per_customer", "Each customer has a database of their own here, so there is no number of all of them.")
	}

	return &source, nil
}

// Of are the tests of a model.
func Of(ctx context.Context, dataset *models.Dataset) ([]models.DataTest, error) {
	return tenant.Query[models.DataTest](ctx).WhereEq("dataset_id", dataset.ID).OrderBy("name").OrderBy("id").Get(ctx)
}

func Find(ctx context.Context, dataset *models.Dataset, ulid string) (*models.DataTest, error) {
	found, err := tenant.Query[models.DataTest](ctx).WhereEq("dataset_id", dataset.ID).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// All are the tests that the member may see, each with its model.
func All(ctx context.Context, may *permissions.Permissions) ([]models.DataTest, map[int64]*models.Dataset, error) {
	all, err := tenant.Query[models.DataTest](ctx).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil || len(all) == 0 {
		return nil, nil, err
	}
	var ids []int64
	for i := range all {
		ids = append(ids, all[i].DatasetID)
	}
	datasets, err := content.Query[models.Dataset](ctx, may).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	of := map[int64]*models.Dataset{}
	for i := range datasets {
		err := mayTest(ctx, may, &datasets[i])
		if _, no := errors.AsType[*api.Error](err); no {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		of[datasets[i].ID] = &datasets[i]
	}
	var seen []models.DataTest
	for i := range all {
		if of[all[i].DatasetID] != nil {
			seen = append(seen, all[i])
		}
	}

	return seen, of, nil
}

// Wish is how somebody wants a test to be.
type Wish struct {
	Name            string
	Metric, Segment *string
	Least, Most     *float64
	Rhythm          *lake.Rhythm
}

// Keep stores a test, new or not. What was found with another expectation is forgotten.
func Keep(ctx context.Context, dataset *models.Dataset, test *models.DataTest, wish *Wish) error {
	m, err := semantic.Open(dataset)
	if err != nil {
		return err
	}
	definition := m.Definition()
	switch {
	case wish.Metric != nil && !has(definition.Metrics, *wish.Metric, func(one enginemodel.Metric) string { return one.Name }):
		return refused("metric", "metric", "The model has no metric with this name.")
	case wish.Segment != nil && !has(definition.Segments, *wish.Segment, func(one enginemodel.Segment) string { return one.Name }):
		return refused("segment", "segment", "The model has no segment with this name.")
	case wish.Least == nil && wish.Most == nil:
		return refused("least", "limits", "Say the least or the most that the number may be.")
	case wish.Least != nil && wish.Most != nil && *wish.Least > *wish.Most:
		return refused("most", "limits", "The least is over the most.")
	}
	if today, err := tenant.Today(ctx); err != nil {
		return err
	} else if _, err := sqlgen.ResolveParams(m, map[string]any{}, today); err != nil {
		return refused("dataset", "params", "The model asks for a value, and nobody is there to give it.")
	}
	var following *time.Time
	var rhythm *db.JSON[lake.Rhythm]
	if wish.Rhythm != nil {
		next, err := wish.Rhythm.Next(date.Now(ctx))
		if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
			return refused("schedule", "schedule", wrong.Message)
		}
		if err != nil {
			return err
		}
		following, rhythm = &next, new(db.NewJSON(*wish.Rhythm))
	}
	name := strings.TrimSpace(wish.Name)
	if test.ID == 0 {
		*test = models.DataTest{
			DatasetID: dataset.ID, Name: name, Metric: wish.Metric, Segment: wish.Segment, Least: wish.Least, Most: wish.Most,
			Rhythm: rhythm, NextAt: following, CreatedBy: tenant.Author(ctx),
		}

		return db.Transaction(ctx, func(ctx context.Context) error {
			if err := tenant.Lock(ctx); err != nil {
				return err
			}
			count, err := tenant.Query[models.DataTest](ctx).WhereEq("dataset_id", dataset.ID).Count(ctx)
			if err != nil {
				return err
			}
			if count >= most {
				return refused("name", "room", "A model has at most 50 tests.")
			}

			return tenant.Create(ctx, test)
		})
	}
	values := db.Values{
		"name": name, "metric": wish.Metric, "segment": wish.Segment, "least": wish.Least, "most": wish.Most, "rhythm": rhythm, "next_at": following,
	}
	if !same(test.Metric, wish.Metric) || !same(test.Segment, wish.Segment) || !same(test.Least, wish.Least) || !same(test.Most, wish.Most) {
		values["status"], values["value"], values["error"], values["checked_at"] = nil, nil, nil, nil
	}

	return model.Update(ctx, test, values)
}

func has[T any](all []T, name string, of func(T) string) bool {
	for _, one := range all {
		if of(one) == name {
			return true
		}
	}

	return false
}

func same[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func Delete(ctx context.Context, test *models.DataTest) error {
	_, err := tenant.Query[models.DataTest](ctx).WhereEq("id", test.ID).Delete(ctx)

	return err
}

// rows is the name of the metric that counts them, which the model does not have.
const rows = "md_rows"

// read gives the number that a test is about, or nil when the answer has none.
func read(ctx context.Context, dataset *models.Dataset, source *models.DataSource, test *models.DataTest) (*float64, error) {
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	question := sqlgen.Question{}
	if test.Metric != nil {
		question.Metrics = []string{*test.Metric}
	} else {
		question.Metrics = []string{rows}
		question.Measures = []enginemodel.Metric{{Name: rows, Label: rows, Agg: enginemodel.Count, Field: enginemodel.AllRows, Filter: []enginemodel.Filter{}}}
	}
	if test.Segment != nil {
		question.Filters = []enginemodel.Filter{{Segment: *test.Segment}}
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	values, err := sqlgen.ResolveParams(m, map[string]any{}, today)
	if err != nil {
		return nil, err
	}
	if m, question, err = sqlgen.Last(m, question, source.Engine, nil); err != nil {
		return nil, err
	}
	answer, err := services.From(ctx).Databases.Read(ctx, source, sources.Origin{Name: origin, DatasetID: &dataset.ID}, sources.Keep{},
		func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
			options := sources.Clock(ctx)
			options.MaxRows, options.Params, options.Rows = 1, values, rows

			return sqlgen.Build(m, question, source.Engine, options)
		})
	if err != nil {
		return nil, err
	}
	if len(answer.Rows) == 0 || len(answer.Rows[0]) == 0 {
		return nil, nil
	}
	if found, ok := result.Float(answer.Rows[0][0]); ok {
		return new(result.Tidy(found)), nil
	}

	return nil, nil
}
