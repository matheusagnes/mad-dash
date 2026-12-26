package engine

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/duckdb/duckdb-go/v2"
)

// ErrLost is when a file that the catalog knows is not there any more, as after somebody restored an
// older catalog, or deleted files of the bucket.
var ErrLost = errors.New("a file of this table is not there any more. The next copy of all of it makes it again")

// notThere is about a file of a table: a bucket that is not there is not a table that lost files.
var notThere = regexp.MustCompile(`(?s)\.parquet\b.*(\b404\b|NoSuchKey)`)

func isLost(err error) bool {
	failed, ok := errors.AsType[*duckdb.Error](err)

	return errors.Is(err, ErrLost) || ok && ofTheStore(failed) && notThere.MatchString(failed.Msg)
}

// lostTables has the names of the ones that lost files, until all of their rows come again.
const lostTables = "lake.mad.lost"

// Lost gives the tables that lost files. They are dropped: what is left of one would look like all of
// it, and the changes that come next would be taken for a whole table.
func (w *Writer) Lost(ctx context.Context) ([]string, error) {
	there := map[string]bool{}
	if err := w.each(ctx, func(path string) error {
		there[filepath.Base(path)] = true

		return nil
	}); err != nil {
		return nil, err
	}
	rows, err := w.conn.QueryContext(ctx, `SELECT s.schema_name, t.table_name, f.path
		FROM (SELECT table_id, path FROM `+metadata+`ducklake_data_file WHERE end_snapshot IS NULL
			UNION ALL SELECT table_id, path FROM `+metadata+`ducklake_delete_file WHERE end_snapshot IS NULL) f
		JOIN `+metadata+`ducklake_table t ON t.table_id = f.table_id AND t.end_snapshot IS NULL
		JOIN `+metadata+`ducklake_schema s ON s.schema_id = t.schema_id AND s.end_snapshot IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var broken []tableName
	for rows.Next() {
		var one tableName
		var path string
		if err := rows.Scan(&one.schema, &one.table, &path); err != nil {
			return nil, err
		}
		if !there[filepath.Base(path)] && !slices.Contains(broken, one) {
			broken = append(broken, one)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, one := range broken {
		if err := w.run(ctx, "DROP TABLE lake."+one.full()); err != nil {
			return nil, err
		}
	}
	// What was delivered before is forgotten with its table, and what is lost is lost for good.
	if err := w.run(ctx, ownTables...); err != nil {
		return nil, err
	}
	for _, one := range broken {
		if one.schema == "main" {
			if err := w.run(ctx, "INSERT INTO "+lostTables+" VALUES ("+quoted(one.table)+")"); err != nil {
				return nil, err
			}
		}
	}

	return w.marked(ctx)
}

func (w *Writer) marked(ctx context.Context) ([]string, error) {
	rows, err := w.conn.QueryContext(ctx, "SELECT DISTINCT name FROM "+lostTables+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, rows.Err()
}
