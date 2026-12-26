// Package writes changes rows in the databases of the customers, and is the only thing that does.
// It never takes SQL: an administrator marks a table, with the columns and the limits, or a
// procedure, and gives it to people. Whoever writes still sees only the rows and the columns that
// the rules of the source open to them, and what they do not see is not there.
package writes

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"app/api"
	"app/engine/sqlgen"
	"app/engine/writing"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/sources"
	"app/tenant"
)

// Access is what one person may do with a target, now.
type Access struct {
	Target *models.WriteTarget
	// Source is the one that the target is of. What is written may be the database of a customer in
	// place of it.
	Source *models.DataSource
	// Fields are the ones that the person may know of.
	Fields []writing.Field
	// Undoes: they may see and undo what others did.
	Undoes bool

	rows *sqlgen.RowScope
	only []sqlgen.Only // that the rows have to be in, from the rules and from the token
	mine []sqlgen.Only // from the token alone
	// fixed are the parameters of a procedure that the token chose.
	fixed map[string]any
	by    by
}

// by is who writes, for the record.
type by struct {
	token *int64
	name  *string
}

// Find gives the target to a member who may use it. To anybody else it does not exist.
func Find(ctx context.Context, ulid string) (*Access, error) {
	target, err := tenant.Query[models.WriteTarget](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	if !Usable(may, &target) {
		return nil, api.NotFound()
	}
	access, err := enter(ctx, &target)
	if err != nil {
		return nil, err
	}
	access.Undoes = tenant.Role(ctx).Includes(models.Admin) // who has every row, whatever the rules
	if may.External() && !access.Source.PerCustomer && access.Source.CustomerID == nil && access.rows == sqlgen.EveryRow {
		// Nothing in this database says which rows are of their customer.
		return nil, api.NotFound()
	}

	return access, nil
}

// Usable tells whether a member may use a target, which takes the grant and the data source.
func Usable(may *permissions.Permissions, target *models.WriteTarget) bool {
	return may.Writes(target.ID) && may.Includes(permissions.Place{Source: &target.DataSourceID})
}

// Visitor is Find for who has the token of an embed, which names the target. Locks are the values
// that the token chose, by the names of the fields.
func Visitor(ctx context.Context, ulid string, token int64, name *string, locks map[string]any) (*Access, error) {
	target, err := tenant.Query[models.WriteTarget](ctx).WhereEq("ulid", ulid).WhereEq("embeds", true).First(ctx)
	if err != nil {
		return nil, err
	}
	access, err := enter(ctx, &target)
	if err != nil {
		return nil, err
	}
	access.by = by{&token, name}

	return access, access.lock(ctx, locks)
}

// lock keeps the person inside of some values. One that the target cannot follow closes it, for the
// token would protect nothing.
func (a *Access) lock(ctx context.Context, locks map[string]any) error {
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return err
	}
	a.fixed = map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(locks)) {
		field := a.field(name)
		if field == nil {
			return api.NotFound()
		}
		values, isList := locks[name].([]any)
		if !isList {
			values = []any{locks[name]}
		}
		only := sqlgen.Only{Column: name}
		for _, value := range values {
			value, reason := (&writing.Field{Kind: field.Kind}).Value(a.Source.Engine, value, zone)
			if reason != "" {
				return api.NotFound()
			}
			only.Values = append(only.Values, value)
		}
		if a.Target.Kind == models.WriteTable {
			a.mine, a.only = append(a.mine, only), append(a.only, only)

			continue
		}
		if len(only.Values) != 1 {
			return api.NotFound()
		}
		a.fixed[name] = only.Values[0]
	}
	if a.Target.Kind == models.WriteProcedure {
		a.Fields = slices.DeleteFunc(slices.Clone(a.Fields), func(f writing.Field) bool { return a.fixed[f.Name] != nil })
	}

	return nil
}

func enter(ctx context.Context, target *models.WriteTarget) (*Access, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", target.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}
	if role, err := rowaccess.Role(ctx, &source); err != nil {
		return nil, err
	} else if role != "" {
		// The login that writes is another one, and reads what their role may not.
		return nil, rowaccess.Refused("row_scope_role_writes")
	}
	access := &Access{Target: target, Source: &source}
	if access.rows, err = rowaccess.Scope(ctx, &source); err != nil {
		return nil, err
	}
	if target.Kind == models.WriteProcedure {
		if access.rows != sqlgen.EveryRow {
			// It may touch any row, and no rule reaches inside of it.
			return nil, rowaccess.Refused("row_scope_prepared_query_required")
		}
		access.Fields = target.Fields.V

		return access, nil
	}
	only, isVisible := access.rows.Only(target.Subject)
	if !isVisible {
		return nil, api.NotFound()
	}
	access.only = only
	for _, field := range target.Fields.V {
		if access.rows.ShowsColumn(target.Subject, field.Name) {
			access.Fields = append(access.Fields, field)
		} else if field.Key {
			return nil, api.NotFound() // they could not say which row they mean
		}
	}

	return access, nil
}

// Unwritable is why nothing can be written now, or empty. It is about the database that would be
// written, which may be the one of a customer.
func (a *Access) Unwritable(ctx context.Context) (string, error) {
	source, err := sources.Answering(ctx, a.Source)
	if err != nil {
		return "", err
	}

	return sources.Unwritable(source), nil
}

// Held are the fields with only one value that the person may give to a new row.
func (a *Access) Held() []string {
	var held []string
	for _, only := range a.only {
		if len(only.Values) == 1 && a.field(only.Column) != nil && !slices.Contains(held, only.Column) {
			held = append(held, only.Column)
		}
	}

	return held
}

func (a *Access) names() []string { return named(a.Fields) }

func named(fields []writing.Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}

	return names
}

func (a *Access) field(name string) *writing.Field {
	at := slices.IndexFunc(a.Fields, func(f writing.Field) bool { return f.Name == name })
	if at < 0 {
		return nil
	}

	return &a.Fields[at]
}

func key(target *models.WriteTarget) []writing.Field {
	return slices.DeleteFunc(slices.Clone(target.Fields.V), func(f writing.Field) bool { return !f.Key })
}

// restricted: they do not see every row, so the reasons of the database could tell them of others.
func (a *Access) restricted() bool { return len(a.only) > 0 || len(a.fixed) > 0 }

func invalid(details any) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.", details)
}
