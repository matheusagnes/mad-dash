package lakes

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// AccountColumn says whose a row is, in the tables that connected accounts share.
const AccountColumn = "account_id"

// insist is how long what has to be taken out of the lake waits to be tried again.
const insist = time.Hour

// AccountRead brings the new rows of an account to the tables that are copied from time to time. The
// ones of the other accounts stay as they are. Without an account it is the whole table.
func AccountRead(ctx context.Context, source int64, name, account string) error {
	return arrived(ctx, source, name, account, false, func(table *models.LakeTable) bool { return table.Rhythm != nil })
}

// AccountGone takes the rows of an account out of the lake, and out of what the lake had before.
// Without an account it is the whole table that is not there any more.
func AccountGone(ctx context.Context, source int64, name, account string) error {
	return arrived(ctx, source, name, account, true, func(*models.LakeTable) bool { return true })
}

// ColumnGone is for a column that somebody chose not to read any more, and that nobody may find in the
// lake either.
func ColumnGone(ctx context.Context, source int64, name, column string) error {
	tables, err := copies(ctx, source, name)
	if err != nil {
		return err
	}
	for i := range tables {
		columns := slices.Clone(tables[i].Columns.V)
		for at := range columns {
			columns[at].Gone = columns[at].Gone || columns[at].Source() == column && !tables[i].Needs(columns[at].Name)
		}
		if err := model.Update(ctx, &tables[i], db.Values{"columns": db.NewJSON(columns)}); err != nil {
			return err
		}
	}

	return arrived(ctx, source, name, "", true, func(table *models.LakeTable) bool {
		return slices.ContainsFunc(copied(table), func(had lake.Column) bool { return had.Source() == column })
	})
}

// copies are the tables of the lake that a table of a source is copied to.
func copies(ctx context.Context, source int64, name string) ([]models.LakeTable, error) {
	return tenant.Query[models.LakeTable](ctx).WhereEq("data_source_id", source).WhereEq("source_table", name).WhereEq("generated", false).Get(ctx)
}

func arrived(ctx context.Context, source int64, name, account string, gone bool, is func(*models.LakeTable) bool) error {
	tables, err := copies(ctx, source, name)
	if err != nil {
		return err
	}
	told := false
	for i := range tables {
		if !is(&tables[i]) {
			continue
		}
		told = true
		if err := note(ctx, &tables[i], account, gone); err != nil {
			return err
		}
		if gone {
			// Somebody could still let its rows in.
			if err := forgetHeld(ctx, &tables[i]); err != nil {
				return err
			}
		}
	}
	if !told {
		return nil
	}

	return StartWaiting(ctx)
}

// note leaves an arrival for when the table has no other run. It takes the place of the one that was
// there, so a run that began before does not answer for it.
func note(ctx context.Context, table *models.LakeTable, account string, gone bool) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		before, err := tenant.Query[models.LakeArrival](ctx).WhereEq("lake_table_id", table.ID).WhereEq("account", account).Get(ctx)
		if err != nil {
			return err
		}
		for i := range before {
			gone = gone || before[i].Gone
			if _, err := tenant.Query[models.LakeArrival](ctx).WhereEq("id", before[i].ID).Delete(ctx); err != nil {
				return err
			}
		}

		return tenant.Create(ctx, &models.LakeArrival{LakeTableID: table.ID, Account: account, Gone: gone, ReadyAt: date.Now(ctx)})
	})
}

// beginArrivals gives a run to each table that has rows of an account to bring or to take away, and
// none going on.
func beginArrivals(ctx context.Context) error {
	if services.From(ctx).Lake == nil {
		return nil
	}
	waiting, err := tenant.Unscoped[models.LakeArrival]("the queue is of the whole installation, and each run is made in its organization").
		Where("ready_at", "<=", date.Now(ctx)).
		WhereNotExists(db.Table("lake_runs").WhereColumn("lake_runs.organization_id", "=", "lake_arrivals.organization_id").
			WhereColumn("lake_runs.open_table_id", "=", "lake_arrivals.lake_table_id")).
		OrderBy("ready_at").OrderBy("id").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range waiting {
		ctx, err := within(ctx, waiting[i].OrganizationID)
		if err == nil {
			err = beginArrival(ctx, waiting[i].ID)
		}
		failed = append(failed, ignoreMissing(err))
	}

	return errors.Join(failed...)
}

func beginArrival(ctx context.Context, id int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		arrival, err := tenant.Query[models.LakeArrival](ctx).WhereEq("id", id).First(ctx)
		if err != nil {
			return err
		}
		table, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", arrival.LakeTableID).First(ctx)
		if err != nil {
			return err
		}
		open, err := tenant.Query[models.LakeRun](ctx).WhereEq("open_table_id", table.ID).Exists(ctx)
		if err != nil || open {
			return err
		}
		if table.PublishedAt == nil || table.Kept != nil && !arrival.Gone {
			// Its first copy brings whatever there is then, and so does the next one of a table that
			// went back.
			_, err := tenant.Query[models.LakeArrival](ctx).WhereEq("id", id).Delete(ctx)

			return err
		}
		if _, err := tenant.Query[models.LakeArrival](ctx).WhereEq("id", id).Update(ctx, db.Values{"ready_at": date.Now(ctx).Add(insist)}); err != nil {
			return err
		}
		run := &models.LakeRun{Kind: models.LakeAccount, ArrivalID: &arrival.ID, Account: &arrival.Account}
		if arrival.Account == "" || !apart(&table) || table.ForgetPast {
			run.Kind, run.Account = models.LakeWhole, nil
		}
		if arrival.Gone {
			run.Kind = models.LakeForget
		}

		return addRun(ctx, &table, run)
	})
}

// apart tells whether the lake knows whose each row is.
func apart(table *models.LakeTable) bool {
	column := columnOf(table, AccountColumn)

	return column != nil && column.Treatment == lake.Keep && table.Fields != nil &&
		slices.ContainsFunc(table.Fields.V, func(field lake.Field) bool { return field.Name == AccountColumn })
}

// settle forgets the arrival that a run was for. What has to go away stays until it is gone.
func settle(ctx context.Context, run *models.LakeRun, status string) error {
	if run.ArrivalID == nil {
		return nil
	}
	query := tenant.Query[models.LakeArrival](ctx).WhereEq("id", *run.ArrivalID)
	if status != models.LakePublished {
		query = query.WhereEq("gone", false)
	}
	_, err := query.Delete(ctx)

	return err
}

// emptied tells whether the table that a run takes rows from is not there any more, so there is nothing
// to read.
func (j *job) emptied() (bool, error) {
	if j.run.Kind != models.LakeForget {
		return false, nil
	}
	if j.source == nil {
		return true, nil
	}
	_, err := j.columns(0) // what is remembered may be from before
	if sourceGone(err) {
		return true, nil
	}

	return false, err
}

// publishEmpty goes to the publication without any row.
func (j *job) publishEmpty() (next, error) {
	j.run.Progress.V = models.LakeProgress{Planned: true, Ready: true, Print: hider(j.ctx).Prints()[0], Columns: slices.Clone(j.table.Columns.V)}
	_, err := j.running().Update(j.ctx, db.Values{"progress": j.run.Progress, "error": nil})

	return publish, err
}
