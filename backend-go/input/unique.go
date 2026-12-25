package input

import (
	"context"
	"strconv"

	"go.laravel.com/db"
)

// Unique refuses a value another row of table already has in column. In a table of an
// organization, scope is its id. Except is the row being edited.
func Unique(table, column string, scope, except *int64) Rule {
	parameters := []string{table, column}
	if scope != nil || except != nil {
		ignored := "NULL"
		if except != nil {
			ignored = strconv.FormatInt(*except, 10)
		}
		parameters = append(parameters, ignored, "id")
	}
	if scope != nil {
		parameters = append(parameters, "organization_id", strconv.FormatInt(*scope, 10))
	}

	return Rule{Name: "unique", Parameters: parameters, Check: func(ctx context.Context, value any) (bool, error) {
		query := db.Table(table).WhereEq(column, Text(value))
		if scope != nil {
			query = query.WhereEq("organization_id", *scope)
		}
		if except != nil {
			query = query.WhereNe("id", *except)
		}
		taken, err := query.Exists(ctx)

		return !taken, err
	}}
}
