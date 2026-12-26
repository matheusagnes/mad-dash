package connectors

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/engine/connector"
	"app/models"
	"app/services"
	"app/tenant"
)

var going = []string{models.RunWaiting, models.RunReading}

// Ask leaves a run of a table in the queue.
func Ask(ctx context.Context, account *models.ConnectorAccount, table *models.ConnectorTable, kind string, from models.ConnectorProgress) error {
	if !account.Enabled || !table.Enabled {
		return api.Fail(http.StatusConflict, api.ConnectorPaused, "This account is paused.")
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return add(ctx, table, tenant.Author(ctx), kind, from)
	})
	if err != nil {
		return err
	}

	return StartWaiting(ctx)
}

// AskAll asks for every table of an account that is not being read already, and tells how many.
func AskAll(ctx context.Context, account *models.ConnectorAccount) (int, error) {
	return askEach(ctx, account, func(*models.ConnectorTable, connector.Table) (string, *models.ConnectorProgress) {
		return models.RunAsked, &models.ConnectorProgress{}
	})
}

// Redo asks for a period again, of the tables that can be read by period. To is the last day.
func Redo(ctx context.Context, account *models.ConnectorAccount, from, to time.Time) (int, error) {
	count, err := askEach(ctx, account, func(_ *models.ConnectorTable, table connector.Table) (string, *models.ConnectorProgress) {
		switch {
		case table.Mode == connector.Window:
			return models.RunAgain, &models.ConnectorProgress{From: from, Until: to.AddDate(0, 0, 1)}
		case table.Mode == connector.Changed:
			return models.RunAgain, &models.ConnectorProgress{From: from}
		case table.Mode == connector.Whole, table.Here:
			return models.RunAgain, &models.ConnectorProgress{}
		}

		return "", nil // the service does not say how it was
	})
	if err == nil && count == 0 {
		err = api.Fail(http.StatusConflict, api.ConnectorRunning, "Nothing of this account can be read again now.")
	}

	return count, err
}

func askEach(ctx context.Context, account *models.ConnectorAccount, how func(*models.ConnectorTable, connector.Table) (string, *models.ConnectorProgress)) (int, error) {
	described, err := Described(account)
	if err != nil {
		return 0, err
	}
	tables, err := TablesOf(ctx, account.ID)
	if err != nil {
		return 0, err
	}
	count := 0
	for i := range tables {
		kind, from := how(&tables[i], described[tables[i].Stream])
		if from == nil || !tables[i].Enabled {
			continue
		}
		err := Ask(ctx, account, &tables[i], kind, *from)
		if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.ConnectorRunning {
			continue
		}
		if err != nil {
			return count, err
		}
		count++
	}

	return count, nil
}

