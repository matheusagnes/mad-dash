// Package prepared makes the tables that answer in place of a data source, the copy of a
// model and its rollups, and chooses the one that answers each question.
package prepared

import (
	"context"
	"crypto/rand"
	"errors"
	"iter"
	"net/http"
	"reflect"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/background"
	"app/copies"
	"app/engine/failure"
	"app/engine/rollup"
	"app/engine/schedule"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Model is a model with what its tables are made from.
type Model struct {
	Dataset *models.Dataset
	Opened  *sqlgen.Model
	Source  *models.DataSource
}

// Open reads the model of a dataset, and its source.
func Open(ctx context.Context, dataset *models.Dataset) (*Model, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The model's data source no longer exists.")
	}
	if err != nil {
		return nil, err
	}
	opened, err := semantic.Open(dataset)

	return &Model{dataset, opened, &source}, err
}

func (m *Model) source(ctx context.Context) (rollup.Source, error) {
	connection, err := rowaccess.Fingerprint(m.Source)
	from := rollup.Source{Model: m.Opened, Connection: connection, Engine: m.Source.Engine}
	from.Week = tenant.Organization(ctx).Formats().Week()
	if zone := tenant.Organization(ctx).Timezone; zone != nil {
		from.Timezone = *zone
	}
	if err == nil {
		from.Today, err = tenant.Today(ctx)
	}

	return from, err
}

// MustManage refuses whoever may not know of the copies of an organization.
func MustManage(ctx context.Context) error {
	may, err := rowaccess.MayUseCopies(ctx)
	if err == nil && !may {
		err = api.Fail(http.StatusForbidden, api.AuthForbidden,
			"Global stored copies require an administrator while row security is in use.",
			map[string]string{"reason": "row_scope_acceleration_admin"})
	}

	return err
}

// MustBeOn refuses to make a table in an installation that has none.
func MustBeOn(ctx context.Context) error {
	if services.From(ctx).Settings.Copies.Enabled {
		return nil
	}

	return api.Fail(http.StatusUnprocessableEntity, api.MaterializationDisabled,
		"Dataset materialization is switched off on this server.", map[string]string{"reason": "feature_disabled"})
}

// Copy makes the copy of the model again, and tells in m how it went.
func (m *Model) Copy(ctx context.Context) error {
	from, err := m.source(ctx)
	if err != nil {
		return err
	}
	table, err := rollup.NewCopy(from)
	id := m.Dataset.ID

	return m.make(ctx, table, err, making{
		task: models.CopiesTask, name: copies.CopyName, limits: services.From(ctx).Settings.Copies.Limits, origin: "materialize",
		store: func(ctx context.Context, result result) error {
			row, err := tenant.Query[models.Dataset](ctx).WhereEq("id", id).LockForUpdate().First(ctx)
			if err != nil {
				return err
			}
			copied, err := row.Copy()
			if err != nil {
				return err
			}
			if copied.Mode != "table" {
				return errChanged
			}
			copied.LastRunAt, copied.LastRowCount = &result.at, result.rows
			copied.Status, copied.Error, copied.Token, copied.Fingerprint = result.status, result.problem, result.token, result.fingerprint
			if err := saveCopy(ctx, &row, copied); err != nil {
				return err
			}
			*m.Dataset = row

			return nil
		},
	})
}

var errOfTheLake = api.Fail(http.StatusUnprocessableEntity, api.LakeInvalid, "A model of the lake reads a copy already, and needs no other.",
	map[string]string{"field": "mode"})

// Configure chooses when the copy of a model is made, or that there is none, with nil.
func Configure(ctx context.Context, dataset *models.Dataset, when *schedule.Schedule) error {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		row, err := tenant.Query[models.Dataset](ctx).WhereEq("id", dataset.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		copied, err := row.Copy()
		if err != nil {
			return err
		}
		if when != nil {
			count, err := tenant.Query[models.DataSource](ctx).WhereEq("id", row.DataSourceID).WhereEq("engine", models.LakeEngine).Count(ctx)
			if err != nil {
				return err
			}
			if count > 0 {
				return errOfTheLake
			}
		}
		if when == nil {
			copied = models.Materialization{Mode: "off", Status: "idle"}
		} else {
			copied.Mode, copied.Schedule = "table", when
		}
		if err := saveCopy(ctx, &row, copied); err != nil {
			return err
		}
		*dataset = row

		return nil
	})
	if err == nil && when == nil {
		services.From(ctx).Databases.Sweep(ctx)
	}

	return err
}

func saveCopy(ctx context.Context, dataset *models.Dataset, copied models.Materialization) error {
	stored, err := copied.Stored()
	if err != nil {
		return err
	}

	// The model is the same: it does not go to the top of the lists.
	return model.Update(ctx, dataset, db.Values{"materialization": stored, "updated_at": tenant.SameMoment})
}

