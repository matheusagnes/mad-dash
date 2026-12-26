package lakes

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/services"
)

// readingOf is how a database says that a table is best read, for the ones that enforce no key.
func readingOf(engine string, table *transport.Table) lake.Reading {
	reading := lake.Reading{Final: table.Merges}
	if !lake.KeyIsFree(engine) || len(table.Indexes) == 0 {
		return reading
	}
	for _, name := range table.Indexes[0].Columns {
		if !mayBeKey(engine, table, name) {
			break
		}
		reading.Order = append(reading.Order, name)
	}

	return reading
}

func mayBeKey(engine string, table *transport.Table, name string) bool {
	return slices.ContainsFunc(table.Columns, func(field transport.Field) bool {
		kind, ok := lake.TypeOf(engine, field.Type)

		return ok && field.Name == name && !field.AllowNull && lake.CanOrder(engine, lake.Column{Name: name, Native: field.Type, Type: kind})
	})
}

// reads leaves in a run what the database says about how the table is best read.
func (j *job) reads(progress *models.LakeProgress) error {
	table, err := described(j.ctx, j.source, j.table.SourceTable, math.MaxInt64)
	if err != nil {
		return err
	}
	progress.Reading = readingOf(j.source.Engine, table)
	for i, name := range progress.Reading.Order {
		if at := slices.IndexFunc(progress.Columns, func(column lake.Column) bool { return column.Source() == name }); at >= 0 {
			progress.Reading.Order[i] = progress.Columns[at].Name
		}
	}
	progress.Strict = lake.KeyIsFree(j.source.Engine) && len(j.table.Key.V) > 0 && j.run.Kind == models.LakeWhole

	return nil
}

// keeps tells whether some rows cost as much as all of them, by their keys.
func (j *job) keeps() bool { return j.source != nil && transport.Keeps(j.source.Engine) }

// expired begins again, when the answer was there for as long as the database keeps one. Before that
// something else is wrong, and asking again would be charged again.
func (j *job) expired() error {
	err := end(j.ctx, j.run, models.LakeFailed, db.Values{"error": api.LakeAnswerExpired})
	if err != nil || j.run.StartedAt == nil || date.Now(j.ctx).Sub(*j.run.StartedAt) < 12*time.Hour {
		return err
	}

	return j.follow(j.run.Kind)
}

// allows refuses to begin what would be charged for more than somebody allowed. It tells how much
// that is, and the limit.
func (j *job) allows(query string, args []any) (charged, most int64, err error) {
	charged, most, err = services.From(j.ctx).Databases.Charge(j.ctx, j.source, query, args)
	if err != nil {
		return 0, 0, err
	}
	limits, err := Of(j.ctx, j.source.ID)
	if err != nil {
		return 0, 0, err
	}
	if most = cmp.Or(limits.MaxBytes, most); charged > most {
		return 0, 0, problem(api.LakeTooCostly)
	}

	return charged, most, nil
}

// kept reads the answer of one query, which the database keeps for a day. So a table is only read
// and charged once, whatever stops in the middle, and all of its rows are of the same moment.
func (j *job) kept(table *lake.Table, at models.LakeProgress, file *lake.File, _ *lake.Pace) (_ models.LakeProgress, done bool, err error) {
	databases := services.From(j.ctx).Databases
	if at.Kept == nil {
		query, args := table.All(at.Range)
		charged, most, err := j.allows(query, args)
		if err != nil {
			return at, false, err
		}
		// Whoever stopped before the name was written down asks for the same one again.
		kept, err := databases.Keep(j.ctx, j.source, query, args, fmt.Sprintf("%s-%d", j.run.ULID, at.Asked), most)
		if err != nil {
			return at, false, err
		}
		at.Kept, at.Charged = &kept, at.Charged+charged
		at.Asked++

		return at, false, nil
	}
	kept := *at.Kept
	for started := time.Now(); ; {
		next, more, err := databases.Part(j.ctx, j.source, kept, file.Add)
		if err != nil {
			return at, false, j.unkept(&at, err)
		}
		kept, at.Kept = next, &next
		if !more || time.Since(started) > partTime || file.Rows >= int64(services.From(j.ctx).Settings.Lake.PartRows) {
			return at, !more, nil
		}
	}
}

// unkept is for a query that failed: the next try asks for another one. An answer of which some
// rows are already here cannot go on with the ones of another moment.
func (j *job) unkept(at *models.LakeProgress, failed error) error {
	if j.ctx.Err() != nil || at.Kept.Next != "" || len(at.Files) > 0 {
		return failed
	}
	if refused, ok := errors.AsType[*api.Error](failed); ok && refused.Code == api.DatasourceUnreachable {
		return failed // it may still be running there
	}
	at.Kept = nil
	j.run.Progress = db.NewJSON(*at)
	_, err := j.running().Update(j.ctx, db.Values{"progress": j.run.Progress})

	return errors.Join(failed, err)
}
