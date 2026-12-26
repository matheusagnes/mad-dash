package writes

import (
	"context"
	"net/http"
	"slices"

	"app/api"
	"app/engine/dashboard"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Open leaves of some targets the ones that a member may use.
func Open(ctx context.Context, may *permissions.Permissions, ulids []string) ([]string, error) {
	if len(ulids) == 0 || may == nil {
		return nil, nil
	}
	targets, err := tenant.Query[models.WriteTarget](ctx).WhereIn("ulid", ulids).Get(ctx)
	if err != nil {
		return nil, err
	}
	var open []string
	for i := range targets {
		if Usable(may, &targets[i]) {
			open = append(open, targets[i].ULID)
		}
	}

	return open, nil
}

// CheckPlaces refuses a layout with a target that was not in the one of before, unless the member
// may use it: whoever arranges a dashboard gives nobody what they do not have.
func CheckPlaces(ctx context.Context, may *permissions.Permissions, before, after *dashboard.Layout) error {
	added := slices.DeleteFunc(after.Writes(), func(ulid string) bool { return slices.Contains(before.Writes(), ulid) })
	open, err := Open(ctx, may, added)
	if err != nil {
		return err
	}
	for _, ulid := range added {
		if !slices.Contains(open, ulid) {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no such table or procedure to write.",
				map[string][]string{"layout.items.write": {"exists"}})
		}
	}

	return nil
}
