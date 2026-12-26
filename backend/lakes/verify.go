package lakes

import (
	"context"
	"errors"
	"strings"
	"time"

	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// Verify counts again the rows of every published table of the installation. The error names none.
func Verify(ctx context.Context) (tables int, rows int64, err error) {
	engine := services.From(ctx).Lake
	if engine == nil {
		return 0, 0, nil
	}
	if err := answers(ctx, engine); err != nil {
		return 0, 0, errors.New("the engine of the lake does not answer")
	}
	all, err := tenant.Unscoped[models.LakeTable]("each one is counted in its organization, and nothing leaves but how many there are").
		WhereNotNull("published_at").WhereNotNull("rows").Get(ctx)
	if err != nil {
		return 0, 0, errors.New("the tables of the lake cannot be read")
	}
	for i := range all {
		ctx, err := within(ctx, all[i].OrganizationID)
		if ignoreMissing(err) != nil {
			return 0, 0, errors.New("the tables of the lake cannot be read")
		}
		if err != nil {
			continue
		}
		counted, err := count(ctx, &all[i])
		if err != nil {
			return 0, 0, errors.New("a table of the lake cannot be read")
		}
		if counted != *all[i].Rows {
			return 0, 0, errors.New("a table of the lake does not have the rows that it had")
		}
		tables, rows = tables+1, rows+counted
	}

	return tables, rows, nil
}

// answers waits a little: the engine may have started with whoever asks.
func answers(ctx context.Context, engine *lake.Client) error {
	for late := time.Now().Add(15 * time.Second); ; {
		_, err := engine.Healthy(ctx)
		if err == nil || time.Now().After(late) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func count(ctx context.Context, table *models.LakeTable) (int64, error) {
	return countWhere(ctx, table, "")
}

func countWhere(ctx context.Context, table *models.LakeTable, where string, args ...any) (int64, error) {
	home, err := Home(ctx)
	if err != nil {
		return 0, err
	}
	if home == nil {
		return 0, errors.New("lakes: there are tables and no source to read them")
	}
	counted, ok := int64(0), false
	// The catalog knows how many rows there are. The last column makes the engine open every file.
	counts := "count(*)"
	if table.Fields != nil && len(table.Fields.V) > 0 {
		counts += ", max(length(CAST(" + quoted(table.Fields.V[len(table.Fields.V)-1].Name) + " AS VARCHAR)))"
	}
	err = services.From(ctx).Databases.Extract(ctx, home, "SELECT "+counts+" FROM "+quoted(table.Name)+where, args, func(row []any) error {
		counted, ok = row[0].(int64)

		return nil
	})
	if err == nil && !ok {
		err = errors.New("lakes: the engine did not count")
	}

	return counted, err
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
