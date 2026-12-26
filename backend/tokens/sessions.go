package tokens

import (
	"cmp"
	"context"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/tenant"
)

// Mine returns the sessions a person may see from the one they are in, the last one used
// first. A provider that answers for one organization could sign in as any of its members,
// so from a session of its own only the ones that work there too are seen.
func Mine(ctx context.Context, user *models.User) ([]models.AccessToken, error) {
	return open(ctx, user.ID, func(token models.AccessToken) bool {
		return user.OnlyIn == 0 || token.OnlyIn != nil && *token.OnlyIn == user.OnlyIn
	})
}

// In returns the sessions of a member that open the current organization.
func In(ctx context.Context, user int64) ([]models.AccessToken, error) {
	here := tenant.Organization(ctx).ID

	return open(ctx, user, func(token models.AccessToken) bool {
		return (token.OnlyIn == nil || *token.OnlyIn == here) && (token.EndedIn == nil || !slices.Contains(token.EndedIn.V, here))
	})
}

func open(ctx context.Context, user int64, shown func(models.AccessToken) bool) ([]models.AccessToken, error) {
	all, err := model.Query[models.AccessToken]().WhereEq("user_id", user).Get(ctx)
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	all = slices.DeleteFunc(all, func(token models.AccessToken) bool { return over(ctx, &token, now) || !shown(token) })
	slices.SortFunc(all, func(a, b models.AccessToken) int {
		return cmp.Or(b.Used().Compare(a.Used()), cmp.Compare(b.ID, a.ID))
	})

	return all, nil
}

// End ends sessions everywhere.
func End(ctx context.Context, sessions []models.AccessToken) error {
	ids := make([]int64, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	_, err := model.Query[models.AccessToken]().WhereIn("id", ids).Delete(ctx)

	return err
}

// EndIn ends sessions in the current organization. One that also opens other organizations
// goes on there: what happens in those is not for this one to decide.
func EndIn(ctx context.Context, user int64, sessions []models.AccessToken) error {
	here := tenant.Organization(ctx).ID
	elsewhere, err := tenant.Unscoped[models.Membership]("only tells whether the person still works somewhere else").
		WhereEq("user_id", user).WhereNe("organization_id", here).WhereNull("deactivated_at").Exists(ctx)
	if err != nil {
		return err
	}
	if !elsewhere {
		return End(ctx, sessions)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, session := range sessions {
			// Read again: two organizations could end the same one together.
			token, err := model.Query[models.AccessToken]().WhereEq("id", session.ID).LockForUpdate().First(ctx)
			if db.IsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			if token.OnlyIn != nil {
				err = model.Delete(ctx, &token)
			} else {
				ended := []int64{here}
				if token.EndedIn != nil {
					ended = append(ended, token.EndedIn.V...)
				}
				err = model.Update(ctx, &token, db.Values{"ended_in": db.NewJSON(ended)})
				// Its browser asks for notices again when the person opens the studio in it.
				if err == nil {
					_, err = model.Query[models.PushDevice]().WhereEq("token_id", token.ID).Delete(ctx)
				}
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// Prune forgets the sessions that are over. They do not work any more, so this is only to
// not keep where people were. The notices of their devices go on: they are for whoever does not
// open the studio.
func Prune(ctx context.Context) error {
	now, lasts := date.Now(ctx), services.From(ctx).Settings.Sessions
	const over = "(expires_at <= ? OR created_at <= ? OR COALESCE(last_used_at, created_at) <= ?)"
	limits := []any{now, now.Add(-lasts.Age), now.Add(-lasts.Idle)}

	return db.Transaction(ctx, func(ctx context.Context) error {
		_, err := model.Query[models.PushDevice]().
			WhereIn("token_id", db.Table("personal_access_tokens").WhereRaw(over, limits...).Select("id")).
			Update(ctx, db.Values{"token_id": nil})
		if err != nil {
			return err
		}
		_, err = model.Query[models.AccessToken]().WhereRaw(over, limits...).Delete(ctx)

		return err
	})
}
