// Package migrations creates the database. Until the switch PHP owns the schema: its
// migrations are recorded as the SQL they run, under their own names, so a database
// PHP created at any version continues from where it stopped.
//
// After a PHP migration is added, run database/record-migrations.sh. A table only Go
// uses goes in own.go.
package migrations

import (
	"context"
	"embed"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/db"
)

//go:embed *.sql
var files embed.FS

var recordings = map[db.Dialect]string{
	db.SQLite:   "sqlite.sql",
	db.Postgres: "pgsql.sql",
}

// All lists every migration, the recorded ones first.
var All = slices.Concat(recorded(), own)

func recorded() []db.Migration {
	statements := map[db.Dialect]map[string][]string{}
	for dialect, file := range recordings {
		_, statements[dialect] = parse(file)
	}

	names, _ := parse(recordings[db.SQLite])
	migrations := make([]db.Migration, 0, len(names))
	for _, name := range names {
		migrations = append(migrations, db.Migration{Name: name, Run: func(ctx context.Context) error {
			dialect := db.From(ctx).Dialect()
			run, ok := statements[dialect][name]
			if !ok {
				return fmt.Errorf("it was not recorded for %v", dialect)
			}
			for _, statement := range run {
				if _, err := db.Unprepared(ctx, statement); err != nil {
					return err
				}
			}

			return nil
		}})
	}

	return migrations
}

// parse reads one recording: a "-- migration: name" line, then one statement per line.
func parse(file string) (names []string, statements map[string][]string) {
	contents, err := files.ReadFile(file)
	if err != nil {
		panic(err)
	}

	statements = map[string][]string{}
	for line := range strings.Lines(string(contents)) {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "-- migration: "); ok {
			names = append(names, name)
			statements[name] = nil
		} else if line != "" && !strings.HasPrefix(line, "--") {
			name := names[len(names)-1]
			statements[name] = append(statements[name], line)
		}
	}

	return names, statements
}
