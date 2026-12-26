package samples

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Nothing in them is of a real business or person.
//
//go:embed *.csv
var files embed.FS

// tables have the columns of each file, whose first one is the key. An empty value is a null.
var tables = []struct{ name, columns string }{
	{"orders", "order_id TEXT PRIMARY KEY, order_date DATE, seller TEXT, channel TEXT, status TEXT, total NUMERIC"},
	// The balance is what is left after partial payments.
	{"receivables", "invoice_id TEXT PRIMARY KEY, due_date DATE, customer TEXT, balance NUMERIC"},
	{"invoices", "invoice_id TEXT PRIMARY KEY, issue_date DATE, customer TEXT, category TEXT, status TEXT, amount NUMERIC"},
	{"bills", "bill_id TEXT PRIMARY KEY, due_date DATE, supplier TEXT, category TEXT, balance NUMERIC"},
	{"movements", "movement_id TEXT PRIMARY KEY, movement_date DATE, category TEXT, amount NUMERIC"},
	{"jobs", "job_id TEXT PRIMARY KEY, job_date DATE, team TEXT, status TEXT, hours NUMERIC"},
	{"tickets", "ticket_id TEXT PRIMARY KEY, opened_on DATE, topic TEXT, priority TEXT, status TEXT, hours_to_solve NUMERIC"},
	{"people", "person_id TEXT PRIMARY KEY, hired_on DATE, department TEXT, status TEXT, salary NUMERIC"},
}

// Write makes a database of SQLite. Nobody finds half of one: it gets its name when it is
// ready.
func Write(ctx context.Context, path string, fill func(context.Context, *sql.Tx) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	draft, err := os.CreateTemp(filepath.Dir(path), ".sample-*")
	if err != nil {
		return err
	}
	draft.Close()
	defer os.Remove(draft.Name())
	if err := filled(ctx, draft.Name(), fill); err != nil {
		return err
	}

	return os.Rename(draft.Name(), path)
}

func filled(ctx context.Context, path string, fill func(context.Context, *sql.Tx) error) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fill(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	return db.Close()
}

func example(ctx context.Context, tx *sql.Tx) error {
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE "+table.name+" ("+table.columns+")"); err != nil {
			return err
		}
		file, err := files.ReadFile(table.name + ".csv")
		if err != nil {
			return err
		}
		rows, err := csv.NewReader(bytes.NewReader(file)).ReadAll()
		if err != nil {
			return err
		}
		for _, row := range rows[1:] {
			values := make([]any, len(row))
			for i, value := range row {
				if value != "" {
					values[i] = value
				}
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+table.name+" VALUES (?"+strings.Repeat(", ?", len(row)-1)+")", values...); err != nil {
				return err
			}
		}
	}

	return nil
}
