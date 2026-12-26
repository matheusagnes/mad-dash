package sources

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"app/copies"
	"app/engine/failure"
	"app/engine/guard"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Copies is the file with what the models of an organization keep apart from their sources.
func (d *Databases) Copies(organization *models.Organization) copies.File {
	return copies.Of(d.settings.Copies, organization.ULID)
}

// ReadCopy answers from a table made from the source. The history says it was the source,
// because that is where the rows came from. After any error the source has to answer: the
// table may have been deleted since somebody chose it.
func (d *Databases) ReadCopy(ctx context.Context, source *models.DataSource, query *rollup.Answer, origin Origin, keep Keep) (*Answer, error) {
	if may, err := rowaccess.MayUseCopies(ctx); err != nil || !may || source.RowSecurityEnabled {
		return nil, errors.Join(errors.New("sources: the copy is not for this member"), err)
	}
	if err := guard.Validate(query.Query.SQL, transport.SQLite); err != nil {
		return nil, err
	}

	return d.kept(ctx, source, asked{sql: query.Query.SQL, args: query.Query.Args, limit: query.Query.Limit, copied: query}, origin, keep)
}

// runCopy is run for a table made from the source. One that is not there is no news for
// the history: the source answers then.
func (d *Databases) runCopy(query *rollup.Answer) func(context.Context, *models.DataSource, string, []any, Origin) (*transport.Result, error) {
	return func(ctx context.Context, source *models.DataSource, sql string, args []any, origin Origin) (*transport.Result, error) {
		file := transport.Source{Engine: transport.SQLite, Database: d.Copies(tenant.Organization(ctx)).Path, ReadOnly: true}
		if _, err := os.Stat(file.Database); err != nil {
			return nil, err // a connection that is open would go on reading a deleted file
		}
		found, err := d.ours.Run(ctx, file, sql, args...)
		if err != nil {
			return nil, err
		}
		found.Rows, found.Columns = query.Finish(found.Rows), found.Columns[:len(query.Query.Columns)]
		d.record(ctx, source, ran(sql, args, found), origin, nil)

		return found, nil
	}
}

// Everything gives all the rows of a query that the application wrote to keep them apart.
// Whoever asks has to be able to read them all.
func (d *Databases) Everything(ctx context.Context, source *models.DataSource, query *sqlgen.Query, origin Origin) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		found, err := d.everything(ctx, source, query, origin)
		if errors.Is(err, transport.ErrTooLarge) {
			yield(nil, failure.New(failure.CopyTooLarge, "The dataset has more data than this server can read at once.", failure.Details("axis", "bytes")))

			return
		}
		if err != nil {
			yield(nil, d.explain(ctx, err))

			return
		}
		for _, row := range found.Rows {
			if !yield(row, nil) {
				return
			}
		}
	}
}

func (d *Databases) everything(ctx context.Context, source *models.DataSource, query *sqlgen.Query, origin Origin) (*transport.Result, error) {
	if source.RowSecurityEnabled {
		return nil, rowaccess.Refused("row_scope_not_copied")
	}
	// The one after the limit tells that there are too many. Some databases would stop
	// before it without a word.
	if query.Limit <= 0 || query.Limit+1 > d.rows {
		return nil, fmt.Errorf("sources: %d rows cannot be copied when the connection stops at %d", query.Limit, d.rows)
	}
	if err := guard.Validate(query.SQL, source.Engine); err != nil {
		return nil, err
	}

	return d.run(ctx, source, query.SQL, query.Args, origin)
}

// Sweep deletes the tables that no model of the organization has any more. Failing to is
// not an error for whoever changed one: nothing reads them, and the next time does it.
func (d *Databases) Sweep(ctx context.Context) []string {
	dropped, err := d.Copies(tenant.Organization(ctx)).Keep(context.WithoutCancel(ctx), wanted)
	if err != nil {
		slog.WarnContext(ctx, "Copies that nobody uses are still in their file.", "error", err)
	}

	return dropped
}

// wanted are the tables that a model may answer from.
func wanted(ctx context.Context) ([]string, error) {
	open, err := tenant.Query[models.DataSource](ctx).WhereEq("row_security_enabled", false).Pluck[int64](ctx, "id")
	if err != nil {
		return nil, err
	}
	datasets, err := tenant.Query[models.Dataset](ctx).WhereIn("data_source_id", open).Get(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	ids := make([]int64, len(datasets))
	for i := range datasets {
		ids[i] = datasets[i].ID
		copied, err := datasets[i].Copy()
		if err != nil {
			tenant.Unreadable(ctx, "materialization", ids[i], err) // nothing finds its table

			continue
		}
		if copied.Mode == "table" && copied.Token != nil {
			names = append(names, copies.CopyName(*copied.Token))
		}
	}
	tokens, err := tenant.Query[models.DatasetRollup](ctx).WhereIn("dataset_id", ids).WhereNotNull("token").Pluck[string](ctx, "token")
	for _, token := range tokens {
		names = append(names, copies.RollupName(token))
	}

	return names, err
}

// holds recognizes a path into a directory, however it is written, and before there is
// anything there.
func holds(directory, path string) bool {
	if directory == "" {
		return false
	}
	directory, path = resolved(directory), resolved(path)
	if under(directory, path) {
		return true
	}
	// The same file system can give one directory many names.
	ours, err := os.Stat(directory)
	if err != nil {
		return false // there is none yet
	}
	for {
		if found, err := os.Stat(path); err == nil && os.SameFile(found, ours) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// resolved is a whole path without links, as far as it exists.
func resolved(path string) string {
	if whole, err := filepath.Abs(path); err == nil {
		path = whole
	}
	missing := ""
	for at := path; ; at = filepath.Dir(at) {
		if actual, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(actual, missing)
		}
		if at == filepath.Dir(at) {
			return path
		}
		missing = filepath.Join(filepath.Base(at), missing)
	}
}

func under(directory, path string) bool {
	within, err := filepath.Rel(strings.ToLower(directory), strings.ToLower(path))

	return err == nil && filepath.IsLocal(within)
}
