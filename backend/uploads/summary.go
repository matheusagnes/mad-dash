package uploads

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"strings"

	"app/models"
)

// Summary asks a table that is kept up to date by itself for the sums of its groups.
type Summary struct {
	Table string
	By    []string // the columns of each group
	Tags  []string // columns whose highest text in the group is given too
	Sums  []string
	Of    map[string]string // whose rows, by column
	// Period is the one that the rows are in, or nil for all of them.
	Period *Period
}

// Total is a group. Its texts are the ones of By and of Tags. A sum is not valid when no row has the number,
// which is not a zero, or when the table does not have the column.
type Total struct {
	Texts []string
	Sums  []sql.NullFloat64
}

// Summarize gives nothing when the table is not there.
func (s *Store) Summarize(ctx context.Context, source *models.DataSource, asked *Summary) ([]Total, error) {
	f := file{s.Databases.AccountsFile(ctx, source)}
	if _, err := os.Stat(f.path); os.IsNotExist(err) {
		return nil, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return nil, err
	}
	defer done()
	fields, err := fieldsOf(ctx, connection, asked.Table)
	if err != nil || fields == nil {
		return nil, err
	}
	column := func(name string) string {
		if slices.ContainsFunc(fields, func(c Field) bool { return c.Name == name }) {
			return quoted(name)
		}

		return "null"
	}
	var chosen, groups []string
	// A date is a text in the file, and the driver only leaves it so in an expression.
	for _, name := range asked.By {
		text := "cast(" + column(name) + " as text)"
		chosen, groups = append(chosen, "coalesce("+text+", '')"), append(groups, text)
	}
	for _, name := range asked.Tags {
		chosen = append(chosen, "coalesce(max(cast("+column(name)+" as text)), '')")
	}
	for _, name := range asked.Sums {
		chosen = append(chosen, "sum("+column(name)+")")
	}
	where, values := (&Delivery{Columns: fields, Of: asked.Of}).theirs()
	if p := asked.Period; p != nil {
		where, values = where+" and "+column(p.Column)+" >= ? and "+column(p.Column)+" < ?", append(values, p.From, p.To)
	}
	rows, err := connection.QueryContext(ctx, "select "+strings.Join(chosen, ", ")+" from main."+quoted(asked.Table)+" where "+where+" group by "+strings.Join(groups, ", "), values...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []Total
	for rows.Next() {
		one := Total{Texts: make([]string, len(asked.By)+len(asked.Tags)), Sums: make([]sql.NullFloat64, len(asked.Sums))}
		into := make([]any, 0, len(chosen))
		for i := range one.Texts {
			into = append(into, &one.Texts[i])
		}
		for i := range one.Sums {
			into = append(into, &one.Sums[i])
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		found = append(found, one)
	}

	return found, rows.Err()
}
