package rowaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"

	"go.laravel.com/db"

	"app/engine/phpjson"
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

	user := tenant.UserID(ctx)
	rows, err := db.Select[struct {
		ID                          int64
		SchemaName, TableName, Mode string
		ColumnName, AllowedValues   *string
	}](ctx, `SELECT r.id, r.schema_name, r.table_name, r.mode, r.column_name, g.allowed_values
		FROM data_source_row_rules r LEFT JOIN data_source_row_grants g
			ON g.organization_id = r.organization_id AND g.row_rule_id = r.id AND (g.user_id = ? OR g.access_group_id IN (
				SELECT access_group_id FROM access_group_members WHERE organization_id = r.organization_id AND user_id = ?))
		WHERE r.organization_id = ? AND r.data_source_id = ? ORDER BY r.id, g.id`,
		user, user, tenant.Organization(ctx).ID, source.ID)
	if err != nil {
		return nil, err
	}

	var tables []sqlgen.TableRows
	last := int64(0)
	for _, row := range rows {
		if _, ok := imported[row.TableName]; imported != nil && (!ok || row.SchemaName != "" && row.SchemaName != "main") {
			continue
		}
		if row.ID != last {
			last = row.ID
			table := sqlgen.TableRows{Schema: row.SchemaName, Name: row.TableName, All: row.Mode == "all"}
			if row.ColumnName != nil {
				table.Column = *row.ColumnName
			}
			tables = append(tables, table)
		}
		if row.AllowedValues == nil {
			continue
		}
		decoded, err := phpjson.Decode([]byte(*row.AllowedValues))
		values, ok := decoded.([]any)
		if err != nil || !ok {
			return nil, Refused("row_scope_invalid_policy")
		}
		table := &tables[len(tables)-1]
		table.Values = Union(table.Values, values)
	}
	scope, err := sqlgen.NewRowScope(tables)
	if err != nil {
		// A group that grew can give somebody more values than a query takes.
		return nil, errors.Join(Refused("row_scope_invalid_policy"), err)
	}

	return scope, nil
}

// The names an import may give to a table, and the ones of the copies that the product
// keeps in the same file. A copy with a record of an import is still a copy.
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
// is where they are kept. Copies of other sources are there too, and no rule opens them.
// It is nil for any other source.
func Imported(ctx context.Context, source *models.DataSource) (map[string]int64, error) {
	if !HoldsCopies(ctx, source) {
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
