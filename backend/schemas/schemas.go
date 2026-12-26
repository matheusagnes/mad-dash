// Package schemas keeps what is remembered of the tables of the data sources from getting old.
package schemas

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/background"
	"app/models"
	"app/services"
	"app/tenant"
)

// Sync reads again the tables of a data source before what is remembered of them is
// too old, so that nobody waits for it. It also finds out whether the source answers.
type Sync struct{ DataSourceID int64 }

func (Sync) JobName() string { return "schemas.sync" }

// Once is enough: the next time is in a few hours, and a server in trouble has enough.
func (Sync) JobOptions() queue.Options {
	return queue.Options{Tries: 1, Timeout: 5 * time.Minute, UniqueFor: 6 * time.Hour}
}
func (j Sync) UniqueID() string { return strconv.FormatInt(j.DataSourceID, 10) }

func (j Sync) Handle(ctx context.Context) error {
	source, err := tenant.Unscoped[models.DataSource]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", source.OrganizationID).WhereNull("deleted_at").First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	ctx = tenant.WithOrganization(ctx, &organization)

	run := background.Run{Task: models.TablesTask, Kind: models.SourceKind, SubjectID: source.ID, Began: date.Now(ctx)}
	status := "online"
	err = services.From(ctx).Databases.Remember(ctx, &source)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return err // it is this server that stops
		}
		status = "offline"
		// Without the words of the database, which tell the user and the address.
		slog.WarnContext(ctx, "The tables of a data source could not be read.", "source", source.ULID, "reason", api.Envelope(err).Code)
	}
	background.Ended(ctx, run, err)

	return model.Update(context.WithoutCancel(ctx), &source, db.Values{"status": status, "last_checked_at": date.Now(ctx)})
}

// All are the data sources of every organization, or the one with a ULID.
func All(ctx context.Context, only string) ([]models.DataSource, error) {
	organizations := db.Table("organizations").WhereNull("deleted_at").Select("id")
	query := tenant.Unscoped[models.DataSource]("the schedule is for every organization").WhereIn("organization_id", organizations)
	if only != "" {
		query = query.WhereEq("ulid", only)
	}

	return query.OrderBy("id").Get(ctx)
}

// Queue puts them in the queue: one that is slow does not make the others wait.
func Queue(ctx context.Context, only string) (int, error) {
	sources, err := All(ctx, only)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, source := range sources {
		_, err := queue.Dispatch(ctx, Sync{source.ID})
		failures = append(failures, err)
	}

	return len(sources), errors.Join(failures...)
}
