package samples

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// One row for each order, some of them not paid.
//
//go:embed orders.csv
var orders []byte

// The balance is what is left after partial payments.
//
//go:embed receivables.csv
var receivables []byte

var tables = []struct {
	create, insert string
	rows           []byte
}{
	{
		"CREATE TABLE orders (order_id TEXT PRIMARY KEY, order_date DATE, seller TEXT, channel TEXT, status TEXT, total NUMERIC)",
		"INSERT INTO orders VALUES ", orders,
	},
	{
		"CREATE TABLE receivables (invoice_id TEXT PRIMARY KEY, due_date DATE, customer TEXT, balance NUMERIC)",
		"INSERT INTO receivables VALUES ", receivables,
	},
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
		if _, err := tx.ExecContext(ctx, table.create); err != nil {
			return err
		}
		rows, err := csv.NewReader(bytes.NewReader(table.rows)).ReadAll()
		if err != nil {
			return err
		}
		for _, row := range rows[1:] {
			values := make([]any, len(row))
			for i, value := range row {
				values[i] = value
			}
			if _, err := tx.ExecContext(ctx, table.insert+"(?"+strings.Repeat(", ?", len(row)-1)+")", values...); err != nil {
				return err
			}
		}
	}

	return nil
}