// Rollup makes the table of a rollup of the model again, and tells in stored how it went.
func (m *Model) Rollup(ctx context.Context, stored *models.DatasetRollup) error {
	from, err := m.source(ctx)
	if err != nil {
		return err
	}
	table, err := rollup.New(from, stored.Definition.V)
	settings := services.From(ctx).Settings.Copies
	settings.Limits.Rows = settings.RollupRows
	definition := stored.Definition

	return m.make(ctx, table, err, making{
		task: models.RollupsTask, name: copies.RollupName, limits: settings.Limits, origin: "rollup",
		store: func(ctx context.Context, result result) error {
			row, err := tenant.Query[models.DatasetRollup](ctx).WhereEq("id", stored.ID).LockForUpdate().First(ctx)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(row.Definition, definition) {
				return errChanged
			}
			if err := model.Update(ctx, &row, db.Values{
				"last_run_at": result.at, "last_row_count": result.rows, "status": result.status,
				"error": result.problem, "token": result.token, "definition_hash": result.fingerprint, "updated_at": tenant.SameMoment,
			}); err != nil {
				return err
			}
			*stored = row

			return nil
		},
	})
}

type making struct {
	task   models.Task
	name   func(version string) string
	limits copies.Limits
	origin string
	// store writes how it went in the row of the table, or gives errChanged when the row
	// asks for something else now.
	store func(context.Context, result) error
}

type result struct {
	at          time.Time
	status      string
	problem     *string
	rows        *int64
	token       *string
	fingerprint string
}

// errChanged ends the work quietly: somebody changed or deleted what it was for.
var errChanged = errors.New("prepared: it changed while its table was made")

// make writes the table under a new name. When that fails nothing answers from the one
// before: it is older than people were told.
func (m *Model) make(ctx context.Context, table fingerprinted, problem error, making making) error {
	if err := MustBeOn(ctx); err != nil {
		return err
	}
	if m.Source.RowSecurityEnabled {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "The rows of a protected data source are not copied.",
			map[string]string{"reason": "row_scope_not_copied"})
	}
	if m.Source.Engine == models.LakeEngine {
		return errOfTheLake
	}
	databases := services.From(ctx).Databases
	defer databases.Sweep(ctx)

	run := background.Run{Task: making.task, Kind: models.DatasetKind, SubjectID: m.Dataset.ID, Began: date.Now(ctx)}
	err := problem
	if err == nil {
		token := strings.ToLower(rand.Text())
		origin := sources.Origin{Name: making.origin, DatasetID: &m.Dataset.ID}
		from := func(ctx context.Context, query *sqlgen.Query) iter.Seq2[[]any, error] {
			return databases.Everything(ctx, m.Source, query, origin)
		}
		err = databases.Copies(tenant.Organization(ctx)).Make(ctx, making.name(token), table, from, making.limits,
			func(ctx context.Context, size copies.Size) error {
				return m.unchanged(ctx, func(ctx context.Context) error {
					return making.store(ctx, result{
						at: date.Now(ctx).UTC().Truncate(time.Second), status: "ok", rows: new(int64(size.Rows)), token: &token, fingerprint: table.Fingerprint(),
					})
				})
			})
	}
	if errors.Is(err, errChanged) {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return err // whoever asked left
	}
	background.Ended(ctx, run, err)
	if err == nil {
		return nil
	}

	failed := m.unchanged(context.WithoutCancel(ctx), func(ctx context.Context) error {
		return making.store(ctx, result{at: date.Now(ctx).UTC().Truncate(time.Second), status: "error", problem: new(Told(err))})
	})
	if failed == nil || errors.Is(failed, errChanged) {
		return err
	}

	return errors.Join(err, failed)
}

type fingerprinted interface {
	copies.Table
	Fingerprint() string
}

// unchanged stores something when the model and the source are still the ones that the
// table was made from.
func (m *Model) unchanged(ctx context.Context, store func(context.Context) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", m.Source.ID).LockForUpdate().First(ctx)
		if err == nil {
			_, err = tenant.Query[models.Dataset](ctx).WhereEq("id", m.Dataset.ID).
				WhereEq("definition_hash", m.Dataset.DefinitionHash).WhereEq("data_source_id", source.ID).LockForUpdate().First(ctx)
		}
		if err == nil {
			var before, now string
			before, err = rowaccess.Fingerprint(m.Source)
			if err == nil {
				now, err = rowaccess.Fingerprint(&source)
			}
			if before != now || !source.HasCopies() {
				err = errors.Join(errChanged, err)
			}
		}
		if err == nil {
			err = store(ctx)
		}
		if db.IsNotFound(err) {
			return errChanged
		}

		return err
	})
}

// Told is what everybody who sees the model may read of an error. The words of a database
// are not for them.
func Told(err error) string {
	if known, ok := errors.AsType[*api.Error](err); ok {
		return known.Message
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Message
	}

	return "The copy could not be written."
}
