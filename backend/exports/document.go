package exports

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg" // a logo may be one
	"image/png"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/boards"
	"app/customers"
	"app/engine/block"
	"app/engine/document"
	"app/engine/failure"
	"app/engine/locale"
	"app/engine/paper"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

const (
	// documentRows are all in memory, since a total may come before them.
	documentRows = 10_000
	// maxTemplates is how many a table may have.
	maxTemplates = 30
)

// Templates are the ones of a widget.
func Templates(ctx context.Context, widget int64) *model.Builder[models.DocumentTemplate] {
	return tenant.Query[models.DocumentTemplate](ctx).WhereEq("widget_id", widget)
}

// templateOf is the one that was asked for, if any. A file of a word processor needs one, and a PDF of
// it needs the converter.
func templateOf(ctx context.Context, card *boards.Card, data input.Data, format string) (*models.DocumentTemplate, error) {
	invalid := func(field, rule string) error {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", map[string][]string{field: {rule}})
	}
	ulid := data.String("document")
	if ulid == "" {
		if format == string(sheet.DOCX) {
			return nil, invalid("document", "required")
		}

		return nil, nil
	}
	found, err := Templates(ctx, card.Widget.ID).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	isPDF, services := format == string(sheet.PDF), services.From(ctx)
	switch {
	case !isPDF && (found.Labels != nil || format != string(sheet.DOCX)):
		return nil, invalid("format", "in")
	case isPDF && found.Labels != nil && services.Paper == nil:
		return nil, noPDF()
	case isPDF && found.Labels == nil && services.Converter == nil:
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ExportNoConverter, "This installation cannot make a PDF of a Word document: it has no converter.")
	}

	return &found, nil
}

// SaveTemplate keeps a new template, or changes one. What is nil or empty stays as it is.
func SaveTemplate(ctx context.Context, may *permissions.Permissions, widget *models.Widget, stored *models.DocumentTemplate, name string, word []byte, labels *document.Labels) (*models.DocumentTemplate, error) {
	if err := MustEdit(may, widget); err != nil {
		return nil, err
	}
	columns, err := Fields(ctx, may, widget)
	if err != nil {
		return nil, err
	}
	switch {
	case word != nil:
		opened, err := document.OpenWord(word)
		if err == nil && columns != nil {
			err = opened.Check(columns)
		}
		if err != nil {
			return nil, err
		}
	case labels != nil:
		err := labels.Validate()
		if err == nil && columns != nil {
			err = labels.Check(columns)
		}
		if err != nil {
			return nil, err
		}
	}
	if stored != nil {
		values := db.Values{"name": name}
		if word != nil {
			values["word"], values["labels"] = word, nil
		} else if labels != nil {
			values["word"], values["labels"] = nil, db.NewJSON(*labels)
		}

		return stored, model.Update(ctx, stored, values)
	}
	made := &models.DocumentTemplate{WidgetID: widget.ID, Name: name, Word: word, CreatedBy: tenant.Author(ctx)}
	if labels != nil {
		made.Labels = new(db.NewJSON(*labels))
	}

	return made, db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		count, err := Templates(ctx, widget.ID).Count(ctx)
		if err != nil {
			return err
		}
		if count >= maxTemplates {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This table has too many templates.", map[string]int{"max": maxTemplates})
		}

		return tenant.Create(ctx, made)
	})
}

// Fields are the names that a template of the widget may use. It is nil when the table cannot be
// read by itself, as one that waits for a parameter: whoever makes the document is told then.
func Fields(ctx context.Context, may *permissions.Permissions, widget *models.Widget) ([]string, error) {
	card, request, err := find(ctx, may, widget.ULID, input.NewData(nil))
	if err != nil {
		return nil, err
	}
	var columns []string
	_, err = card.Every(ctx, request, 1, func(some *block.Table) error {
		table, _ := sheet.Tabulate(some, nil)
		columns = table.Headers

		return nil
	})
	if _, refused := errors.AsType[*failure.Error](err); refused {
		return nil, nil
	}

	return columns, err
}

