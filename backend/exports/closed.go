package exports

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/content"
	"app/engine/sheet"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

// Close keeps a file of the person as it is, for everybody who sees the widget and may read
// the same rows. The file stays where it was, and nothing writes it again.
func Close(ctx context.Context, may *permissions.Permissions, ulid, name string) (*models.ClosedReport, error) {
	export, err := Member(ctx).take(ctx, ulid)
	if err != nil {
		return nil, err
	}
	if export.WidgetULID == nil {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Only the file of a table can be closed.")
	}
	// Who may read a closed report is asked about the table alone, whose other card may not be there.
	if len(export.cards) > 1 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ReportBorrows, "A table with the number of another card as its goal cannot be closed.")
	}
	widget, err := content.Find[models.Widget](ctx, may, *export.WidgetULID)
	if err != nil {
		return nil, err
	}
	if err := may.MustEditContent(placeOf(widget)); err != nil {
		return nil, err
	}
	source := export.cards[0].Source
	inside, err := as(ctx, export.Export)
	if err != nil {
		return nil, err
	}
	from, err := export.cards[0].Reads(inside, export.board)
	if err != nil {
		return nil, err
	}
	report := &models.ClosedReport{
		ULID: export.ULID, WidgetID: widget.ID, DataSourceID: &source.ID, AnsweredBy: &from.ID, Name: name, Format: export.Format,
		RowCount: export.RowCount, Bytes: export.Bytes, Truncated: export.Truncated, Scope: *export.Scope, Filters: export.Filters, ClosedBy: tenant.Author(ctx),
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		used, err := tenant.Query[models.ClosedReport](ctx).Sum[*int64](ctx, "bytes")
		if err != nil {
			return err
		}
		most := services.From(ctx).Settings.Exports.Closed
		if used != nil && *used+report.Bytes > most || report.Bytes > most {
			return api.Fail(http.StatusUnprocessableEntity, api.ReportsFull, "The closed reports have no more room.", map[string]int64{"maxMegabytes": most >> 20})
		}
		if err := tenant.Create(ctx, report); err != nil {
			return err
		}
		moved, err := tenant.Query[models.Export](ctx).WhereEq("id", export.ID).Delete(ctx)
		if err == nil && moved == 0 { // it was closed twice, or its time was over
			return api.Fail(http.StatusNotFound, api.ResourceNotFound, "The export was not found.")
		}

		return err
	})
	if err != nil {
		return nil, err
	}

	return FindClosed(ctx, may, widget, report.ULID)
}

// Closed are the closed reports of a widget that the person may read, the last one first.
func Closed(ctx context.Context, may *permissions.Permissions, widget *models.Widget) ([]models.ClosedReport, error) {
	found, err := closedOf(ctx, widget).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	reader, theirs := newReader(may, widget), []models.ClosedReport{}
	for i := range found {
		reads, err := reader.reads(ctx, &found[i])
		if err != nil {
			return nil, err
		}
		if reads {
			theirs = append(theirs, found[i])
		}
	}

	return theirs, nil
}

func FindClosed(ctx context.Context, may *permissions.Permissions, widget *models.Widget, ulid string) (*models.ClosedReport, error) {
	report, err := closedOf(ctx, widget).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	reads, err := newReader(may, widget).reads(ctx, &report)
	if err == nil && !reads {
		err = api.Fail(http.StatusNotFound, api.ResourceNotFound, "The report was not found.")
	}

	return &report, err
}

// ClosedFile is where the file is, for who may take results out.
func ClosedFile(ctx context.Context, widget *models.Widget, report *models.ClosedReport) (path, name string, err error) {
	if err := permissions.MustDownload(ctx); err != nil {
		return "", "", err
	}
	subject := audit.Subject{Kind: audit.Widget, Ref: widget.ULID, Name: report.Name}
	if err := audit.Record(ctx, models.DownloadedAction, subject, audit.Details{"format": report.Format, "rows": report.RowCount, "closed": true}); err != nil {
		return "", "", err
	}

	return where(ctx, report.ULID), sheet.FileName(report.Name, sheet.Format(report.Format)), nil
}

// DeleteClosed is for who may edit the widget.
func DeleteClosed(ctx context.Context, may *permissions.Permissions, widget *models.Widget, report *models.ClosedReport) error {
	if err := may.MustEditContent(placeOf(widget)); err != nil {
		return err
	}
	if err := model.Delete(ctx, report); err != nil {
		return err
	}

	return discard(where(ctx, report.ULID))
}

// MayClose tells whether the person may keep reports of a widget, and delete them.
func MayClose(ctx context.Context, may *permissions.Permissions, widget *models.Widget) bool {
	return tenant.Role(ctx).Includes(models.Editor) && may.EditContent(placeOf(widget))
}

// MustEdit refuses who may not change a widget, and so not its templates.
func MustEdit(may *permissions.Permissions, widget *models.Widget) error {
	return may.MustEditContent(placeOf(widget))
}

func closedOf(ctx context.Context, widget *models.Widget) *model.Builder[models.ClosedReport] {
	return tenant.Query[models.ClosedReport](ctx).WhereEq("widget_id", widget.ID).With("closer")
}

func placeOf(widget *models.Widget) permissions.Place {
	return permissions.Place{Collection: widget.CollectionID, Source: &widget.DataSourceID}
}

// reader is a person before the closed reports of a widget. They may read the ones made by
// whoever could read the same as they can now, and all of them when they read every row.
type reader struct {
	may    *permissions.Permissions
	widget *models.Widget
	scopes map[[2]int64]scope // by data source, and the one that answered
}

type scope struct {
	every bool
	hash  string // empty when they read nothing
}

func newReader(may *permissions.Permissions, widget *models.Widget) *reader {
	return &reader{may, widget, map[[2]int64]scope{}}
}

func (r *reader) reads(ctx context.Context, report *models.ClosedReport) (bool, error) {
	// Without the source there are no rules to ask.
	if report.DataSourceID == nil || report.AnsweredBy == nil {
		return tenant.Role(ctx).Includes(models.Admin), nil
	}
	of := [2]int64{*report.DataSourceID, *report.AnsweredBy}
	theirs, known := r.scopes[of]
	if !known {
		var err error
		if theirs, err = r.scope(ctx, of); err != nil {
			return false, err
		}
		r.scopes[of] = theirs
	}

	return theirs.every || theirs.hash == report.Scope, nil
}

func (r *reader) scope(ctx context.Context, of [2]int64) (scope, error) {
	var sources [2]models.DataSource
	for i, id := range of {
		var err error
		if sources[i], err = tenant.WithTrash[models.DataSource](ctx).WhereEq("id", id).First(ctx); err != nil || !r.may.See(models.DataSourceSubject, id) {
			return scope{}, err
		}
	}
	source := &sources[0]
	key, every, err := keyOf(ctx, source, func() (*models.DataSource, error) { return &sources[1], nil })
	if err != nil || key == noRow {
		return scope{}, err
	}
	hash, err := hashed(map[string]string{r.widget.ULID: within(source, key)})

	return scope{every, hash}, err
}
