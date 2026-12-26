// Package recovery looks at an installation that was restored from a backup, and says
// whether everything that it needs came back.
package recovery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	_ "modernc.org/sqlite"

	"app/database/migrations"
	"app/engine/transport"
	"app/lakes"
	"app/models"
	"app/tenant"
)

// Report has only counts: it is kept beside the backups, and whoever reads it may not see
// what is in them. deploy/recovery.py compares two of them.
type Report struct {
	Boot       bool             `json:"application_boot"`
	Pending    int              `json:"pending_migrations"`
	Records    map[string]int64 `json:"records"`
	Secrets    int              `json:"encrypted_values_read"`
	Files      int              `json:"sqlite_files_checked"`
	Tables     int              `json:"sqlite_tables"`
	Rows       int64            `json:"sqlite_rows"`
	Local      int              `json:"saved_local_connections_checked"`
	NotQueried int              `json:"external_connections_not_queried"`
	Lake       int              `json:"lake_tables_checked"`
	LakeRows   int64            `json:"lake_rows"`
}

var counted = []string{"organizations", "users", "data_sources", "widgets", "dashboards", "dashboard_versions"}

// secrets are the columns that only the APP_KEY of the installation opens.
var secrets = map[string][]string{
	"data_sources":          {"password", "write_password", "credentials", "ssh_password", "ssh_private_key"},
	"write_changes":         {"entries"},
	"notification_channels": {"config"},
	"sso_connections":       {"sp_private_key"},
	"second_factors":        {"secret"},
	"push_devices":          {"address"},
	"user_llm_keys":         {"encrypted_key"},
	"organization_llm_keys": {"encrypted_key"},
}

// Check reads every secret and every file under directory. The error says what is missing
// without a name or a value.
func Check(ctx context.Context, directory string) (*Report, error) {
	report := &Report{Boot: true, Records: map[string]int64{}}
	statuses, err := db.Migrator{DB: db.From(ctx), Migrations: migrations.All}.Status(ctx)
	if err != nil {
		return nil, errors.New("the database cannot be read")
	}
	for _, migration := range statuses {
		if migration.Batch == 0 {
			report.Pending++
		}
	}
	if report.Pending > 0 {
		return nil, fmt.Errorf("%d migrations did not run", report.Pending)
	}

	for _, table := range counted {
		count, err := db.Table(table).Count(ctx)
		if err != nil {
			return nil, fmt.Errorf("the table %s cannot be read", table)
		}
		report.Records[table] = int64(count)
	}
	for table, columns := range secrets {
		for _, column := range columns {
			if err := report.open(ctx, table, column); err != nil {
				return nil, err
			}
		}
	}

	files, err := report.files(ctx, directory)
	if err != nil {
		return nil, err
	}

	if err := report.connections(ctx, files); err != nil {
		return nil, err
	}
	report.Lake, report.LakeRows, err = lakes.Verify(ctx)

	return report, err
}

func (r *Report) open(ctx context.Context, table, column string) error {
	stored, err := db.Table(table).WhereNotNull(column).Pluck[string](ctx, column)
	if err != nil {
		return fmt.Errorf("%s.%s cannot be read", table, column)
	}
	for _, value := range stored {
		if value == "" {
			continue
		}
		if _, err := crypt.DecryptString(ctx, value); err != nil {
			return fmt.Errorf("APP_KEY does not open what is in %s.%s", table, column)
		}
		r.Secrets++
	}

	return nil
}

// files are the whole paths of the databases under directory.
func (r *Report) files(ctx context.Context, directory string) (map[string]bool, error) {
	found := map[string]bool{}
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("the files of the installation cannot be read")
		}
		if !entry.Type().IsRegular() || !isSQLite(path) {
			return nil
		}
		whole, err := filepath.EvalSymlinks(path)
		if err != nil {
			return errors.New("the files of the installation cannot be read")
		}
		found[whole] = true
		r.Files++

		return r.file(ctx, whole)
	})

	return found, err
}

func isSQLite(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	header := make([]byte, 16)
	_, err = io.ReadFull(file, header)

	return err == nil && string(header) == "SQLite format 3\x00"
}

func (r *Report) file(ctx context.Context, path string) error {
	broken := errors.New("a SQLite file is damaged")
	address := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)"}
	file, err := sql.Open("sqlite", address.String())
	if err != nil {
		return broken
	}
	defer file.Close()

	var state string
	if err := file.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&state); err != nil || state != "ok" {
		return broken
	}
	rows, err := file.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return broken
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return broken
		}
		names = append(names, name)
	}
	if rows.Err() != nil {
		return broken
	}
	for _, name := range names {
		var count int64
		if err := file.QueryRowContext(ctx, `SELECT count(*) FROM "`+strings.ReplaceAll(name, `"`, `""`)+`"`).Scan(&count); err != nil {
			return broken
		}
		r.Tables++
		r.Rows += count
	}

	return nil
}

// connections looks for the file of each data source that is one.
func (r *Report) connections(ctx context.Context, files map[string]bool) error {
	saved, err := tenant.Unscoped[models.DataSource]("nothing of them leaves but how many there are").Get(ctx)
	if err != nil {
		return errors.New("the data sources cannot be read")
	}
	for i := range saved {
		if saved[i].Engine == models.LakeEngine {
			continue // its tables are counted one by one
		}
		if saved[i].Engine != transport.SQLite {
			r.NotQueried++
			continue
		}
		path := ""
		if saved[i].Database != nil {
			path, _ = filepath.EvalSymlinks(*saved[i].Database)
		}
		if !files[path] {
			return errors.New("the file of a data source did not come back")
		}
		r.Local++
	}

	return nil
}
