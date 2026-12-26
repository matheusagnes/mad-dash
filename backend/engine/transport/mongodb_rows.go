package transport

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"modernc.org/sqlite"
)

// mongoHeld is how many bytes of documents this server has, of all the sources.
var mongoHeld atomic.Int64

// mongoHolds are the bytes of documents that may be in memory: of one question, with all of its
// collections; of this server, when it stops keeping them for the next question; and of this server,
// when it reads no more until somebody leaves.
var mongoHolds = struct{ question, idle, server int64 }{256 << 20, 512 << 20, 1 << 30}

// mongoRows are the documents of a collection, as a table that many questions can read at the
// same time. The database is there while it is open.
type mongoRows struct {
	address string
	columns []string
	once    sync.Once
	err     error

	db    *sql.DB
	size  int64
	users atomic.Int64
}

// newMongoRows has a user already, who has to leave.
func newMongoRows(columns []string) *mongoRows {
	rows := &mongoRows{address: "file:/md-" + strings.ToLower(rand.Text()) + "?vfs=memdb", columns: columns}
	rows.users.Store(1)

	return rows
}

func (r *mongoRows) has(columns []string) bool {
	return !slices.ContainsFunc(columns, func(name string) bool { return !slices.Contains(r.columns, name) })
}

func (r *mongoRows) stay() { r.users.Add(1) }

func (r *mongoRows) leave() {
	if r.users.Add(-1) == 0 && r.db != nil {
		r.db.Close()
		mongoHeld.Add(-r.size)
	}
}

// fill makes the table with what each gives to add.
func (r *mongoRows) fill(ctx context.Context, name string, columns []mongoColumn, each func(add func(cells []any, size int) error) error) error {
	connector, err := sqlite.NewConnector(r.address)
	if err != nil {
		return err
	}
	r.db = sql.OpenDB(connector)
	r.db.SetMaxOpenConns(1)
	transaction, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if _, err := transaction.ExecContext(ctx, mongoTable(name, columns)); err != nil {
		return err
	}
	insert, err := transaction.PrepareContext(ctx,
		"INSERT INTO "+catalogs[SQLite].identifier(name)+" VALUES (?"+strings.Repeat(", ?", len(columns)-1)+")")
	if err != nil {
		return err
	}
	defer insert.Close()
	err = each(func(cells []any, size int) error {
		r.size += int64(size)
		held := mongoHeld.Add(int64(size))
		if r.size > mongoHolds.question {
			return fmt.Errorf("%w: the ones of %q are too large", ErrTooManyDocuments, name)
		}
		if held > mongoHolds.server {
			return fmt.Errorf("%w: this server has too many in memory now", ErrTooManyDocuments)
		}
		_, err := insert.ExecContext(ctx, cells...)

		return err
	})
	if err != nil {
		return err
	}

	return transaction.Commit()
}

// openRows is an empty database that reads the tables of others.
func openRows(settings Settings, rows []*mongoRows) (*standard, error) {
	connector, err := sqlite.NewConnector(":memory:")
	if err != nil {
		return nil, err
	}
	settings.Open = 1
	opened := openStandard(connector, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		for i, one := range rows {
			if err := execute(ctx, connection, fmt.Sprintf("ATTACH '%s' AS read%d", one.address, i)); err != nil {
				return nil, err
			}
		}
		if err := execute(ctx, connection, "PRAGMA query_only = 1"); err != nil {
			return nil, err
		}
		if err := bound(ctx, connection, settings.Size); err != nil {
			return nil, err
		}

		return connection, connection.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(sqliteRules(true))
	})
	opened.value = sqliteValue

	return opened, nil
}

func execute(ctx context.Context, connection driver.Conn, query string) error {
	_, err := connection.(driver.ExecerContext).ExecContext(ctx, query, nil)

	return err
}
