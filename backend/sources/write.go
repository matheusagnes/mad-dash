package sources

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"app/api"
	"app/engine/ordered"
	"app/engine/result"
	"app/engine/transport"
	"app/engine/writing"
	"app/models"
)

// Why nothing is written in a source.
const (
	NoWriterEngine = "engine" // of a kind that the product only reads
	NoWriterLogin  = "login"
)

// Unwritable is why nothing is written in a source, or empty.
func Unwritable(source *models.DataSource) string {
	switch {
	case !slices.Contains(transport.Writers, source.Engine):
		return NoWriterEngine
	case text(source.WriteUsername) == "":
		return NoWriterLogin
	}

	return ""
}

// writer is how to enter to write: as the other login, in the same place. The one that reads never
// gets here, whatever it is allowed to do there.
func (d *Databases) writer(ctx context.Context, source *models.DataSource) (transport.Source, error) {
	if reason := Unwritable(source); reason != "" {
		return transport.Source{}, api.Fail(http.StatusUnprocessableEntity, api.WriteUnavailable,
			"Nothing is written in this data source.", map[string]string{"reason": reason})
	}

	return d.as(ctx, source, source.WriteUsername, source.WritePassword)
}

// as is how to enter where the source is with another login, which may write.
func (d *Databases) as(ctx context.Context, source *models.DataSource, username, password *string) (transport.Source, error) {
	to, err := d.connection(ctx, source)
	if err != nil {
		return to, err
	}
	// The cloud vouches for this server whatever the login, so with it the one that reads would write.
	to.Username, to.Identity, to.ReadOnly = text(username), "", false
	to.Password, err = Open(ctx, password)

	return to, err
}

// Writer sends the statements of package writing, and nothing else, inside one transaction.
type Writer struct {
	ctx         context.Context
	engine      string
	transaction transport.Transaction
	did         []models.QueryRun
}

// Read gives rows as the studio reads them.
func (w *Writer) Read(statement writing.Statement) ([][]any, error) {
	var found *transport.Result
	err := w.keep(statement, func() (err error) {
		found, err = w.transaction.Query(w.ctx, statement.SQL, statement.Args...)

		return err
	})
	if err != nil {
		return nil, err
	}
	kinds := make([]string, len(found.Columns))
	for i, column := range found.Columns {
		kinds[i] = column.Type
	}
	result.Normalize(w.engine, kinds, found.Rows)

	return found.Rows, nil
}

func (w *Writer) Do(statement writing.Statement) error {
	return w.keep(statement, func() error { return w.transaction.Exec(w.ctx, statement.SQL, statement.Args...) })
}

func (w *Writer) keep(statement writing.Statement, send func() error) error {
	started := time.Now()
	err := send()
	w.did = append(w.did, models.QueryRun{
		SQL: statement.SQL, BindingsCount: len(statement.Args), ExecMS: new(time.Since(started).Milliseconds()),
	})

	return err
}

// Write keeps everything that work did, or nothing. The source is the one that Answering gave. The
// error of work comes back as it is, and the one of the database without its words.
func (d *Databases) Write(ctx context.Context, source *models.DataSource, work func(*Writer) error) error {
	to, err := d.writer(ctx, source)
	if err != nil {
		return err
	}
	writer := &Writer{engine: source.Engine}
	err = d.writers.Write(ctx, to, func(limited context.Context, transaction transport.Transaction) error {
		writer.transaction, writer.ctx = transaction, limited

		return work(writer)
	})
	for i, run := range writer.did {
		failed := err
		if i < len(writer.did)-1 {
			failed = nil
		}
		if _, ours := errors.AsType[*api.Error](err); ours {
			failed = nil // the database did what it was asked
		}
		d.record(ctx, source, run, Origin{Name: "write"}, failed)
	}
	if err != nil {
		return d.refused(ctx, err)
	}

	return nil
}

func (d *Databases) refused(ctx context.Context, err error) error {
	details := &ordered.Map{}
	if errors.Is(err, transport.ErrUnknown) {
		return errors.Join(api.Fail(http.StatusBadGateway, api.WriteUnknown,
			"The connection was lost while the database was keeping the changes. Look at the rows before trying again."), err)
	}
	reason := transport.RefusalOf(err)
	if reason == "" {
		return d.explain(ctx, err)
	}
	details.Set("reason", string(reason))
	if d.MayReadErrors(ctx) {
		details.Set("driverMessage", err.Error())
	}

	return api.Fail(http.StatusUnprocessableEntity, api.WriteRefused, "The database did not accept the changes, and nothing changed.", details)
}

// TestWriter enters with the login that writes, and does nothing there.
func (d *Databases) TestWriter(ctx context.Context, source *models.DataSource) error {
	return d.Write(ctx, source, func(w *Writer) error {
		_, err := w.Read(writing.Statement{SQL: "SELECT 1"})

		return err
	})
}

// SetWriter chooses the login that writes, or none. It cannot be the one that reads: what only
// looks would then be able to write.
func SetWriter(ctx context.Context, source *models.DataSource, username, password *string) error {
	if name := text(username); name == "" {
		source.WriteUsername, source.WritePassword = nil, nil

		return nil
	} else if strings.EqualFold(name, text(source.Username)) { // some databases take both for the same
		return api.Fail(http.StatusUnprocessableEntity, api.WriteUnavailable,
			"The login that writes cannot be the one that reads.", map[string]string{"reason": "same_login"})
	}
	if password != nil {
		sealed, err := Seal(ctx, password, source.WritePassword)
		if err != nil {
			return err
		}
		source.WritePassword = sealed
	} else if text(source.WriteUsername) != *username {
		source.WritePassword = nil // it was of another login
	}
	source.WriteUsername = username

	return nil
}

// WritesElsewhere tells whether the login that writes would enter another database than the one it
// was given for.
func WritesElsewhere(before, after *models.DataSource) bool {
	server, tunnel := Moved(before, after)

	return server || tunnel || text(before.Database) != text(after.Database) || text(after.Username) == cmp.Or(text(after.WriteUsername), "\x00")
}
