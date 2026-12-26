package lakes

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/customers"
	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// Tick asks for the tables whose time has come, and goes on with whatever a server left in the
// middle. A time that was missed many times is caught up once.
func Tick(ctx context.Context) error {
	now := date.Now(ctx)
	due, err := tenant.Unscoped[models.LakeTable]("the schedule is of the whole installation, and each table is asked for in its organization").
		Where("next_at", "<=", now).OrderBy("next_at").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range due {
		if err := askDue(ctx, &due[i], now); err != nil {
			failed = append(failed, err)
		}
	}

	// One without a workflow was left by a server that stopped between the two.
	running, err := tenant.Unscoped[models.LakeRun]("each one goes on in its organization").WhereNotNull("slot").Get(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for i := range running {
		ctx, err := within(ctx, running[i].OrganizationID)
		if err == nil {
			err = launch(ctx, &running[i])
		}
		if ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	left, err := tenant.Unscoped[models.LakeErasure]("each one goes on in its organization").WhereEq("status", models.LakeErasing).Get(ctx)
	if err != nil {
		failed = append(failed, err)
	}
	for i := range left {
		ctx, err := within(ctx, left[i].OrganizationID)
		if err == nil {
			err = erasing(ctx, &left[i])
		}
		if ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(append(failed, StartWaiting(ctx))...)
}

func askDue(ctx context.Context, table *models.LakeTable, now time.Time) error {
	ctx, err := within(ctx, table.OrganizationID)
	if err != nil {
		return ignoreMissing(err)
	}
	var following *time.Time
	if table.Rhythm != nil {
		next, err := table.Rhythm.V.Next(now)
		if err != nil {
			tenant.Unreadable(ctx, "rhythm", table.ID, err)
		} else {
			following = &next
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Whoever changes it first is who asks.
		count, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", table.ID).WhereEq("next_at", table.NextAt).Update(ctx, db.Values{"next_at": following})
		if err != nil || count == 0 || table.Kept != nil {
			return err
		}
		awake, err := customers.Awake(ctx, tenant.Query[models.DataSource](ctx).WhereEq("id", table.DataSourceID)).Exists(ctx)
		if err != nil || !awake {
			return err
		}
		kind := models.LakeWhole
		if table.Mode == models.LakeChanged && table.Mark != nil {
			kind = models.LakeChanged
		}
		err = add(ctx, table, nil, kind)
		if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeRunning {
			return nil // the last one did not end yet
		}

		return err
	})
}

const undecided = 7 * 24 * time.Hour // until a held run is forgotten

var folderName = regexp.MustCompile(`^[0-9A-Za-z]{26}$`)

// Tidy makes room in the lake of each organization. It goes on after one that fails.
func Tidy(ctx context.Context) error {
	engine, err := Must(ctx)
	if err != nil {
		return err
	}
	homes, err := engine.Lakes()
	if err != nil {
		return err
	}
	var failed []error
	for _, home := range homes {
		if !folderName.MatchString(home) {
			continue
		}
		organization, err := model.Query[models.Organization]().WhereEq("ulid", home).First(ctx)
		if db.IsNotFound(err) {
			slog.InfoContext(ctx, "The lake of an organization that is not there any more was deleted.", "organization", home)
			err = engine.Delete(ctx, home)
		} else if err == nil && organization.DeletedAt == nil {
			err = tidy(tenant.WithOrganization(ctx, &organization))
		}
		if err != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func tidy(ctx context.Context) error {
	engine, settings, home, now := services.From(ctx).Lake, services.From(ctx).Settings, tenant.Organization(ctx).ULID, date.Now(ctx)
	_, err := tenant.Query[models.LakeRun](ctx).WhereEq("status", models.LakeHeld).Where("finished_at", "<", now.Add(-undecided)).
		Update(ctx, db.Values{"status": models.LakeDiscarded})
	if err != nil {
		return err
	}
	// The files are looked for first: a run that begins now is not one of them.
	found, err := engine.Runs(home)
	if err != nil {
		return err
	}
	needed, err := tenant.Query[models.LakeRun](ctx).WhereIn("status", withFiles).Pluck[string](ctx, "ulid")
	if err != nil {
		return err
	}
	making, err := tenant.Query[models.TransformRun](ctx).WhereIn("status", OpenRuns).Get(ctx)
	if err != nil {
		return err
	}
	for i := range making {
		needed = append(needed, making[i].ULID)
	}
	for _, run := range found {
		if slices.Contains(needed, strings.TrimSuffix(run, rowsOfKeys)) {
			continue
		}
		if err := engine.Discard(home, run); err != nil {
			return err
		}
	}
	_, err = tenant.Query[models.LakeRun](ctx).WhereNotIn("status", withFiles).Where("created_at", "<", now.Add(-settings.HistoryAge)).Delete(ctx)
	if err != nil {
		return err
	}

	tables, err := tenant.Query[models.LakeTable](ctx).Get(ctx)
	if err != nil {
		return err
	}
	open, err := tenant.Query[models.LakeRun](ctx).WhereNotNull("open_table_id").Pluck[int64](ctx, "open_table_id")
	if err != nil {
		return err
	}
	if len(making) > 0 {
		generated, err := tenant.Query[models.Transform](ctx).WhereIn("id", tenant.Query[models.TransformRun](ctx).WhereIn("status", OpenRuns).Select("transform_id")).
			WhereNotNull("lake_table_id").Pluck[int64](ctx, "lake_table_id")
		if err != nil {
			return err
		}
		open = append(open, generated...)
	}
	if len(tables) == 0 {
		// One may still be there, if the engine was off when it was deleted.
		if err := engine.Clear(ctx, home); err != nil {
			return err
		}
	}
	keep := lake.Tidying{Versions: int64(settings.Lake.Past), Grace: int64(grace), Arrivals: int64(2 * undecided)}
	stay := []string{}
	for i := range tables {
		if tables[i].PublishedAt != nil || slices.Contains(open, tables[i].ID) {
			stay = append(stay, tables[i].Name)
		}
	}

	if len(stay) > 0 {
		keep.Tables = &stay
	}

	if err := engine.Tidy(ctx, home, keep); err != nil {
		return err
	}
	lost, err := engine.Missing(ctx, home)
	if err != nil || len(lost) == 0 {
		return err
	}
	slog.WarnContext(ctx, "Tables of the lake lost files, and are copied again.", "organization", home, "tables", lost)

	return mend(ctx, tables, lost)
}

// mend asks for all the rows of the tables that lost files, whatever their rhythm is.
func mend(ctx context.Context, tables []models.LakeTable, lost []string) error {
	var made []int64
	for i := range tables {
		table := &tables[i]
		if !slices.Contains(lost, table.Name) {
			continue
		}
		if table.Generated {
			made = append(made, table.ID)

			continue
		}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := tenant.Lock(ctx); err != nil {
				return err
			}

			return add(ctx, table, nil, models.LakeWhole)
		})
		// One that is running finds out by itself.
		if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeRunning {
			err = nil
		}
		if err != nil {
			return err
		}
	}
	if err := remake(ctx, made); err != nil {
		return err
	}

	return StartWaiting(ctx)
}
