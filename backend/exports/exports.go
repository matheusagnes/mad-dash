// Package exports makes the files with all the rows of a table, away from the request. Each
// file is of the person who asked, is made with what they may read, and is there for a while.
package exports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/audit"
	"app/boards"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Formats are the kinds of file.
var Formats = []string{string(sheet.CSV), string(sheet.XLSX), string(sheet.JSON), string(sheet.PDF)}

// unfinished is how many a person may have at the same time: the queue is for everybody.
const unfinished = 3

// fields say which table it is. They are the ones of the request that draws it.
var fields = []string{"dash", "mode", "params", "filters", "reading"}

// Ask leaves an export for the queue. The locale is for numbers written for a reader, and
// nil for numbers written for a machine. Asking again for one that is not ready yet gives the
// same one.
func Ask(ctx context.Context, may *permissions.Permissions, widget string, data input.Data, format string, locale *string) (*models.Export, error) {
	card, _, err := find(ctx, may, widget, data)
	if err != nil {
		return nil, err
	}
	if err := permissions.MustDownload(ctx); err != nil {
		return nil, err
	}
	if format == string(sheet.PDF) && services.From(ctx).Paper == nil {
		return nil, noPDF()
	}
	asked := &ordered.Map{}
	for _, field := range fields {
		if value, sent := data.Get(field); sent {
			asked.Set(field, value)
		}
	}
	written, err := ordered.Canonical(asked)
	if err != nil {
		return nil, err
	}
	whole, err := json.Marshal([]any{widget, format, locale, string(written)})
	if err != nil {
		return nil, err
	}
	name := []rune(card.Name)
	export := &models.Export{
		UserID: tenant.UserID(ctx), WidgetULID: widget, Title: string(name[:min(len(name), 200)]), Format: format, Locale: locale,
		Asked: string(written), AskedHash: fmt.Sprintf("%x", sha256.Sum256(whole)), Status: models.ExportWaiting, ExpiresAt: date.Now(ctx).Add(services.From(ctx).Settings.Exports.Age),
	}
	isNew := false
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		waiting, err := Of(ctx).WhereIn("status", []string{models.ExportWaiting, models.ExportRunning}).Get(ctx)
		if err != nil {
			return err
		}
		if same := slices.IndexFunc(waiting, func(e models.Export) bool { return e.AskedHash == export.AskedHash }); same >= 0 {
			export = &waiting[same]

			return nil
		}
		isNew = true
		if len(waiting) >= unfinished {
			return api.Fail(http.StatusTooManyRequests, api.ExportTooMany, "Wait for the exports that are being made.")
		}

		return tenant.Create(ctx, export)
	})
	if err != nil {
		return nil, err
	}
	if !isNew {
		return export, nil
	}
	if _, err := queue.Dispatch(ctx, Write{export.ID}); err != nil {
		return nil, err
	}

	return Find(ctx, export.ULID)
}

func noPDF() error {
	return api.Fail(http.StatusUnprocessableEntity, api.ExportNoPDF, "This installation cannot make PDF files: the program for it, Typst, is not installed.")
}

// find gives the table where the person sees it.
func find(ctx context.Context, may *permissions.Permissions, widget string, data input.Data) (*boards.Card, *boards.Request, error) {
	request := &boards.Request{Origin: "export", Access: dashboard.Access{Studio: true}, Table: boards.FirstPage()}
	card, err := boards.Find(ctx, may, request, widget, data.String("dash"), data.String("mode") == "draft")
	if err != nil {
		return nil, nil, err
	}
	if err := request.Read(data); err != nil {
		return nil, nil, err
	}

	return card, request, card.MustBeTable()
}

// Of are the exports of the person that are still there.
func Of(ctx context.Context) *model.Builder[models.Export] {
	return tenant.Query[models.Export](ctx).WhereEq("user_id", tenant.UserID(ctx)).Where("expires_at", ">", date.Now(ctx))
}

// Find gives an export to who asked for it, and to nobody else.
func Find(ctx context.Context, ulid string) (*models.Export, error) {
	export, err := Of(ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusNotFound, api.ResourceNotFound, "The export was not found.")
	}

	return &export, err
}

// File is where the file of a ready export is. Who lost the access to the table since then
// does not get it.
func File(ctx context.Context, may *permissions.Permissions, ulid string) (path, name string, err error) {
	export, err := Find(ctx, ulid)
	if err != nil {
		return "", "", err
	}
	path = where(ctx, export)
	if _, err := os.Stat(path); export.Status != models.ExportReady || err != nil {
		return "", "", api.Fail(http.StatusNotFound, api.ResourceNotFound, "The file is not ready, or is not there any more.")
	}
	data, err := asked(export)
	if err != nil {
		return "", "", err
	}
	card, _, err := find(ctx, may, export.WidgetULID, data)
	if err != nil {
		return "", "", err
	}
	if err := permissions.MustDownload(ctx); err != nil {
		return "", "", err
	}
	scope, err := scopeOf(ctx, card)
	if err != nil {
		return "", "", err
	}
	if export.Scope == nil || *export.Scope != scope {
		return "", "", api.Fail(http.StatusForbidden, api.ExportOutdated, "What you may read changed after the file was made. Export the table again.")
	}

	details := audit.Details{"format": export.Format, "rows": export.RowCount}
	if err := audit.Record(ctx, models.DownloadedAction, audit.Subject{Kind: audit.Widget, Ref: export.WidgetULID, Name: export.Title}, details); err != nil {
		return "", "", err
	}

	return path, sheet.FileName(export.Title, sheet.Format(export.Format)), nil
}

// scopeOf tells apart what a person may read at one time and at another.
func scopeOf(ctx context.Context, card *boards.Card) (string, error) {
	rows, err := rowaccess.Scope(ctx, card.Source)
	if err != nil {
		return "", err
	}
	key, err := rows.Key()
	sum := sha256.Sum256([]byte(key))

	return hex.EncodeToString(sum[:]), err
}

func asked(export *models.Export) (input.Data, error) {
	written, err := ordered.Decode([]byte(export.Asked))

	return input.NewData(written), err
}

// Delete forgets an export. One that is being made stops.
func Delete(ctx context.Context, export *models.Export) error {
	if _, err := tenant.Query[models.Export](ctx).WhereEq("id", export.ID).Delete(ctx); err != nil {
		return err
	}

	return discard(where(ctx, export))
}

// Prune deletes the exports whose time is over, of every organization, and the files that
// no export has.
func Prune(ctx context.Context) (int, error) {
	old, err := tenant.Unscoped[models.Export]("the files of every organization are in one place").
		Where("expires_at", "<=", date.Now(ctx)).Delete(ctx)
	if err != nil {
		return 0, err
	}
	directory := services.From(ctx).Settings.Exports.Directory
	// The files are listed before the rows: one that appears between the two has its row.
	files, err := os.ReadDir(directory)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return int(old), err
	}
	left, err := tenant.Unscoped[models.Export]("the files of every organization are in one place").Pluck[string](ctx, "ulid")
	if err != nil {
		return int(old), err
	}
	known := map[string]bool{}
	for _, ulid := range left {
		known[ulid] = true
	}
	for _, file := range files {
		if !known[file.Name()] {
			err = errors.Join(err, discard(filepath.Join(directory, file.Name())))
		}
	}

	return int(old), err
}

func where(ctx context.Context, export *models.Export) string {
	return filepath.Join(services.From(ctx).Settings.Exports.Directory, export.ULID)
}

func discard(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}
