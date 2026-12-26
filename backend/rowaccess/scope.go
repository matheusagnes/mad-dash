package rowaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"

	"go.laravel.com/db"

	"app/api"
	"app/engine/sqlgen"
	"app/models"
	"app/tenant"
)

// Scope is the rows of a source that the member may read. Ask for it each time: rules,
// groups and roles change.
func Scope(ctx context.Context, source *models.DataSource) (*sqlgen.RowScope, error) {
	restricted, err := Restricted(ctx, source)
	if err != nil {
		return nil, err
	}
	if !restricted {
		return sqlgen.EveryRow, nil
	}
	imported, err := Imported(ctx, source)
	if err != nil {
		return nil, err
	}

	hidden, ruled, err := ofLake(ctx, source)
	if err != nil {
		return nil, err
	}
	if !source.RowSecurityEnabled {
		tables, err := lakeRows(ctx, hidden, ruled)
		if err != nil {
			return nil, err
		}

		return sqlgen.NewRowScope(tables)
	}
	if source.ByRole() {
		_, err := Role(ctx, source)

		return sqlgen.EveryRow, err // the ones that the role reads
	}

	who, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := Rules(ctx, source, who)
	if err != nil {
		return nil, err
	}
	var tables []sqlgen.TableRows
	for i := range rules {
		if slices.Contains(hidden, rules[i].Name) {
			continue
		}
		rule := &rules[i]
		if _, ok := imported[rule.Name]; imported != nil && (!ok || rule.Schema != nil && *rule.Schema != "main") {
			continue
		}
		rows, isAny := rule.For(who, source.Engine)
		if at := slices.IndexFunc(ruled, func(one sqlgen.TableRows) bool { return one.Name == rule.Name }); isAny && at >= 0 {
			rows, isAny = both(rows, ruled[at]) // the lake may close more than the source of a copy, and not less
		}
		if isAny {
			tables = append(tables, rows)
		}
	}
	scope, err := sqlgen.NewRowScope(tables)
	if err != nil {
		// A group that grew can give somebody more values than a query takes.
		return nil, errors.Join(Refused("row_scope_invalid_policy"), err)
	}

	return scope, nil
}

// Known is what the member may know of each source, by id. Of one that they cannot read it
// is nothing.
func Known(ctx context.Context, sources ...models.DataSource) (map[int64]*sqlgen.RowScope, error) {
	known := map[int64]*sqlgen.RowScope{}
	limited, err := Limited(ctx)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		if !limited {
			known[sources[i].ID] = sqlgen.EveryRow

			continue
		}
		scope, err := Scope(ctx, &sources[i])
		if refused, ok := errors.AsType[*api.Error](err); ok && refused.Status == http.StatusForbidden {
			scope, err = sqlgen.NewRowScope(nil)
		}
		if err != nil {
			return nil, err
		}
		known[sources[i].ID] = scope
	}

	return known, nil
}

// The names an import may give to a table, and the ones that SQLite and the copies of the
// models have for themselves.
var (
	uploadedName = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	copiedName   = regexp.MustCompile(`^(sqlite|mat|rollup)_`)
)

// CanImport tells whether a file that somebody sends may become a table with this name.
func CanImport(table string) bool {
	return uploadedName.MatchString(table) && !copiedName.MatchString(table)
}

// Storage names a file, which has to exist, whatever path leads to it. An import is only
// good for the file that it went to.
func Storage(path string) (string, error) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(path))

	return hex.EncodeToString(sum[:]), nil
}

// Imported lists the tables that came from files, with their last import, when the source
// is where they are kept. No rule opens another table that is there. It is nil for any other
// source.
func Imported(ctx context.Context, source *models.DataSource) (map[string]int64, error) {
	if !HoldsUploads(ctx, source) {
		return nil, nil
	}
	imported := map[string]int64{}
	storage, err := Storage(*source.Database)
	if errors.Is(err, fs.ErrNotExist) {
		return imported, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[struct {
		TableName string
		Revision  int64
	}](ctx, `SELECT table_name, MAX(id) AS revision FROM upload_imports
		WHERE organization_id = ? AND storage_fingerprint = ? GROUP BY table_name`,
		tenant.Organization(ctx).ID, storage)
	for _, row := range rows {
		if CanImport(row.TableName) {
			imported[row.TableName] = row.Revision
		}
	}

	return imported, err
}
