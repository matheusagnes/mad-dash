package conversations

import (
	"context"
	"errors"

	"go.laravel.com/model"

	"app/audit"
	"app/models"
	"app/tenant"
)

// ErrLeft is for a person who is gone, or may not ask any more.
var ErrLeft = errors.New("conversations: the person is gone, or may not ask any more")

// As is the context of somebody who asked for something that is done later. They may have left since.
func As(ctx context.Context, organizationID, userID int64) (context.Context, *models.Membership, error) {
	organization, err := model.Query[models.Organization]().WhereEq("id", organizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return ctx, nil, err
	}
	membership, err := tenant.Query[models.Membership](tenant.WithOrganization(ctx, &organization)).
		WhereEq("user_id", userID).WhereNull("deactivated_at").With("user").First(ctx)
	if err == nil && (membership.User == nil || membership.User.DeactivatedAt != nil || !membership.Role.Includes(models.Editor)) {
		err = ErrLeft
	}
	if err != nil {
		return ctx, nil, err
	}
	membership.Organization = &organization

	return audit.From(tenant.WithMembership(ctx, &membership), models.AssistantChannel, ""), &membership, nil
}
