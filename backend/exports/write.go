package exports

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/background"
	"app/boards"
	"app/engine/block"
	"app/engine/failure"
	"app/engine/locale"
	"app/engine/sheet"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prints"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

// Write makes the file of an export, as the person who asked for it.
type Write struct{ ExportID int64 }

func (Write) JobName() string           { return "exports.write" }
func (Write) JobOptions() queue.Options { return queue.Options{Timeout: services.ExportJob} }

var (
	errDeleted = errors.New("exports: nobody wants the file any more")
	errFull    = errors.New("exports: the file is as big as it may be")
)

func (j Write) Handle(ctx context.Context) error {
	export, err := tenant.Unscoped[models.Export]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.ExportID).First(ctx)
	if db.IsNotFound(err) {
		return nil // somebody deleted it
	}
	if err != nil {
		return err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", export.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return j.over(ctx, err)
	}
	if export.UserID == nil {
		var visit context.Context
		if export.PublicLinkID != nil {
			visit, err = outside.AgainWithLink(ctx, *export.PublicLinkID)
		} else {
			visit, err = outside.AgainWithToken(ctx, *export.EmbedTokenID)
		}
		if err != nil {
			return j.over(ctx, err)
		}

		return write(visit, Visitor(outside.Of(visit)), &export)
	}
	membership, err := tenant.Query[models.Membership](tenant.WithOrganization(ctx, &organization)).
		WhereEq("user_id", *export.UserID).WhereNull("deactivated_at").With("user").First(ctx)
	if err == nil && (membership.User == nil || membership.User.DeactivatedAt != nil) {
		err = api.NotFound()
	}
	if err != nil {
		return j.over(ctx, err)
	}
	membership.Organization = &organization

	ctx, err = as(tenant.WithMembership(ctx, &membership), &export)
	if err != nil {
		return j.over(ctx, err)
	}

	return write(ctx, Member(ctx), &export)
}

// over is for a file whose owner is gone: a member who left, or a link or a token that ended.
// It does not go on waiting, or a link that works again would wait for it.
func (j Write) over(ctx context.Context, err error) error {
	if _, refused := errors.AsType[*api.Error](err); !refused && !db.IsNotFound(err) {
		return err
	}

	return j.fail(ctx, api.ResourceNotFound)
}

// Failed is for the errors that nobody expected, and for a file that took too long.
func (j Write) Failed(ctx context.Context, err error) error {
	code := api.InternalUnexpected
	if _, late := errors.AsType[*queue.TimeoutError](err); late {
		code = api.QueryTimeout
	}

	return j.fail(ctx, code)
}

