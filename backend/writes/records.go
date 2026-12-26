package writes

import (
	"context"
	"net/http"
	"slices"

	"app/api"
	"app/engine/sqlgen"
	"app/engine/writing"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

// PageSize is how many rows are shown at a time.
const PageSize = 25

// Asked is which rows somebody wants to see. Every name is one of a field that they know.
type Asked struct {
	Text       string
	Where      map[string]any // the value of some fields
	Order      string
	Descending bool
	Page       int
}

// Record is a row to change.
type Record struct {
	Key []any `json:"key"`
	// Version goes back with the change, which is refused when the row has another one by then.
	Version string `json:"version"`
	Values  []any  `json:"values"`
}

type Records struct {
	Rows []Record
	More bool
}

// Read gives the rows of the table that the person sees, with the login that only reads.
func (a *Access) Read(ctx context.Context, asked Asked) (*Records, error) {
	if a.Target.Kind != models.WriteTable {
		return nil, api.NotFound()
	}
	page := sqlgen.TablePage{Columns: a.names(), Only: slices.Clone(a.mine), Text: asked.Text, Order: asked.Order, Descending: asked.Descending, Key: named(key(a.Target))}
	if asked.Order != "" && a.field(asked.Order) == nil {
		return nil, unknown(asked.Order)
	}
	for _, field := range a.Fields {
		if field.Kind == writing.Text {
			page.Among = append(page.Among, field.Name)
		}
	}
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return nil, err
	}
	for name, sent := range asked.Where {
		field := a.field(name)
		if field == nil {
			return nil, unknown(name)
		}
		values, isList := sent.([]any)
		if !isList {
			values = []any{sent}
		}
		only := sqlgen.Only{Column: name}
		for _, value := range values {
			// The limits are for what is written.
			value, reason := (&writing.Field{Kind: field.Kind}).Value(a.Source.Engine, value, zone)
			if reason != "" {
				return nil, invalid(map[string]any{"field": name, "reason": reason})
			}
			only.Values = append(only.Values, value)
		}
		page.Only = append(page.Only, only)
	}
	page.Limit, page.Skip = PageSize, PageSize*max(0, min(asked.Page, 10_000)-1)

	answer, err := services.From(ctx).Databases.Read(ctx, a.Source, sources.Origin{Name: "write"}, sources.Keep{}, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.PageOf(rows, a.Target.Subject, a.Source.Engine, page)
	})
	if err != nil {
		return nil, err
	}
	found := &Records{Rows: make([]Record, len(answer.Rows)), More: answer.Truncated}
	for i, row := range answer.Rows {
		if found.Rows[i], err = a.record(row); err != nil {
			return nil, err
		}
	}

	return found, nil
}

func unknown(name string) error {
	return invalid(map[string]any{"field": name, "reason": writing.NotForUser})
}

// record is a row whose cells are the fields of the person.
func (a *Access) record(row []any) (Record, error) {
	record := Record{Key: []any{}, Values: row}
	for i, field := range a.Fields {
		if field.Key {
			record.Key = append(record.Key, row[i])
		}
	}
	var err error
	record.Version, err = writing.Version(a.names(), row)

	return record, err
}

func conflict(at int, reason string) error {
	message := "The row changed since it was read."
	if reason == Gone {
		message = "There is no such row."
	}

	return api.Fail(http.StatusConflict, api.WriteConflict, message, map[string]any{"change": at, "reason": reason})
}

// Why a change came too late.
const (
	Gone    = "gone"
	Changed = "changed"
)
