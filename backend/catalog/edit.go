package catalog

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/failure"
	"app/engine/meaning"
	engine "app/engine/model"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/tenant"
)

// Edited is what a table and its columns have after an edit, without the ones that went
// back to how the database has them.
type Edited struct {
	Table   *models.TableMetadataSummary   `json:"table"`
	Columns []models.ColumnMetadataSummary `json:"columns"`
}

// Edit changes how a table is shown, and the columns in the patches. All of it goes in, or
// nothing.
func Edit(ctx context.Context, source *models.DataSource, table string, attributes any, patches []any) (*Edited, error) {
	edited := &Edited{Columns: []models.ColumnMetadataSummary{}}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		e, err := edit(ctx, source, table)
		if err != nil {
			return err
		}
		row := e.metadata.Table(table)
		row.DataSourceID = source.ID
		if attributes != nil {
			if err := e.table(ctx, row, input.NewData(attributes)); err != nil {
				return err
			}
			if err := store(ctx, row, row.ID, row.Empty()); err != nil {
				return err
			}
		}
		if !row.Empty() {
			edited.Table = new(row.Summary())
		}

		var touched []*models.ColumnMetadata
		for _, patch := range patches {
			data := input.NewData(patch)
			native, known := e.columns[table][data.String("column")]
			if !known {
				return refuse("Unknown column for this table.", "unknown_column", "table", table, "column", data.String("column"))
			}
			column := e.metadata.Column(table, data.String("column"))
			for _, other := range touched {
				if other.Column == column.Column {
					column = other
				}
			}
			column.DataSourceID = source.ID
			if err := e.column(column, native, data); err != nil {
				return err
			}
			if !slices.Contains(touched, column) {
				touched = append(touched, column)
			}
		}
		for _, column := range touched {
			if err := store(ctx, column, column.ID, column.Empty()); err != nil {
				return err
			}
			if !column.Empty() {
				edited.Columns = append(edited.Columns, column.Summary())
			}
		}

		return nil
	})

	return edited, err
}

// Reset forgets what was said of a column, or of a table and all its columns.
func Reset(ctx context.Context, source *models.DataSource, table, column string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		columns := tenant.Query[models.ColumnMetadata](ctx).WhereEq("data_source_id", source.ID).WhereEq("table_name", table)
		if column != "" {
			_, err := columns.WhereEq("column_name", column).Delete(ctx)

			return err
		}
		if _, err := columns.Delete(ctx); err != nil {
			return err
		}
		_, err := tenant.Query[models.TableMetadata](ctx).WhereEq("data_source_id", source.ID).WhereEq("table_name", table).Delete(ctx)

		return err
	})
}

// Prune forgets what was said of tables and columns that are gone.
func Prune(ctx context.Context, source *models.DataSource) (tables, columns int64, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if columns, err = tenant.Query[models.ColumnMetadata](ctx).WhereEq("data_source_id", source.ID).WhereNotNull("orphaned_at").Delete(ctx); err != nil {
			return err
		}
		tables, err = tenant.Query[models.TableMetadata](ctx).WhereEq("data_source_id", source.ID).WhereNotNull("orphaned_at").Delete(ctx)

		return err
	})

	return tables, columns, err
}

type editor struct {
	metadata *Metadata
	columns  map[string]map[string]string // the types, by table and column
}

func edit(ctx context.Context, source *models.DataSource, table string) (*editor, error) {
	metadata, err := Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	tables, err := Tables(ctx, source).Get(ctx)
	if err != nil {
		return nil, err
	}
	e := &editor{metadata[source.ID], map[string]map[string]string{}}
	for i := range tables {
		columns, err := tables[i].Columns()
		if err != nil {
			return nil, err
		}
		types := map[string]string{}
		for _, column := range columns {
			types[column.Name] = column.Type
		}
		e.columns[tables[i].TableTitle] = types
	}
	if e.columns[table] == nil {
		return nil, refuse("Unknown table for this connection.", "unknown_table", "table", table)
	}

	return e, nil
}

// store keeps the row, or deletes it when it says nothing: what the database says later is
// then seen again.
func store[M any, P interface {
	*M
	SetOrganization(id int64)
}](ctx context.Context, row P, id int64, empty bool) error {
	switch {
	case empty && id == 0:
		return nil
	case empty:
		_, err := tenant.Query[M](ctx).WhereEq("id", id).Delete(ctx)

		return err
	case id == 0:
		return tenant.Create(ctx, row)
	}

	return model.Save(ctx, (*M)(row))
}

func (e *editor) table(ctx context.Context, row *models.TableMetadata, data input.Data) error {
	describe(data, &row.DisplayName, &row.Description, &row.Hidden)
	if data.Has("internal") {
		row.Internal = data.Bool("internal")
	}
	if data.Has("library") {
		row.InLibrary = data.Bool("library")
	}
	if data.Has("kind") {
		row.Kind = text(data, "kind")
	}
	owner, err := tenant.Owner(ctx, data, row.OwnerID)
	if err != nil {
		return err
	}
	row.OwnerID = owner
	if data.Has("labelColumn") {
		row.LabelColumn = text(data, "labelColumn")
		if label := row.LabelColumn; label != nil {
			if _, ok := e.columns[row.Table][*label]; !ok {
				return refuse("Unknown column for this table.", "unknown_column", "table", row.Table, "column", *label)
			}
		}
	}

	return nil
}