// Starter is a document that has every column, to be changed in a word processor.
func Starter(ctx context.Context, may *permissions.Permissions, widget *models.Widget, language string) ([]byte, error) {
	columns, err := Fields(ctx, may, widget)
	if err != nil {
		return nil, err
	}

	return document.Starter(columns, language)
}

// document fills a template. Without all of the rows it would say what is not true, so it is not made.
func (m *making) document(ctx context.Context, template *models.DocumentTemplate) error {
	filled, err := m.filling(ctx)
	if err != nil {
		return err
	}
	rows := &steady[[]sheet.Cell]{cells: func(row []sheet.Cell) []sheet.Cell { return row }, write: func(row []sheet.Cell) error {
		filled.Rows = append(filled.Rows, row)

		return nil
	}}
	more, err := m.card.Every(ctx, m.request, documentRows, func(some *block.Table) error {
		table, _ := sheet.Tabulate(some, m.reader)
		filled.Columns = table.Headers
		for _, row := range table.Rows {
			if err := rows.add(row); err != nil {
				return err
			}
		}

		return m.wrote(ctx, len(table.Rows))
	})
	if err == nil {
		err = rows.flush()
	}
	switch {
	case err != nil:
		return err
	case more:
		return told(document.ErrTooLarge)
	case len(filled.Rows) == 0:
		return api.Fail(http.StatusUnprocessableEntity, api.ExportEmpty, "The table has no rows to make a document of.")
	}
	if template.Labels != nil {
		sheets, err := template.Labels.V.Fill(*filled)
		if err != nil {
			return told(err)
		}
		_, err = services.From(ctx).Paper.Labels(ctx, *sheets, m.size)

		return told(err)
	}

	word, err := document.OpenWord(template.Word)
	if err != nil {
		return err
	}
	limit := services.From(ctx).Settings.Exports.Bytes
	if m.export.Format != string(sheet.PDF) {
		return told(word.Write(m.size, *filled, limit))
	}
	var made bytes.Buffer
	if err := word.Write(&made, *filled, min(limit, mostConverted)); err != nil {
		return told(err)
	}
	err = services.From(ctx).Converter.PDF(ctx, &made, m.size, limit)
	if errors.Is(err, document.ErrConverter) {
		return errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportConverterFailed, "The converter could not make a PDF of this document."))
	}

	return told(err)
}

// mostConverted is how large a document that is sent to the converter may be, before it is compressed.
const mostConverted = 200 << 20

// filling is what a document knows besides the rows.
func (m *making) filling(ctx context.Context) (*document.Table, error) {
	language := language(ctx, m.export)
	filled := &document.Table{Reader: m.reader, Title: m.card.Name, Organization: tenant.Organization(ctx).Name}
	if filled.Reader == nil {
		filled.Reader = new(locale.Of(language))
	}
	filled.Date = now(ctx, filled.Reader)
	collection := m.card.Widget.CollectionID
	if from := m.request.Dashboard; from != nil {
		collection = from.CollectionID
	}
	customer, err := customers.Of(ctx, collection)
	if err != nil {
		return nil, err
	}
	logo, err := appearance.Logo(ctx, appearance.Brand(ctx, customer))
	if err != nil || logo == nil {
		return filled, err
	}
	filled.Logo = asPNG(logo.Content)

	return filled, nil
}

// asPNG is nil for a drawing, which a document cannot have.
func asPNG(content []byte) []byte {
	picture, kind, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil
	}
	if kind == "png" {
		return content
	}
	var b bytes.Buffer
	if png.Encode(&b, picture) != nil {
		return nil
	}

	return b.Bytes()
}

// told says what the person can do about a document that was not made. It does not name the columns that
// are missing: they may be there, and hidden from them.
func told(err error) error {
	for _, limit := range []error{document.ErrTooLarge, paper.ErrTooLarge, paper.ErrTooLong} {
		if errors.Is(err, limit) {
			return errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportTooLarge, "The table is too large for a document."))
		}
	}
	if _, refused := errors.AsType[*failure.Error](err); refused {
		return errors.Join(err, api.Fail(http.StatusUnprocessableEntity, api.ExportTemplate, "The template asks for columns that the table does not have, or that are hidden from you."))
	}

	return err
}
