package connectors

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/api"
	"app/catalog"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Slice is which rows of a table to give.
type Slice struct {
	From, To string // days, both of them in it, for a table that has days
	After    int64  // the row where the slice before ended
	Limit    int
}

// Rows are some of a table of an account, as the service gave them.
type Rows struct {
	Columns []RowColumn
	Rows    [][]any
	// Next is where the next slice begins, or 0 when this is the last one.
	Next int64
	// SyncedAt is when the table was read. The slices of two readings do not go together.
	SyncedAt *time.Time
}

type RowColumn struct {
	Name string      `json:"name"`
	Type result.Type `json:"type"`
}

const rowNumber = "_row"

// RowsOf reads the rows of one account, also where its table has the ones of others.
func RowsOf(ctx context.Context, account *models.ConnectorAccount, stream string, slice Slice) (*Rows, error) {
	table, err := tenant.Query[models.ConnectorTable](ctx).WhereEq("connector_account_id", account.ID).WhereEq("stream", stream).First(ctx)
	if err != nil {
		return nil, err
	}
	service, err := Of(account.Connector)
	if err != nil {
		return nil, err
	}
	known, err := Described(account)
	if err != nil {
		return nil, err
	}
	day := known[stream].Date
	if day == "" && slice.From+slice.To != "" {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This table has no days.", map[string][]string{"from": {"invalid"}})
	}
	found := &Rows{Columns: []RowColumn{}, Rows: [][]any{}, SyncedAt: table.SyncedAt}
	if table.SyncedAt == nil {
		return found, nil
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", account.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}
	said, err := catalog.Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}

	where, args := []string{rowNumberOf + " > ?"}, []any{slice.After}
	for column, value := range owner(service, account) {
		where, args = append(where, quoted(column)+" = ?"), append(args, value)
	}
	if slice.From != "" {
		where, args = append(where, quoted(day)+" >= ?"), append(args, slice.From)
	}
	if slice.To != "" {
		where, args = append(where, quoted(day)+" <= ?"), append(args, slice.To)
	}
	// One row more says whether there is a next slice.
	sql := "SELECT " + rowNumberOf + " AS " + quoted(rowNumber) + ", t.* FROM " + quoted(table.Name) + " AS t WHERE " + strings.Join(where, " AND ") +
		" ORDER BY " + rowNumberOf + " LIMIT " + strconv.Itoa(slice.Limit+1)
	answer, err := services.From(ctx).Databases.Read(ctx, &source, sources.Origin{Name: "connector.rows"}, sources.Keep{}, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		if rows != sqlgen.EveryRow {
			return nil, rowaccess.Refused("row_scope_connected_accounts")
		}

		return &sqlgen.Query{SQL: sql, Args: args, Limit: slice.Limit, Rows: rows}, nil
	})
	if err != nil {
		return nil, err
	}
	var kept []int
	for i, column := range answer.Columns {
		if i == 0 || said[source.ID] != nil && said[source.ID].Column(table.Name, column.Name).Hidden {
			continue
		}
		kept = append(kept, i)
		found.Columns = append(found.Columns, RowColumn{column.Name, column.Type})
	}
	for _, row := range answer.Rows {
		cells := make([]any, len(kept))
		for i, from := range kept {
			cells[i] = row[from]
		}
		found.Rows = append(found.Rows, cells)
		if answer.Truncated {
			found.Next, _ = row[0].(int64)
		}
	}

	return found, nil
}

const rowNumberOf = "t.rowid"

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
