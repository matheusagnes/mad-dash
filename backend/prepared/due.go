package prepared

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/customers"
	"app/engine/schedule"
	"app/models"
	"app/services"
	"app/tenant"
)

// Due is a table to make again.
type Due struct {
	ULID, Name string
	// Make gives how many rows the table has.
	Make  func(context.Context) (int64, error)
	since time.Time // when it was made, or somebody asked for it
}

// DueCopies are the models whose copy has to be made now, beginning with the oldest. With
// a ULID it is that model, whatever its schedule.
func DueCopies(ctx context.Context, only string) ([]Due, error) {
	return each(ctx, services.From(ctx).Settings.Copies.Count, func(ctx context.Context, sources []int64) ([]Due, error) {
		query := tenant.Query[models.Dataset](ctx).WhereIn("data_source_id", sources).WhereNotNull("materialization")
		if only != "" {
			query = query.WhereEq("ulid", only)
		}
		datasets, err := query.Get(ctx)
		if err != nil {
			return nil, err
		}
		var due []Due
		for i := range datasets {
			dataset := &datasets[i]
			copied, err := dataset.Copy()
			if err != nil {
				tenant.Unreadable(ctx, "materialization", dataset.ID, err)

				continue
			}
			since := cmp.Or(copied.LastRunAt, &dataset.CreatedAt)
			if copied.Mode != "table" || copied.Schedule == nil || only == "" && !passed(ctx, *copied.Schedule, *since) {
				continue
			}
			due = append(due, Due{ULID: dataset.ULID, Name: dataset.Name, since: *since, Make: func(ctx context.Context) (int64, error) {
				opened, err := Open(ctx, dataset)
				if err != nil {
					return 0, err
				}
				if err := opened.Copy(ctx); err != nil {
					return 0, err
				}
				made, err := dataset.Copy()

				return count(made.LastRowCount), err
			}})
		}

		return due, nil
	})
}

// DueRollups is DueCopies for the rollups.
func DueRollups(ctx context.Context, only string) ([]Due, error) {
	return each(ctx, services.From(ctx).Settings.Copies.RollupCount, func(ctx context.Context, sources []int64) ([]Due, error) {
		datasets, err := tenant.Query[models.Dataset](ctx).WhereIn("data_source_id", sources).Pluck[int64](ctx, "id")
		if err != nil {
			return nil, err
		}
		query := tenant.Query[models.DatasetRollup](ctx).WhereIn("dataset_id", datasets)
		if only != "" {
			query = query.WhereEq("ulid", only)
		}
		rollups, err := tenant.Readable(ctx, query)
		if err != nil {
			return nil, err
		}
		var due []Due
		for i := range rollups {
			stored := &rollups[i]
			since := cmp.Or(stored.LastRunAt, &stored.CreatedAt)
			if only == "" && !passed(ctx, stored.Schedule.V, *since) {
				continue
			}
			due = append(due, Due{ULID: stored.ULID, Name: stored.Name, since: *since, Make: func(ctx context.Context) (int64, error) {
				dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", stored.DatasetID).First(ctx)
				if err != nil {
					return 0, err
				}
				opened, err := Open(ctx, &dataset)
				if err != nil {
					return 0, err
				}
				err = opened.Rollup(ctx, stored)

				return count(stored.LastRowCount), err
			}})
		}

		return due, nil
	})
}

// each collects what is due in every organization, from the sources whose rows may be
// copied, and keeps the oldest ones.
func each(ctx context.Context, most int, find func(context.Context, []int64) ([]Due, error)) ([]Due, error) {
	organizations, err := model.Query[models.Organization]().WhereNull("deleted_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var all []Due
	for i := range organizations {
		organization := &organizations[i]
		ctx := tenant.WithOrganization(ctx, organization)
		sources, err := customers.Awake(ctx, tenant.Query[models.DataSource](ctx).WhereEq("row_security_enabled", false)).Pluck[int64](ctx, "id")
		if err != nil {
			return nil, err
		}
		if len(sources) == 0 {
			continue
		}
		due, err := find(ctx, sources)
		if err != nil {
			return nil, err
		}
		for _, one := range due {
			in := one.Make
			one.Make = func(ctx context.Context) (int64, error) { return in(tenant.WithOrganization(ctx, organization)) }
			all = append(all, one)
		}
	}
	slices.SortStableFunc(all, func(a, b Due) int { return a.since.Compare(b.since) })

	return all[:min(len(all), max(1, most))], nil
}

// passed is false for a schedule that cannot be followed.
func passed(ctx context.Context, when schedule.Schedule, since time.Time) bool {
	due, err := when.Due(since, date.Now(ctx))

	return err == nil && due
}

func count(rows *int64) int64 {
	if rows == nil {
		return 0
	}

	return *rows
}

// SweepAll deletes the tables that nothing uses, in the files of every organization.
func SweepAll(ctx context.Context) (int, error) {
	organizations, err := model.Query[models.Organization]().OrderBy("id").Get(ctx)
	total := 0
	for i := range organizations {
		total += len(services.From(ctx).Databases.Sweep(tenant.WithOrganization(ctx, &organizations[i])))
	}

	return total, err
}
