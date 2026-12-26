package writes

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	definition "app/engine/model"
	"app/engine/transport"
	"app/engine/writing"
	"app/models"
	"app/permissions"
	"app/services"
	"app/sources"
	"app/tenant"
)

const (
	maxFields  = 100
	MostRows   = 500 // that an administrator may allow in one action
	maxOptions = 200
)

// Check completes a target with what the database says of the table, and refuses what could not be
// written one row at a time.
func Check(ctx context.Context, source *models.DataSource, target *models.WriteTarget) error {
	if sources.Unwritable(source) == sources.NoWriterEngine {
		return api.Fail(http.StatusUnprocessableEntity, api.WriteUnavailable, "Nothing is written in this kind of data source.",
			map[string]string{"reason": sources.NoWriterEngine})
	}
	if len(target.Fields.V) > maxFields {
		return refuse("fields", "max")
	}
	seen := map[string]bool{}
	for i := range target.Fields.V {
		field := &target.Fields.V[i]
		at := "fields." + strconv.Itoa(i)
		if seen[strings.ToLower(field.Name)] || !definition.IsIdentifier(field.Name) {
			return refuse(at+".name", "name")
		}
		seen[strings.ToLower(field.Name)] = true
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return refuse(at+".min", "range")
		}
		if len(field.Options) > maxOptions {
			return refuse(at+".options", "max")
		}
	}
	if target.Kind == models.WriteProcedure {
		return checkProcedure(target)
	}

	return checkTable(ctx, source, target)
}

func refuse(field, reason string) error {
	return invalid(map[string]string{"field": field, "reason": reason})
}

func checkProcedure(target *models.WriteTarget) error {
	if !writing.Path(target.Subject) {
		return refuse("subject", "name")
	}
	for i := range target.Fields.V {
		field := &target.Fields.V[i]
		if !slices.Contains(writing.Kinds, field.Kind) {
			return refuse("fields."+strconv.Itoa(i)+".kind", "kind")
		}
		field.Change, field.Key, field.Nullable = writing.Always, false, !field.Required
	}
	target.CanCreate, target.CanUpdate, target.CanDelete, target.MostRows = false, false, false, 1

	return nil
}

func checkTable(ctx context.Context, source *models.DataSource, target *models.WriteTarget) error {
	known, err := services.From(ctx).Databases.Whole(ctx, source)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(known.Tables, func(t transport.Table) bool { return t.Name == target.Subject })
	if at < 0 || known.Tables[at].Type != "table" || !definition.IsIdentifier(target.Subject) {
		return refuse("subject", "table")
	}
	columns := map[string]transport.Field{}
	keys := 0
	for _, column := range known.Tables[at].Columns {
		columns[column.Name] = column
		if column.IsPrimary {
			keys++
		}
	}
	if keys == 0 {
		return refuse("subject", "key") // nothing would say which row it is
	}
	for i := range target.Fields.V {
		field := &target.Fields.V[i]
		column, isThere := columns[field.Name]
		if !isThere {
			return refuse("fields."+strconv.Itoa(i)+".name", "column")
		}
		if field.Kind = writing.KindOf(source.Engine, column.Type); field.Kind == "" {
			return refuse("fields."+strconv.Itoa(i)+".name", "kind")
		}
		field.Key, field.Nullable, field.Secret = column.IsPrimary, column.AllowNull && !column.IsPrimary, false
		if field.Key {
			keys--
			if field.Change == writing.Always {
				return refuse("fields."+strconv.Itoa(i)+".change", "key") // the row would be another one
			}
		}
	}
	if keys > 0 {
		return refuse("fields", "key")
	}
	if !target.CanCreate && !target.CanUpdate && !target.CanDelete {
		return refuse("canCreate", "nothing")
	}

	return nil
}

// People are who a target is given to.
type People struct {
	Users  []*models.User
	Groups []models.AccessGroup
}

