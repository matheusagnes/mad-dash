package transport

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestAWriteIsKeptWholeOrNotAtAll(t *testing.T) {
	for name, database := range servers(t) {
		if !slices.Contains(Writers, database.Engine) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			pools := NewPools(Settings{Connect: 5 * time.Second, Statement: 5 * time.Second, Open: 2, Idle: time.Minute})
			t.Cleanup(pools.Close)
			ctx := t.Context()
			run := func(query string) {
				t.Helper()
				if _, err := pools.Run(ctx, database, query); err != nil {
					t.Fatal(err)
				}
			}
			run("CREATE TABLE md_kept (id integer NOT NULL PRIMARY KEY, name varchar(5))")
			t.Cleanup(func() { pools.Run(context.Background(), database, "DROP TABLE md_kept") })

			if err := pools.Write(ctx, database, func(ctx context.Context, tx Transaction) error {
				return tx.Exec(ctx, "INSERT INTO md_kept VALUES (1, 'one')")
			}); err != nil {
				t.Fatal(err)
			}
			refused := errors.New("no")
			if err := pools.Write(ctx, database, func(ctx context.Context, tx Transaction) error {
				if err := tx.Exec(ctx, "INSERT INTO md_kept VALUES (2, 'two')"); err != nil {
					return err
				}

				return refused
			}); !errors.Is(err, refused) {
				t.Errorf("got %v", err)
			}
			for query, reason := range map[string]Reason{
				"INSERT INTO md_kept VALUES (1, 'again')":        Repeated,
				"INSERT INTO md_kept (name) VALUES ('no')":       Missing,
				"INSERT INTO md_kept VALUES (3, 'far too long')": Unfit,
			} {
				err := pools.Write(ctx, database, func(ctx context.Context, tx Transaction) error { return tx.Exec(ctx, query) })
				if got := RefusalOf(err); got != reason {
					t.Errorf("%s: got %q from %v", query, got, err)
				}
			}

			found, err := pools.Run(ctx, database, "SELECT id, name FROM md_kept")
			if err != nil {
				t.Fatal(err)
			}
			if len(found.Rows) != 1 || found.Rows[0][1] != "one" {
				t.Errorf("got %v", found.Rows)
			}
		})
	}
}

func TestASourceThatOnlyReadsIsNotWritten(t *testing.T) {
	pools := NewPools(Settings{})
	t.Cleanup(pools.Close)
	for _, source := range []Source{{Engine: Postgres, ReadOnly: true}, {Engine: SQLite}, {Engine: Lake}} {
		if err := pools.Write(t.Context(), source, func(context.Context, Transaction) error { t.Error("it was entered"); return nil }); err == nil {
			t.Errorf("%s was written", source.Engine)
		}
	}
}
