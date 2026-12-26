package semantic

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/lakes"
	"app/models"
	"app/services"
	"app/tenant"
)

// ForgetCopies deletes what the models of a source keep of its rows, because they may not
// be the same any more, or nobody may keep them. The models are copied again when their
// hour comes.
func ForgetCopies(ctx context.Context, source *models.DataSource) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		datasets, err := tenant.WithTrash[models.Dataset](ctx).WhereEq("data_source_id", source.ID).Get(ctx)
		if err != nil {
			return err
		}
		for i := range datasets {
			dataset := &datasets[i]
			forgotten, err := withoutCopy(dataset)
			if err != nil {
				tenant.Unreadable(ctx, "materialization", dataset.ID, err)
			}
			if dataset.Materialization != nil {
				if err := model.Update(ctx, dataset, db.Values{"materialization": forgotten, "updated_at": tenant.SameMoment}); err != nil {
					return err
				}
			}
			if _, err := forgetRollups(ctx, dataset); err != nil {
				return err
			}
		}

		if err := lakes.Forget(ctx, source); err != nil {
			return err
		}

		return sweepLater(ctx)
	})
}

// forgetRollups tells whether there was any.
func forgetRollups(ctx context.Context, dataset *models.Dataset) (bool, error) {
	count, err := tenant.Query[models.DatasetRollup](ctx).WhereEq("dataset_id", dataset.ID).
		WhereNotNull("last_run_at").Update(ctx, models.NoTable())

	return count > 0, err
}

// sweepLater deletes the tables once nothing says that they are there.
func sweepLater(ctx context.Context) error {
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		services.From(ctx).Databases.Sweep(ctx)

		return nil
	})
}