func (j Write) fail(ctx context.Context, code string) error {
	export, err := tenant.Unscoped[models.Export]("a job only knows the id").WhereEq("id", j.ExportID).First(ctx)
	if err != nil {
		return ignoreMissing(err)
	}
	if err := model.Update(ctx, &export, db.Values{"status": models.ExportFailed, "error": code}); err != nil {
		return err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", export.OrganizationID).First(ctx)
	if err == nil {
		announce(tenant.WithOrganization(ctx, &organization), &export, code)
	}

	return ignoreMissing(err)
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

func write(ctx context.Context, owner Owner, export *models.Export) error {
	path, run := where(ctx, export.ULID), background.Run{Task: models.FilesTask, Began: date.Now(ctx)}
	var values db.Values
	var err error
	if export.DashboardULID != nil {
		values, err = fillBoard(ctx, owner, export, path)
	} else {
		values, err = fill(ctx, export, path)
	}
	if err != nil {
		err = errors.Join(err, discard(path))
		code := known(err)
		switch {
		case errors.Is(err, errDeleted):
			return nil
		case code == "":
			return err
		}
		slog.WarnContext(ctx, "An export was not made.", "export", export.ULID, "reason", code)
		values = db.Values{"error": code, "status": models.ExportFailed}
	}
	background.Ended(ctx, run, err)
	err = tell(ctx, export, values)
	if errors.Is(err, errDeleted) {
		return discard(path)
	}
	if err == nil {
		announce(ctx, export, values["error"])
	}

	return err
}

// announce tells the webhooks that the file of a member is there, or why it is not. The ones
// of visitors are not work of the organization.
func announce(ctx context.Context, export *models.Export, reason any) {
	if export.UserID == nil {
		return
	}
	event, details := webhooks.FileReady, map[string]any{"format": export.Format}
	if export.WidgetULID != nil {
		details["widget"] = *export.WidgetULID
	} else {
		details["dashboard"] = *export.DashboardULID
	}
	about := webhooks.Subject{Kind: "file", ULID: export.ULID, Name: export.Title}
	if reason != nil {
		event, details["error"] = webhooks.FileFailed, reason
	} else {
		about.URL = services.From(ctx).Settings.URL + "/api/v1/exports/" + export.ULID + "/file"
	}
	webhooks.Emit(ctx, event, about, details)
}

// known is the code of an error that a person can do something about, or "".
func known(err error) string {
	if refused, ok := errors.AsType[*api.Error](err); ok {
		return refused.Code
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code
	}
	if db.IsNotFound(err) { // it was deleted, or closed to them, while the file waited
		return api.ResourceNotFound
	}

	return ""
}

// tell changes the row, if it is still there.
func tell(ctx context.Context, export *models.Export, values db.Values) error {
	values["updated_at"] = date.Now(ctx)
	changed, err := tenant.Query[models.Export](ctx).WhereEq("id", export.ID).Update(ctx, values)
	if err == nil && changed == 0 {
		return errDeleted
	}

	return err
}

// fill gives what to write in the row when the file is ready.
func fill(ctx context.Context, export *models.Export, path string) (db.Values, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	data, err := asked(export)
	if err != nil {
		return nil, err
	}
	card, request, err := find(ctx, may, *export.WidgetULID, data)
	if err != nil {
		return nil, err
	}
	if err := permissions.MustDownload(ctx); err != nil {
		return nil, err
	}
	cards, err := withLenders(ctx, card, request)
	if err != nil {
		return nil, err
	}
	scope, err := scopeOf(ctx, request.Dashboard, cards)
	if err != nil {
		return nil, err
	}
	effect, err := card.Effect(ctx, request)
	if err != nil {
		return nil, err
	}
	filters := prints.Filters(ctx, effect, language(ctx, export))
	started := db.Values{"scope": scope, "filters": db.NewJSON(filters), "status": models.ExportRunning, "row_count": 0}
	// Some databases take longer to count the rows than to give the first ones.
	if total, err := card.Count(ctx, request); err == nil {
		started["total"] = total
	} else if ctx.Err() != nil {
		return nil, err
	}
	if err := tell(ctx, export, started); err != nil {
		return nil, err
	}

	file, err := create(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	making := &making{export: export, card: card, request: request, filters: filters, size: &counted{to: file}, told: time.Now()}
	if export.Locale != nil {
		making.reader = new(tenant.Reader(ctx, *export.Locale))
	}
	format := sheet.Format(export.Format)
	// A machine wants only rows, whatever the pages are like.
	isReport := format == sheet.HTML || card.Spec.Display.Report != nil && making.reader != nil && format != sheet.JSON
	fill := making.table
	if isReport {
		fill = making.report
	}
	template, err := templateOf(ctx, card, data, export.Format)
	if err != nil {
		return nil, err
	}
	if template != nil {
		fill = func(ctx context.Context) (bool, error) { return false, making.document(ctx, template) }
	}
	more, err := fill(ctx)
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, err
	}

	return ready(ctx, export, db.Values{"row_count": making.rows, "bytes": making.size.bytes.Load(), "truncated": more}), nil
}

// making is a file on its way.
type making struct {
	export  *models.Export
	card    *boards.Card
	request *boards.Request
	filters []string       // the ones in effect, in words
	reader  *locale.Locale // nil for a machine
	size    *counted
	to      sheet.Writer // nil for pages
	rows    int
	told    time.Time
}

func (m *making) begin(reader *locale.Locale) sheet.Writer {
	m.to = sheet.NewWriter(m.size, sheet.Format(m.export.Format), m.export.Title, reader)

	return m.to
}

func (m *making) fits(headers []string) error {
	if most, isLimited := columns[sheet.Format(m.export.Format)]; isLimited && len(headers) > most {
		return api.Fail(http.StatusUnprocessableEntity, api.ExportTooWide, "This kind of file cannot have so many columns.")
	}

	return nil
}

// about says that not all of the rows are in the file.
func (m *making) about(words words) string {
	if len(m.filters) == 0 {
		return ""
	}

	return words.filters + strings.Join(m.filters, " · ")
}

// tell says how far it is, now and then. It fails when nobody wants the file any more.
func (m *making) tell(ctx context.Context) error {
	if time.Since(m.told) < time.Second {
		return nil
	}
	m.told = time.Now()

	return tell(ctx, m.export, db.Values{"row_count": m.rows, "bytes": m.size.bytes.Load()})
}

// wrote counts the rows, and stops when the file is as big as it may be.
func (m *making) wrote(ctx context.Context, rows int) error {
	m.rows += rows
	size := m.size.bytes.Load()
	if to, waits := m.to.(interface{ Waiting() int64 }); waits {
		size += to.Waiting()
	}
	if size > services.From(ctx).Settings.Exports.Bytes {
		return errFull
	}

	return m.tell(ctx)
}

// most is how many rows the file may have.
func (m *making) most(ctx context.Context) int {
	settings := services.From(ctx).Settings
	if m.export.Format == string(sheet.PDF) {
		return min(settings.Exports.Rows, settings.Paper.Limits.Lines-1) // and the total
	}

	return settings.Exports.Rows
}

func (m *making) table(ctx context.Context) (more bool, err error) {
	var to sheet.Writer
	page, isPDF := (*pages)(nil), m.export.Format == string(sheet.PDF)
	if isPDF {
		if page, err = m.pages(ctx); err != nil {
			return false, err
		}
		defer page.stop()
		to = page
	} else {
		to = m.begin(m.reader)
	}
	if book, about := bookOf(to), m.about(said[language(ctx, m.export)]); book != nil && m.reader != nil && about != "" {
		if err := book.Text(about); err != nil {
			return false, err
		}
	}
	hasHeader, sums := false, &total{}
	rows := &steady[[]sheet.Cell]{cells: func(row []sheet.Cell) []sheet.Cell { return row }, write: to.Row}
	more, err = m.card.Every(ctx, m.request, m.most(ctx), func(some *block.Table) error {
		table, _ := sheet.Tabulate(some, m.reader)
		if !hasHeader {
			hasHeader = true
			if err := errors.Join(m.fits(table.Headers), to.Header(table.Headers)); err != nil {
				return err
			}
		}
		for _, row := range table.Rows {
			if err := rows.add(row); err != nil {
				return err
			}
		}
		sums.add(some, table.Rows)

		return m.wrote(ctx, len(table.Rows))
	})
	if errors.Is(err, errFull) {
		more, err = true, nil
	}
	if err == nil {
		err = rows.flush()
	}
	// Whoever reads the file sees what the screen shows. A machine wants only rows, and the
	// total of a file without all of them would not be the one of the table.
	if err == nil && m.reader != nil && !more && m.rows > 1 && m.export.Format != string(sheet.JSON) {
		end := to
		if isPDF {
			end = totals{page}
		}
		var blank bool
		rows.write = end.Row
		blank, err = sums.write(rows.add, func() (block.Keys, error) { return m.card.TotalRow(ctx, m.request) })
		switch why := said[language(ctx, m.export)].noTotal; {
		case err != nil || !blank:
		case isPDF:
			err = page.note(why)
		case bookOf(to) != nil:
			err = bookOf(to).Text(why)
		}
	}
	if isPDF && err != nil {
		page.stop()
	} else if isPDF && more {
		err = page.note(page.words.cut)
	}

	return more, errors.Join(err, to.Close())
}

func create(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}

	return os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
}

// ready says that the file is there, for as long as it was asked for.
func ready(ctx context.Context, export *models.Export, values db.Values) db.Values {
	values["status"] = models.ExportReady
	values["expires_at"] = date.Now(ctx).Add(export.ExpiresAt.Sub(export.CreatedAt))

	return values
}

// counted may be read while a PDF is being written.
type counted struct {
	to    io.Writer
	bytes atomic.Int64
}

func (c *counted) Write(some []byte) (int, error) {
	n, err := c.to.Write(some)
	c.bytes.Add(int64(n))

	return n, err
}
