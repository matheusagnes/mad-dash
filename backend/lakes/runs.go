package lakes

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/models"
	"app/services"
	"app/tenant"
)

// going are the states of a run that is not over, and withFiles the ones that may have files.
var (
	going     = []string{models.LakeWaiting, models.LakeReading, models.LakePublishing}
	withFiles = append(slices.Clone(going), models.LakeHeld)
)

// Why a run failed. The other reasons are the codes of the queries of a source.
const (
	noSource      = "lake.no_source"      // it is in the trash, or its rows may not be copied any more
	sourceChanged = "lake.source_changed" // the table, its key or the column of what changed is not there
	noKey         = "lake.no_key"         // too many rows for a table without one
	tooManyRows   = "lake.too_many_rows"
	tooLong       = "lake.too_long"
	noSpace       = "lake.no_space"
	typesChanged  = "lake.types_changed" // the columns do not fit in the published table
	engineFailed  = "lake.engine_failed"
	engineMemory  = "lake.engine_memory"
	engineOff     = "lake.engine_off"
	unexpected    = "internal.unexpected"
)

// Ask leaves a run of a table in the queue. By a schedule, nobody asked for it.
func Ask(ctx context.Context, table *models.LakeTable, by *int64, whole bool) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	kind := models.LakeWhole
	if !whole && table.Mode == models.LakeChanged && table.Mark != nil {
		kind = models.LakeChanged
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return add(ctx, table, by, kind)
	})
	if err != nil {
		return err
	}

	return StartWaiting(ctx)
}

// add is inside of a transaction with the lock of the organization.
func add(ctx context.Context, table *models.LakeTable, by *int64, kind string) error {
	open, err := tenant.Query[models.LakeRun](ctx).WhereEq("open_table_id", table.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if open {
		return api.Fail(http.StatusConflict, api.LakeRunning, "This table is already being copied.")
	}

	run := &models.LakeRun{
		LakeTableID: table.ID, DataSourceID: table.DataSourceID, Kind: kind, RequestedBy: by,
		Status: models.LakeWaiting, ReadyAt: date.Now(ctx), OpenTableID: &table.ID,
	}
	if err := tenant.Create(ctx, run); err != nil {
		return err
	}

	return model.Update(ctx, table, db.Values{"last_run_id": run.ID})
}

// StartWaiting begins the runs that have a place, of every organization, the oldest first.
func StartWaiting(ctx context.Context) error {
	limits := services.From(ctx).Settings.Lake
	waiting, err := tenant.Unscoped[models.LakeRun]("the places are for the whole installation, and each run begins in its organization").
		WhereEq("status", models.LakeWaiting).Where("ready_at", "<=", date.Now(ctx)).OrderBy("ready_at").OrderBy("id").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	for i := range waiting {
		taken, err := tenant.Unscoped[models.LakeRun]("only the numbers of the places").WhereNotNull("slot").Pluck[int64](ctx, "slot")
		if err != nil {
			return err
		}
		place := int64(0)
		for slot := int64(1); slot <= int64(limits.Copies); slot++ {
			if !slices.Contains(taken, slot) {
				place = slot

				break
			}
		}
		if place == 0 {
			return nil
		}
		run := &waiting[i]
		ctx, err := within(ctx, run.OrganizationID)
		if err != nil {
			if db.IsNotFound(err) {
				continue
			}

			return err
		}
		if err := begin(ctx, run, place); err != nil {
			return err
		}
	}

	return nil
}

// begin does nothing when the run has to go on waiting.
func begin(ctx context.Context, run *models.LakeRun, place int64) error {
	opens, err := opens(ctx, run.DataSourceID)
	if err != nil {
		return err
	}
	if opens.After(date.Now(ctx)) {
		_, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereEq("status", models.LakeWaiting).Update(ctx, db.Values{"ready_at": opens})

		return err
	}
	began := false
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		running, err := tenant.Query[models.LakeRun](ctx).WhereNotNull("slot").Get(ctx)
		if err != nil {
			return err
		}
		if len(running) >= services.From(ctx).Settings.Lake.PerHome ||
			slices.ContainsFunc(running, func(other models.LakeRun) bool { return other.DataSourceID == run.DataSourceID }) {
			return nil
		}
		started := run.StartedAt
		if started == nil {
			started = new(date.Now(ctx))
		}
		count, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereEq("status", models.LakeWaiting).
			Update(ctx, db.Values{"status": models.LakeReading, "slot": place, "reading_source_id": run.DataSourceID, "started_at": started})
		began = count > 0

		return err
	})
	if db.IsUniqueViolation(err) {
		return nil // another server was faster
	}
	if err != nil || !began {
		return err
	}

	return launch(ctx, run)
}

