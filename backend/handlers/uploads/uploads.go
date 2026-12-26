// Package uploads receives spreadsheets.
package uploads

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/engine/intake"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
	"app/uploads"
)

// History has the imports of the connection to the uploads that there is now.
func History(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("table", "sometimes|string|max:40")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := store(r).Source(r, may)
	if err != nil {
		return web.Fail(err)
	}
	query := tenant.Query[models.UploadImport](r)
	if source == nil {
		query = query.WhereNull("id")
	} else {
		query = query.WhereEq("data_source_id", source.ID)
	}
	if data.Has("table") {
		query = query.WhereEq("table_name", data.String("table"))
	}
	page, err := query.OrderByDesc("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.UploadImportSummary, len(page.Items()))
	for i := range page.Items() {
		shown[i] = page.Items()[i].Summary()
	}

	return api.Page(page, shown)
}

type preview struct {
	Sheets    []string          `json:"sheets"`
	Sheet     *string           `json:"sheet"`
	Columns   []uploads.Column  `json:"columns"`
	Rows      [][]string        `json:"rows"` // the first ones
	RowCount  int               `json:"rowCount"`
	Formulas  int               `json:"formulaCount"`
	Existing  *uploads.Existing `json:"existing"`
	CanImport bool              `json:"canImport"`
	// Missing and Extra are the columns that keep the rows from being added to the table.
	Missing []string `json:"missingColumns,omitzero"`
	Extra   []string `json:"extraColumns,omitzero"`
	// Repeated: this file went to this table before.
	Repeated bool   `json:"repeated,omitzero"`
	Token    string `json:"reviewToken"`
}

// Preview reads the whole file and changes nothing. Its token is needed to import.
func Preview(r *web.Request) *web.Response {
	sent, err := receive(r)
	if err != nil {
		return web.Fail(err)
	}
	defer sent.close()
	plan, err := store(r).Plan(r, &sent.Import)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(preview{
		sent.book.Sheets(), sent.Sheet(), sent.Columns(), sent.Review.Sample, sent.Review.Rows, sent.Review.Formulas,
		plan.Existing, plan.CanImport, plan.Missing, plan.Extra, plan.Repeated, plan.Token,
	})
}

type imported struct {
	Table    string                      `json:"table"`
	Columns  []uploads.Column            `json:"columns"`
	RowCount int                         `json:"rowCount"`
	Source   models.DataSourceSummary    `json:"dataSource"`
	Import   *models.UploadImportSummary `json:"import,omitzero"`
}

// Store imports what somebody reviewed, and only that.
func Store(r *web.Request) *web.Response {
	return save(r, true, func(sent *upload, plan *uploads.Plan) error {
		if !plan.CanImport || !hmac.Equal([]byte(plan.Token), []byte(sent.token)) {
			return refuse("stale_review")
		}

		return nil
	}, input.F("reviewToken", "required|string|size:64"))
}

// StoreCSV imports in one step, for programs.
func StoreCSV(r *web.Request) *web.Response {
	return save(r, false, func(sent *upload, plan *uploads.Plan) error {
		if sent.Mode == uploads.Create && plan.Existing != nil {
			return api.Fail(http.StatusConflict, api.UploadsTableExists,
				fmt.Sprintf("A table named %q already exists in this organization's uploads.", sent.Table), map[string]string{"table": sent.Table})
		}
		if sent.Mode == uploads.Append && !plan.CanImport {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The columns of the file are not the ones of the table.",
				map[string]any{"reason": "columns_differ", "missing": plan.Missing, "extra": plan.Extra})
		}

		return nil
	})
}

func save(r *web.Request, reviewed bool, check func(*upload, *uploads.Plan) error, more ...input.Field) *web.Response {
	sent, err := receive(r, more...)
	if err != nil {
		return web.Fail(err)
	}
	defer sent.close()
	source, record, err := store(r).Apply(r, sent.may, &sent.Import, func(plan *uploads.Plan) error { return check(sent, plan) })
	if err != nil {
		return web.Fail(err)
	}
	done := imported{
		Table: sent.Table, Columns: sent.Columns(), RowCount: sent.Review.Rows,
		Source: source.Summary(sent.may.Abilities(models.DataSourceSubject, source.ID)),
	}
	if reviewed {
		done.Import = new(record.Summary())
	}

	return api.Created(done)
}

func store(ctx context.Context) *uploads.Store {
	s := services.From(ctx)

	return &uploads.Store{Databases: s.Databases, Key: []byte(s.Settings.Key)}
}

type upload struct {
	uploads.Import
	may   *permissions.Permissions
	book  *intake.Book
	token string
	close func() error
}

// receive reads a file, once it is known that the person may import. The names are used as
// they come: a sheet can have a space at the end of its name.
func receive(r *web.Request, more ...input.Field) (*upload, error) {
	settings := services.From(r).Settings
	data, err := input.ReadExact(r)
	if err != nil {
		return nil, err
	}
	extensions := input.Rule{Name: "mimes", Parameters: []string{"csv", "txt", "xlsx"}, Check: func(_ context.Context, value any) (bool, error) {
		file, ok := value.(*web.Upload)

		return ok && slices.Contains([]string{"csv", "txt", "xlsx"}, extension(file)), nil
	}}
	data, err = data.Validate(r, append(more,
		input.F("file", fmt.Sprintf("required|file|max:%d", settings.UploadKB), extensions),
		input.F("table", "required|string", input.Matching(rowaccess.CanImport)),
		input.F("mode", "required", input.In(string(uploads.Create), string(uploads.Replace), string(uploads.Append))),
		input.F("sheet", "sometimes|nullable|string|max:255"),
		input.F("types", "sometimes|nullable|string|max:4096"),
	)...)
	if err != nil {
		return nil, err
	}
	types, err := typesIn(data.String("types"))
	if err != nil {
		return nil, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}
	if _, err := store(r).MustImport(r, may); err != nil {
		return nil, err
	}

	sent := data.File("file")
	file, err := sent.Open()
	if err != nil {
		return nil, err
	}
	u := &upload{may: may, token: data.String("reviewToken"), close: file.Close}
	u.Table, u.Mode, u.FileName = data.String("table"), uploads.Mode(data.String("mode")), sent.Name
	format := intake.CSV
	if extension(sent) == "xlsx" {
		format = intake.XLSX
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	if err == nil {
		u.Hash = hex.EncodeToString(hash.Sum(nil))
		u.book, err = intake.Open(r, file, sent.Size, format, settings.Upload)
	}
	if err == nil {
		u.Review, err = u.book.Review(r, data.String("sheet"), types)
	}
	if err == nil && u.Mode == uploads.Append {
		// The table says what its columns are, and not the file.
		if types, err = store(r).TypesToAppend(r, &u.Import); err == nil && types != nil {
			u.Review, err = u.book.Review(r, data.String("sheet"), types)
		}
	}
	if err != nil {
		file.Close()

		return nil, err
	}

	return u, nil
}

func extension(file *web.Upload) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Name)), ".")
}

func typesIn(text string) ([]intake.Type, error) {
	if text == "" {
		return nil, nil
	}
	var types []intake.Type
	if err := json.Unmarshal([]byte(text), &types); err != nil || slices.ContainsFunc(types, func(is intake.Type) bool {
		return !slices.Contains(intake.Types, is)
	}) {
		return nil, refuse("invalid_types")
	}
	if len(types) == 0 {
		return nil, nil
	}

	return types, nil
}

func refuse(reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Review the spreadsheet before importing.", map[string]string{"reason": reason})
}