// add is inside of a transaction with the lock of the organization.
func add(ctx context.Context, table *models.ConnectorTable, by *int64, kind string, from models.ConnectorProgress) error {
	open, err := tenant.Query[models.ConnectorRun](ctx).WhereEq("open_table_id", table.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if open {
		return api.Fail(http.StatusConflict, api.ConnectorRunning, "This table is already being read.")
	}
	run := &models.ConnectorRun{
		ConnectorTableID: table.ID, Kind: kind, RequestedBy: by, Progress: db.NewJSON(from),
		Status: models.RunWaiting, ReadyAt: date.Now(ctx), OpenTableID: &table.ID,
	}
	if err := tenant.Create(ctx, run); err != nil {
		return err
	}

	return model.Update(ctx, table, db.Values{"last_run_id": run.ID})
}

// StartWaiting begins the runs that have a place, of every organization, the oldest first.
func StartWaiting(ctx context.Context) error {
	places := services.From(ctx).Settings.Connectors.AtOnce
	waiting, err := tenant.Unscoped[models.ConnectorRun]("the places are for the whole installation, and each run begins in its organization").
		WhereEq("status", models.RunWaiting).Where("ready_at", "<=", date.Now(ctx)).OrderBy("ready_at").OrderBy("id").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	for i := range waiting {
		taken, err := tenant.Unscoped[models.ConnectorRun]("only the numbers of the places").WhereNotNull("slot").Pluck[int64](ctx, "slot")
		if err != nil {
			return err
		}
		place := int64(0)
		for slot := int64(1); slot <= int64(places) && place == 0; slot++ {
			if !slices.Contains(taken, slot) {
				place = slot
			}
		}
		if place == 0 {
			return nil
		}
		ctx, err := within(ctx, waiting[i].OrganizationID)
		if db.IsNotFound(err) {
			continue
		}
		if err == nil {
			err = begin(ctx, &waiting[i], place)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// begin does nothing when the organization already has its part of the places.
func begin(ctx context.Context, run *models.ConnectorRun, place int64) error {
	mine, err := tenant.Query[models.ConnectorRun](ctx).WhereNotNull("slot").Count(ctx)
	if err != nil || int(mine) >= max(1, services.From(ctx).Settings.Connectors.AtOnce-1) {
		return err
	}
	started := run.StartedAt
	if started == nil {
		started = new(date.Now(ctx))
	}
	count, err := tenant.Query[models.ConnectorRun](ctx).WhereEq("id", run.ID).WhereEq("status", models.RunWaiting).
		Update(ctx, db.Values{"status": models.RunReading, "slot": place, "started_at": started})
	if db.IsUniqueViolation(err) {
		return nil // another server was faster
	}
	if err != nil || count == 0 {
		return err
	}

	return launch(ctx, run)
}

// launch gives a run to the queue. Doing it again changes nothing while it is there.
func launch(ctx context.Context, run *models.ConnectorRun) error {
	_, err := workflow.Attribute("organization", tenant.Organization(ctx).ULID).Attribute("run", run.ULID).
		StartOnce(ctx, "connectors."+run.ULID, Sync{RunID: run.ID})

	return err
}

// within is the organization without a person. Whoever connected the account could do it, and
// that is asked when they do.
func within(ctx context.Context, organization int64) (context.Context, error) {
	found, err := model.Query[models.Organization]().WhereEq("id", organization).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithMembership(ctx, &models.Membership{OrganizationID: found.ID, Organization: &found, Role: models.Admin}), nil
}

// end finishes a run, if nobody did before, and lets the next one begin.
func end(ctx context.Context, run *models.ConnectorRun, status string, values db.Values) error {
	if values == nil {
		values = db.Values{"error": nil, "error_reason": nil}
	}
	values["status"], values["finished_at"], values["slot"], values["open_table_id"] = status, date.Now(ctx), nil, nil
	count, err := tenant.Query[models.ConnectorRun](ctx).WhereEq("id", run.ID).WhereIn("status", going).Update(ctx, values)
	if err != nil {
		return err
	}
	if count > 0 {
		slog.InfoContext(ctx, "The reading of an account ended.", "run", run.ULID, "status", status, "reason", values["error"])
	}

	return StartWaiting(ctx)
}

// cancelOpen stops the run of a table. What it delivered stays, and it delivers nothing more.
func cancelOpen(ctx context.Context, table int64) error {
	_, err := tenant.Query[models.ConnectorRun](ctx).WhereEq("open_table_id", table).
		Update(ctx, db.Values{"status": models.RunCancelled, "finished_at": date.Now(ctx), "slot": nil, "open_table_id": nil})

	return err
}

// Cancel stops everything that is being read of an account.
func Cancel(ctx context.Context, account *models.ConnectorAccount) error {
	tables, err := TablesOf(ctx, account.ID)
	if err != nil {
		return err
	}
	for i := range tables {
		if err := cancelOpen(ctx, tables[i].ID); err != nil {
			return err
		}
	}

	return StartWaiting(ctx)
}

// Runs are the last ones of an account.
func Runs(ctx context.Context, account *models.ConnectorAccount) *model.Builder[models.ConnectorRun] {
	return tenant.Query[models.ConnectorRun](ctx).
		WhereIn("connector_table_id", tenant.Query[models.ConnectorTable](ctx).WhereEq("connector_account_id", account.ID).Select("id")).OrderByDesc("id")
}
