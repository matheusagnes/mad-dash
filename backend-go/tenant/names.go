package tenant

import (
	"context"
	"fmt"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/str"

	"app/input"
)

// Unique refuses a value that another row of the table has in the organization, even in the
// trash. Except is the row being edited.
func Unique(ctx context.Context, table, column string, except *int64) input.Rule {
	return input.Unique(table, column, &Organization(ctx).ID, except)
}

const maxSlug = 240 // of the 255 the columns have, to leave room for a number

// Slug makes a slug out of a name, or of otherwise when nothing is left of the name. No
// row of the table has it in the organization, not even in the trash.
func Slug(ctx context.Context, table, name, otherwise string) (string, error) {
	base := str.Slug(str.ASCII(name))
	base = base[:min(len(base), maxSlug)]
	if base == "" {
		base = otherwise
	}
	taken, err := db.Table(table).
		WhereEq("organization_id", Organization(ctx).ID).
		WhereLike("slug", base+"%", true).
		Pluck[string](ctx, "slug")
	slug := base
	for i := 2; slices.Contains(taken, slug); i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}

	return slug, err
}

// CreateWithSlug gives create a slug that nobody has, and another one when somebody else
// takes it in the meantime. Each attempt is a transaction, so that one that fails does not
// spoil the transaction of the caller.
func CreateWithSlug(ctx context.Context, table, name, otherwise string, create func(ctx context.Context, slug string) error) error {
	for attempt := 1; ; attempt++ {
		slug, err := Slug(ctx, table, name, otherwise)
		if err != nil {
			return err
		}
		err = db.Transaction(ctx, func(ctx context.Context) error { return create(ctx, slug) })
		if attempt == 3 || !db.IsUniqueViolation(err) {
			return err
		}
	}
}
