package access

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/models"
	"app/tenant"
)

// Ability lets in administrators and the editors that a group lent this part of their work to.
type Ability struct{ Of models.Ability }

func (m Ability) Handle(r *web.Request, next web.Next) *web.Response {
	if !tenant.Can(r, m.Of) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.",
			lacking{models.Admin, m.Of}))
	}

	return next(r)
}

// lacking is not a map, whose names come in another order each time: two refusals have to be the same,
// or one of them tells something.
type lacking struct {
	Role models.Role    `json:"requiredRole"`
	Of   models.Ability `json:"requiredAbility"`
}

// Lend reads what the groups of a member add to their role. Administrators need none, and
// whoever only reads gets none.
func Lend(ctx context.Context, member *models.Membership) error {
	if member.Role != models.Editor {
		return nil
	}
	groups, err := tenant.Query[models.AccessGroup](tenant.WithMembership(ctx, member)).WhereNotNull("abilities").
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", member.OrganizationID).WhereEq("user_id", member.UserID).Select("access_group_id")).Get(ctx)
	for i := range groups {
		member.Abilities = append(member.Abilities, groups[i].Gives()...)
	}

	return err
}