func (e *editor) column(row *models.ColumnMetadata, native string, data input.Data) error {
	describe(data, &row.DisplayName, &row.Description, &row.Hidden)
	if data.Has("notAdditive") {
		row.NotAdditive = data.Bool("notAdditive")
	}
	if err := mean(row, native, data); err != nil {
		return err
	}
	if data.Has("readAs") {
		if err := readAs(row, native, data); err != nil {
			return err
		}
	}
	if data.Has("fk") {
		return e.point(row, data)
	}

	return nil
}

func describe(data input.Data, name, description **string, hidden *bool) {
	if data.Has("displayName") {
		*name = text(data, "displayName")
	}
	if data.Has("description") {
		*description = text(data, "description")
	}
	if data.Has("hidden") {
		*hidden = data.Bool("hidden")
	}
}

// readAs says that the values of a column are of another type. What they mean was chosen for the
// type of the column, so it is not kept.
func readAs(row *models.ColumnMetadata, native string, data input.Data) error {
	kind, reading := text(data, "readAs.type"), text(data, "readAs.read")
	if kind == nil && reading == nil {
		row.ReadType, row.Reading = nil, nil

		return nil
	}
	// It is a text after all, whatever its values were found to be.
	if kind != nil && *kind == string(engine.String) && reading == nil && meaning.Type(native) == engine.String {
		row.ReadType, row.Reading = kind, new("")

		return nil
	}
	if kind == nil || reading == nil || !slices.Contains(engine.Readings(engine.FieldType(*kind)), engine.Reading(*reading)) {
		return refuse("readAs must have a type and a way to read it that go together.", "invalid_reading", "column", row.Column)
	}
	if of := meaning.Type(native); of != engine.String && of != engine.Number {
		return refuse(fmt.Sprintf("'%s' is already %s: only a text or a number can be read as something else.", row.Column, of),
			"invalid_reading", "column", row.Column)
	}
	row.ReadType, row.Reading, row.SemanticType, row.FormatOptions = kind, reading, nil, nil

	return nil
}

// mean follows the rules of a field in a model, so that a model made from the table is one
// that can be saved.
func mean(row *models.ColumnMetadata, native string, data input.Data) error {
	if data.Has("semanticType") {
		chosen := text(data, "semanticType")
		if chosen == nil || row.SemanticType == nil || *chosen != *row.SemanticType {
			row.FormatOptions = nil // they were for the other one
		}
		row.SemanticType = chosen
	}
	if row.SemanticType == nil {
		return nil
	}
	name, of := *row.SemanticType, meaning.Type(native)
	if all := engine.Meanings(""); !slices.Contains(all, name) {
		return refuse("semanticType must be one of: "+strings.Join(all, ", ")+".", "invalid_semantic_type", "column", row.Column)
	}
	numeric := slices.Contains(engine.Meanings(engine.Number), name)
	needed := engine.String
	if numeric {
		needed = engine.Number
	}
	if data.Has("semanticType") && of != needed {
		return refuse(fmt.Sprintf(`semanticType "%s" requires a %s column ('%s' is %s).`, name, needed, row.Column, of),
			"semantic_type_mismatch", "column", row.Column, "semanticType", name, "columnType", string(of))
	}
	if !data.Has("formatOptions") {
		return nil
	}

	row.FormatOptions = nil
	sent, _ := data.Get("formatOptions")
	if sent == nil {
		return nil
	}
	options, err := engine.ParseFormatOptions(sent, name)
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refuse(refused.Message, "invalid_format_options", "column", row.Column)
	}
	if err != nil || options == nil {
		return err
	}
	kept, err := json.Marshal(options)
	if err != nil {
		return err
	}
	row.FormatOptions = new(string(kept))

	return nil
}

// point says which row a value is about. The names end in a query, so they have to be
// names and not only to exist.
func (e *editor) point(row *models.ColumnMetadata, data input.Data) error {
	row.FKTable, row.FKKeyColumn, row.FKLabelColumn = text(data, "fk.table"), text(data, "fk.keyColumn"), text(data, "fk.labelColumn")
	if sent, _ := data.Get("fk"); sent == nil || empty(sent) {
		return nil
	}
	if row.FKTable == nil || row.FKKeyColumn == nil {
		return refuse("fk requires table and keyColumn.", "invalid_fk")
	}
	target := *row.FKTable
	if e.columns[target] == nil {
		return refuse("Unknown FK target table.", "unknown_table", "table", target)
	}
	for what, name := range map[string]*string{"key": row.FKKeyColumn, "label": row.FKLabelColumn} {
		if name == nil {
			continue
		}
		if _, ok := e.columns[target][*name]; !ok {
			return refuse("Unknown FK "+what+" column.", "unknown_column", "table", target, "column", *name)
		}
		if !engine.IsIdentifier(*name) {
			return refuse("FK columns must be identifier-shaped.", "unsupported_identifier", "column", *name)
		}
	}
	if !IsTableName(target) {
		return refuse("FK target table cannot be referenced.", "unsupported_identifier", "table", target)
	}

	return nil
}

func empty(value any) bool {
	for range ordered.Entries(value) {
		return false
	}

	return true
}

// IsTableName tells whether a query may name the table: a name, or a schema and a name.
func IsTableName(name string) bool {
	parts := strings.Split(name, ".")

	return len(parts) <= 2 && !slices.ContainsFunc(parts, func(part string) bool { return !engine.IsIdentifier(part) })
}

// text is nil for an empty text too.
func text(data input.Data, path string) *string {
	if value := strings.TrimSpace(data.String(path)); value != "" {
		return &value
	}

	return nil
}

func refuse(message, reason string, details ...any) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, failure.Details(append([]any{"reason", reason}, details...)...))
}
