package prepared

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/failure"
	"app/engine/rollup"
	"app/engine/schedule"
	"app/models"
	"app/services"
	"app/tenant"
)

const mostRollups = 10 // of a model

// Rollups are the ones of a model, by name.
func Rollups(ctx context.Context, dataset *models.Dataset) ([]models.DatasetRollup, error) {
	return tenant.Readable(ctx, tenant.Query[models.DatasetRollup](ctx).WhereEq("dataset_id", dataset.ID).OrderBy("name"))
}

// AddRollup stores a new rollup. Its table is made when its hour comes, or somebody asks.
func (m *Model) AddRollup(ctx context.Context, name string, definition rollup.Definition, when schedule.Schedule) (*models.DatasetRollup, error) {
	if err := m.check(ctx, definition); err != nil {
		return nil, err
	}
	added := &models.DatasetRollup{
		DatasetID: m.Dataset.ID, CreatedBy: tenant.Author(ctx), Name: name,
		Definition: db.NewJSON(definition), Schedule: db.NewJSON(when), Status: "idle",
	}

	return added, m.named(ctx, func(ctx context.Context) error {
		count, err := tenant.Query[models.DatasetRollup](ctx).WhereEq("dataset_id", m.Dataset.ID).Count(ctx)
		if err != nil {
			return err
		}
		if count >= mostRollups {
			return refusedName(fmt.Sprintf("A model may have at most %d pre-aggregations.", mostRollups), "too_many")
		}

		return tenant.Create(ctx, added)
	})
}

// ChangeRollup saves another name, definition or schedule. The table of another definition
// answers other questions, so it goes away.
func (m *Model) ChangeRollup(ctx context.Context, stored *models.DatasetRollup, name string, definition rollup.Definition, when schedule.Schedule) error {
	if err := m.check(ctx, definition); err != nil {
		return err
	}
	changed := false
	err := m.named(ctx, func(ctx context.Context) error {
		row, err := tenant.Query[models.DatasetRollup](ctx).WhereEq("id", stored.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		values := db.Values{"name": name, "schedule": db.NewJSON(when)}
		if changed = !reflect.DeepEqual(row.Definition.V, definition); changed {
			values["definition"] = db.NewJSON(definition)
			maps.Copy(values, models.NoTable())
		}
		if err := model.Update(ctx, &row, values); err != nil {
			return err
		}
		*stored = row

		return nil
	})
	if err == nil && changed {
		services.From(ctx).Databases.Sweep(ctx)
	}

	return err
}

// DeleteRollup deletes a rollup and its table.
func DeleteRollup(ctx context.Context, stored *models.DatasetRollup) error {
	if _, err := tenant.Query[models.DatasetRollup](ctx).WhereEq("id", stored.ID).Delete(ctx); err != nil {
		return err
	}
	services.From(ctx).Databases.Sweep(ctx)

	return nil
}

// named saves a rollup while nobody else changes the ones of the model.
func (m *Model) named(ctx context.Context, save func(context.Context) error) error {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := tenant.Query[models.Dataset](ctx).WhereEq("id", m.Dataset.ID).LockForUpdate().First(ctx); err != nil {
			return err
		}

		return save(ctx)
	})
	if db.IsUniqueViolation(err) {
		return refusedName("This model already has a pre-aggregation with that name.", "duplicate_name")
	}

	return err
}

func refusedName(message, reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.RollupInvalid, message, failure.Details("field", "name", "reason", reason))
}

// check refuses a rollup that the model cannot have.
func (m *Model) check(ctx context.Context, definition rollup.Definition) error {
	if m.Source.Engine == models.LakeEngine {
		return errOfTheLake
	}
	from, err := m.source(ctx)
	if err == nil {
		_, err = rollup.New(from, definition)
	}

	return err
}
