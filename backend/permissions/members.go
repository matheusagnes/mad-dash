package permissions

import (
	"context"
	"net/http"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/tenant"
)

// Members turns public ids into active members of the organization, in the same order, and
// refuses the ones that are not.
func Members(ctx context.Context, ulids []string) ([]*models.User, error) {
	memberships, err := tenant.Query[models.Membership](ctx).
		WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).
		With("user").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	users := map[string]*models.User{}
	for _, m := range memberships {
		users[m.User.ULID] = m.User
	}

	var found []*models.User
	var unknown []string
	for _, ulid := range ulids {
		if user := users[ulid]; user != nil {
			found = append(found, user)
		} else {
			unknown = append(unknown, ulid)
		}
	}
	if len(unknown) > 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Every userId must be a member of this organization.", struct {
				UserIDs []string `json:"userIds"`
				Unknown []string `json:"unknown"`
			}{[]string{"not_a_member"}, unknown})
	}

	return found, nil
}

// Forget takes away every access to a resource that is going to the trash.
func Forget(ctx context.Context, kind models.Subject, id int64) error {
	if _, err := tenant.Query[models.GroupAccessGrant](ctx).WhereEq("subject_type", kind).WhereEq("subject_id", id).Delete(ctx); err != nil {
		return err
	}
	_, err := tenant.Query[models.AccessGrant](ctx).WhereEq("subject_type", kind).WhereEq("subject_id", id).Delete(ctx)

	return err
}
