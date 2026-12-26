// Package keepers tells who hears that something of the organization stopped working.
package keepers

import (
	"context"

	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// Keeper is somebody, and which of the things are theirs to look after, by their index.
type Keeper struct {
	User models.User
	Of   []int
}

// Of gives the administrators, who look after everything, and who made each thing while they are
// still editors.
func Of(ctx context.Context, makers []*int64) ([]Keeper, error) {
	members, err := tenant.People(ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	theirs := map[int64][]int{}
	var ids []int64
	for _, member := range members {
		for i, maker := range makers {
			made := maker != nil && *maker == member.UserID && member.Role.Includes(models.Editor)
			if made || member.Role.Includes(models.Admin) {
				theirs[member.UserID] = append(theirs[member.UserID], i)
			}
		}
		if theirs[member.UserID] != nil {
			ids = append(ids, member.UserID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := model.Query[models.User]().WhereIn("id", ids).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	all := make([]Keeper, len(users))
	for i := range users {
		all[i] = Keeper{users[i], theirs[users[i].ID]}
	}

	return all, nil
}