// launch gives a run to the queue. Doing it again changes nothing while it is there.
func launch(ctx context.Context, run *models.LakeRun) error {
	_, err := workflow.Attribute("organization", tenant.Organization(ctx).ULID).Attribute("run", run.ULID).
		StartOnce(ctx, "lakes."+run.ULID, Copy{RunID: run.ID})

	return err
}

// within is the organization without a person. Whoever chose the table could read all of it, and
// that is asked when they do.
func within(ctx context.Context, organization int64) (context.Context, error) {
	found, err := model.Query[models.Organization]().WhereEq("id", organization).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithMembership(ctx, &models.Membership{OrganizationID: found.ID, Organization: &found, Role: models.Admin}), nil
}

// end finishes a run, if nobody did before, and lets the next one begin.
func end(ctx context.Context, run *models.LakeRun, status string, values db.Values) error {
	if values == nil {
		values = db.Values{}
	}
	values["status"], values["finished_at"] = status, date.Now(ctx)
	values["slot"], values["reading_source_id"], values["open_table_id"] = nil, nil, nil
	count, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereIn("status", going).Update(ctx, values)
	if err != nil {
		return err
	}
	if count > 0 {
		slog.InfoContext(ctx, "A copy to the lake ended.", "run", run.ULID, "status", status, "reason", values["error"])
	}
	if status != models.LakeHeld {
		if err := discard(ctx, run); err != nil {
			return err
		}
	}

	return StartWaiting(ctx)
}

func discard(ctx context.Context, run *models.LakeRun) error {
	engine := services.From(ctx).Lake
	if engine == nil {
		return nil
	}

	return engine.Discard(tenant.Organization(ctx).ULID, run.ULID)
}

// FindRun gives a run of a table.
func FindRun(ctx context.Context, table *models.LakeTable, ulid string) (*models.LakeRun, error) {
	run, err := tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereEq("ulid", ulid).First(ctx)

	return &run, err
}

// Cancel stops a run. What was published before stays as it is.
func Cancel(ctx context.Context, run *models.LakeRun) error {
	if run.Status != models.LakeWaiting && run.Status != models.LakeReading {
		return over(run)
	}
	count, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereIn("status", []string{models.LakeWaiting, models.LakeReading}).
		Update(ctx, db.Values{"status": models.LakeCancelled, "finished_at": date.Now(ctx), "slot": nil, "reading_source_id": nil, "open_table_id": nil})
	if err != nil {
		return err
	}
	if count == 0 {
		return over(run)
	}
	// A part that is being read finds out when it ends, and deletes its file.
	if err := discard(ctx, run); err != nil {
		return err
	}

	return StartWaiting(ctx)
}

// Decide is what a person does with a run that a check held: publish it as it is, or forget it.
func Decide(ctx context.Context, table *models.LakeTable, run *models.LakeRun, publish bool) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	if run.Status != models.LakeHeld {
		return over(run)
	}
	if !publish {
		_, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereEq("status", models.LakeHeld).Update(ctx, db.Values{"status": models.LakeDiscarded})
		if err != nil {
			return err
		}

		return discard(ctx, run)
	}
	count, err := tenant.Query[models.LakeRun](ctx).WhereEq("id", run.ID).WhereEq("status", models.LakeHeld).Update(ctx, db.Values{
		"status": models.LakeWaiting, "anyway": true, "ready_at": date.Now(ctx), "finished_at": nil, "open_table_id": table.ID,
	})
	if db.IsUniqueViolation(err) {
		return api.Fail(http.StatusConflict, api.LakeRunning, "This table is already being copied.")
	}
	if err != nil {
		return err
	}
	if count == 0 {
		return over(run)
	}

	return StartWaiting(ctx)
}

func over(run *models.LakeRun) error {
	return api.Fail(http.StatusConflict, api.LakeRunning, fmt.Sprintf("This copy is %s, and that cannot be done any more.", run.Status))
}