// Save stores a target and who may use it, and writes that down.
func Save(ctx context.Context, target *models.WriteTarget, to People) error {
	change := "created"
	if target.ID != 0 {
		change = "changed"
	}
	names := []string{}
	for _, field := range target.Fields.V {
		if field.Change != writing.Never {
			names = append(names, field.Name)
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if target.ID == 0 {
			if err := tenant.Create(ctx, target); db.IsUniqueViolation(err) {
				return refuse("subject", "taken")
			} else if err != nil {
				return err
			}
		} else if stored, err := tenant.Query[models.WriteTarget](ctx).WhereEq("id", target.ID).First(ctx); err != nil {
			return err
		} else if err := model.Update(ctx, &stored, db.Values{ // target has the values already, and would save none
			"name": target.Name, "description": target.Description, "fields": target.Fields,
			"can_create": target.CanCreate, "can_update": target.CanUpdate, "can_delete": target.CanDelete, "embeds": target.Embeds, "most_rows": target.MostRows,
		}); err != nil {
			return err
		}
		if err := give(ctx, target, to); err != nil {
			return err
		}

		return audit.Record(ctx, models.WriteTargetChanged, audit.OfWriting(target), audit.Details{
			"change": change, "subject": target.Subject, "fields": names, "people": len(to.Users), "groups": len(to.Groups),
			"create": target.CanCreate, "update": target.CanUpdate, "delete": target.CanDelete, "embeds": target.Embeds,
		})
	})
}

func give(ctx context.Context, target *models.WriteTarget, to People) error {
	if err := permissions.Forget(ctx, models.WritingSubject, target.ID); err != nil {
		return err
	}
	for _, user := range to.Users {
		if err := tenant.Create(ctx, &models.AccessGrant{
			SubjectType: models.WritingSubject, SubjectID: target.ID, UserID: user.ID, Permission: "edit", Queries: "none", CreatedBy: tenant.Author(ctx),
		}); err != nil {
			return err
		}
	}
	for _, group := range to.Groups {
		if err := tenant.Create(ctx, &models.GroupAccessGrant{
			SubjectType: models.WritingSubject, SubjectID: target.ID, AccessGroupID: group.ID, Permission: "edit", Queries: "none", CreatedBy: tenant.Author(ctx),
		}); err != nil {
			return err
		}
	}

	return nil
}

// Given is who may use a target, besides the administrators.
func Given(ctx context.Context, target *models.WriteTarget) (People, error) {
	var to People
	users, err := tenant.Query[models.AccessGrant](ctx).WhereEq("subject_type", models.WritingSubject).WhereEq("subject_id", target.ID).With("user").OrderBy("id").Get(ctx)
	if err != nil {
		return to, err
	}
	groups, err := tenant.Query[models.GroupAccessGrant](ctx).WhereEq("subject_type", models.WritingSubject).WhereEq("subject_id", target.ID).With("group").OrderBy("id").Get(ctx)
	if err != nil {
		return to, err
	}
	for _, grant := range users {
		to.Users = append(to.Users, grant.User)
	}
	for _, grant := range groups {
		to.Groups = append(to.Groups, *grant.Group)
	}

	return to, nil
}

// Remove closes a target. What was written through it is forgotten with it.
func Remove(ctx context.Context, target *models.WriteTarget) error {
	return audit.Change(ctx, models.WriteTargetChanged, audit.OfWriting(target), audit.Details{"change": "deleted", "subject": target.Subject}, func(ctx context.Context) error {
		if err := permissions.Forget(ctx, models.WritingSubject, target.ID); err != nil {
			return err
		}

		return model.Delete(ctx, target)
	})
}

// Close takes the login that writes away from a data source, and everybody's permission to use what
// writes there. It is for a source that goes to the trash: nothing of this comes back with it.
func Close(ctx context.Context, source *models.DataSource) error {
	targets, err := tenant.Query[models.WriteTarget](ctx).WhereEq("data_source_id", source.ID).Get(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if err := permissions.Forget(ctx, models.WritingSubject, target.ID); err != nil {
			return err
		}
	}

	return model.Update(ctx, source, db.Values{"write_username": nil, "write_password": nil})
}

// SetLogin chooses the login that writes in a data source, or none, and writes that down.
func SetLogin(ctx context.Context, source *models.DataSource, username, password *string) error {
	edited := *source
	if err := sources.SetWriter(ctx, &edited, username, password); err != nil {
		return err
	}
	if edited.WriteUsername != nil && sources.Unwritable(&edited) != "" {
		return api.Fail(http.StatusUnprocessableEntity, api.WriteUnavailable, "Nothing is written in this kind of data source.",
			map[string]string{"reason": sources.Unwritable(&edited)})
	}

	return audit.Change(ctx, models.WritingChanged, audit.OfDataSource(source), audit.Details{"on": edited.WriteUsername != nil}, func(ctx context.Context) error {
		return model.Update(ctx, source, db.Values{"write_username": edited.WriteUsername, "write_password": edited.WritePassword})
	})
}
