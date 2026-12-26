package prepared

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/copies"
	"app/engine/model"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Used tells which table answered, and how old its rows are.
type Used struct {
	Rollup *rollup.Named // nil for the copy of the model
	At     time.Time
}

// table is one that may answer now.
type table struct {
	Used
	stored rollup.Stored
	rows   int64
	open   func(rollup.Source, []model.Metric) (asker, error)
}

type asker interface {
	Ask(rollup.Stored, sqlgen.Question, sqlgen.Options) (*sqlgen.Query, rollup.Reason, error)
}

// Answer asks the smallest rollup that can answer, and then the copy. It gives nil when
// the source has to. The question may use the extra metrics, and the options are the ones
// for the source.
func (m *Model) Answer(ctx context.Context, question sqlgen.Question, extra []model.Metric, options sqlgen.Options, origin sources.Origin, keep sources.Keep) (*sources.Answer, *Used, error) {
	if m.Dataset.ID == 0 || !m.Source.HasCopies() || sources.ReadsOwn(ctx, m.Source) || !services.From(ctx).Settings.Copies.Enabled {
		return nil, nil, nil
	}
	if may, err := rowaccess.MayUseCopies(ctx); err != nil || !may {
		return nil, nil, err
	}
	tables, err := m.tables(ctx)
	if err != nil || len(tables) == 0 {
		return nil, nil, err
	}
	from, err := m.source(ctx)
	if err != nil {
		return nil, nil, err
	}
	options.Rows = sqlgen.EveryRow

	for _, table := range tables {
		open, err := table.open(from, extra)
		if err != nil {
			continue // the model of now does not have what it was made of
		}
		query, _, err := open.Ask(table.stored, question, options)
		if err != nil {
			return nil, nil, nil // the source says what is wrong with the question
		}
		if query == nil {
			continue
		}
		answer, err := services.From(ctx).Databases.ReadCopy(ctx, m.Source, query, origin, keep)
		if err == nil {
			return answer, &table.Used, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		slog.InfoContext(ctx, "A copy did not answer, and its source has to.", "table", table.stored.Table, "error", err)
	}

	return nil, nil, nil
}

// tables are the ones that are recent enough, from the smallest rollup to the copy. What
// is kept of the model is read now: a published dashboard has the model of that day.
func (m *Model) tables(ctx context.Context) ([]table, error) {
	now, age := date.Now(ctx), services.From(ctx).Settings.Copies.Age
	rollups, err := tenant.Readable(ctx, tenant.Query[models.DatasetRollup](ctx).WhereEq("dataset_id", m.Dataset.ID).WhereNotNull("token").OrderBy("id"))
	if err != nil {
		return nil, err
	}
	var tables []table
	for i := range rollups {
		r := &rollups[i]
		if !r.Fresh(now, age) || r.LastRowCount == nil || r.DefinitionHash == nil {
			continue
		}
		tables = append(tables, table{
			Used:   Used{&rollup.Named{ID: r.ULID, Name: r.Name}, *r.LastRunAt},
			stored: rollup.Stored{Table: copies.RollupName(*r.Token), Fingerprint: *r.DefinitionHash}, rows: *r.LastRowCount,
			open: func(from rollup.Source, extra []model.Metric) (asker, error) {
				made, err := rollup.New(from, r.Definition.V)
				if err == nil && len(extra) > 0 {
					made, err = made.With(extra...)
				}

				return made, err
			},
		})
	}
	slices.SortStableFunc(tables, func(a, b table) int { return cmp.Compare(a.rows, b.rows) })

	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", m.Dataset.ID).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil // it is in the trash, and so are its tables
	}
	if err != nil {
		return nil, err
	}
	copied, err := dataset.Copy()
	if err != nil || !copied.Fresh(now, age) {
		return tables, err
	}

	return append(tables, table{
		Used:   Used{nil, *copied.LastRunAt},
		stored: rollup.Stored{Table: copies.CopyName(*copied.Token), Fingerprint: copied.Fingerprint},
		open: func(from rollup.Source, extra []model.Metric) (asker, error) {
			made, err := rollup.NewCopy(from)
			if err == nil && len(extra) > 0 {
				made, err = made.With(extra...)
			}

			return made, err
		},
	}), nil
}

// Advise says which rollups would help the charts of the model, and what each of the ones
// it has answers.
func (m *Model) Advise(ctx context.Context, rollups []models.DatasetRollup, charts []rollup.Chart) (*rollup.Advice, error) {
	if m.Source.Engine == models.LakeEngine {
		return &rollup.Advice{}, nil
	}
	from, err := m.source(ctx)
	if err != nil {
		return nil, err
	}
	existing := make([]rollup.Existing, len(rollups))
	for i, r := range rollups {
		existing[i] = rollup.Existing{ID: r.ULID, Definition: r.Definition.V}
		if r.DefinitionHash != nil {
			existing[i].Fingerprint = *r.DefinitionHash
		}
	}

	return rollup.Advise(from, charts, existing)
}
