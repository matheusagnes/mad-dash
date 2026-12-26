package lakes

import (
	"context"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// Current is the run that made the table what it is now, or 0.
func Current(ctx context.Context, table *models.LakeTable) (int64, error) {
	run, err := tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereEq("status", models.LakePublished).WhereNotNull("receipt").OrderByDesc("id").First(ctx)

	return run.ID, ignoreMissing(err)
}

// HasVersion tells whether the lake still has the table as a run left it. The engine has the last word.
func HasVersion(ctx context.Context, table *models.LakeTable, run *models.LakeRun) bool {
	if run.Status != models.LakePublished || run.FinishedAt == nil || run.Fields == nil || run.Receipt == nil {
		return false
	}
	// The codes of another key would not be the ones of the rows that come next.
	if table.PublishedAt == nil || table.ForgetPast || hasCodes(table) && run.Progress.V.Print != hider(ctx).Prints()[0] {
		return false
	}

	return run.FinishedAt.After(date.Now(ctx).Add(-services.From(ctx).Settings.Lake.Past)) && (table.PastRunID == nil || run.ID > *table.PastRunID)
}

// pastGone is after the lake forgot what every table of the organization had been.
func pastGone(ctx context.Context) error {
	last, err := lastRun(ctx)
	if err != nil {
		return err
	}
	_, err = tenant.Query[models.LakeTable](ctx).Update(ctx, db.Values{"past_run_id": last})

	return err
}

// lastRun is the newest one of the organization, by its id. Two of them may end at the same moment.
func lastRun(ctx context.Context) (int64, error) {
	last, err := tenant.Query[models.LakeRun](ctx).Max[*int64](ctx, "id")
	if err != nil || last == nil {
		return 0, err
	}

	return *last, nil
}

// GoBack asks for the table as a run left it.
func GoBack(ctx context.Context, table *models.LakeTable, run *models.LakeRun) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	current, err := Current(ctx, table)
	if err != nil {
		return err
	}
	if run.ID == current || !HasVersion(ctx, table, run) {
		return api.Fail(http.StatusConflict, api.LakeVersionGone, "The lake does not have the table as this copy left it any more.")
	}
	version := models.LakeVersion{Run: run.ULID, At: *run.FinishedAt}
	if run.Progress.V.Missing > 0 {
		version.Run += rowsOfKeys
	}
	if run.Version != nil {
		version.At = run.Version.V.At
	}
	err = audit.Change(ctx, models.LakeWentBack, audit.OfLakeTable(table), map[string]any{"version": *api.Time(&version.At)}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return addRun(ctx, table, &models.LakeRun{Kind: models.LakeBack, RequestedBy: tenant.Author(ctx), Version: new(db.NewJSON(version)), Fields: run.Fields})
	})
	if err != nil {
		return err
	}

	return StartWaiting(ctx)
}

// wentBack ends the run of a GoBack. The next copy brings all of the rows: nobody knows which ones
// changed since the version.
func (j *job) wentBack(receipt *lake.Receipt) error {
	fields := slices.Clone(j.run.Fields.V)
	for i := range fields {
		// What is known of a column since then counts too.
		for _, column := range j.table.Columns.V {
			same := column.Name == fields[i].Name || column.Source() == fields[i].From
			if same && column.Treatment == lake.Keep && fields[i].As == lake.Keep && fields[i].Open == "" {
				fields[i].Open = column.Personal
			}
		}
	}
	values := db.Values{
		"rows": receipt.Rows, "bytes": receipt.Bytes, "published_at": date.Now(j.ctx), "fields": db.NewJSON(fields), "mark": nil, "kept": j.run.Version,
	}
	if err := model.Update(j.ctx, j.table, values); err != nil {
		return err
	}
	if err := forgetHeld(j.ctx, j.table); err != nil {
		return err
	}
	if err := end(j.ctx, j.run, models.LakePublished, db.Values{"receipt": new(db.NewJSON(*receipt)), "fields": j.table.Fields, "error": nil}); err != nil {
		return err
	}
	tell(j.ctx)

	return nil
}

// Days is the period from the beginning of a day to the end of another one, in the time zone of the
// organization when the column has one.
func Days(ctx context.Context, table *models.LakeTable, name, from, to string) (*lake.Period, error) {
	column := columnOf(table, name)
	if column == nil || column.Gone || column.Treatment != lake.Keep || column.Type != lake.Date && column.Type != lake.Timestamp && column.Type != lake.Moment {
		return nil, refused("period", "Choose a column with a date, which is copied as it is.")
	}
	clock := time.UTC
	if column.Type == lake.Moment {
		var err error
		if clock, err = tenant.Organization(ctx).Clock(); err != nil {
			return nil, err
		}
	}
	first, err := time.ParseInLocation(time.DateOnly, from, clock)
	if err != nil {
		return nil, refused("period", "This is not a day.")
	}
	last, err := time.ParseInLocation(time.DateOnly, to, clock)
	if err != nil || last.Before(first) {
		return nil, refused("period", "The last day comes after the first one.")
	}
	last = last.AddDate(0, 0, 1)
	if column.Type == lake.Moment {
		const layout = "2006-01-02 15:04:05+00:00"

		return &lake.Period{Column: name, From: first.UTC().Format(layout), To: last.UTC().Format(layout)}, nil
	}

	return &lake.Period{Column: name, From: first.Format(time.DateOnly), To: last.Format(time.DateOnly)}, nil
}

// AskPeriod reads the rows of some days again. The other ones stay as they are.
func AskPeriod(ctx context.Context, table *models.LakeTable, period *lake.Period) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	if table.PublishedAt == nil {
		return refused("period", "Nothing of this table was copied yet. Copy all of it first.")
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return addRun(ctx, table, &models.LakeRun{Kind: models.LakePeriod, RequestedBy: tenant.Author(ctx), Period: new(db.NewJSON(*period))})
	})
	if err != nil {
		return err
	}

	return StartWaiting(ctx)
}

// RowsIn is how many rows the lake has of a period.
func RowsIn(ctx context.Context, table *models.LakeTable, period *lake.Period) (int64, error) {
	if table.PublishedAt == nil {
		return 0, nil
	}
	column := quoted(period.Column)

	return countWhere(ctx, table, " WHERE "+column+" >= ? AND "+column+" < ?", period.From, period.To)
}
