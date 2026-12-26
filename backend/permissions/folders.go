package permissions

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/tenant"
)

// MaxDepth is how many folders can be one inside of the other.
const MaxDepth = 8

// Folder is what decides who sees a folder. Parent is zero for one that is in no other.
type Folder struct {
	Parent     int64
	Person     int64
	Restricted bool
}

// Folders are all the ones of the organization, by id. The ones in the trash are there too:
// what is in one does not open to everybody because it was deleted.
func Folders(ctx context.Context) (map[int64]Folder, error) {
	rows, err := db.Select[struct {
		ID         int64
		ParentID   *int64
		PersonID   *int64
		Restricted bool
	}](ctx, "SELECT id, parent_id, person_id, restricted FROM collections WHERE organization_id = ?", tenant.Organization(ctx).ID)
	folders := make(map[int64]Folder, len(rows))
	for _, row := range rows {
		folder := Folder{Restricted: row.Restricted}
		if row.ParentID != nil {
			folder.Parent = *row.ParentID
		}
		if row.PersonID != nil {
			folder.Person = *row.PersonID
		}
		folders[row.ID] = folder
	}

	return folders, err
}

// MustFit refuses to put a folder in another when it would be inside of itself, or too deep.
// The caller has the lock of the organization, or two moves could make a circle together.
func MustFit(ctx context.Context, folder int64, parent int64) error {
	folders, err := Folders(ctx)
	if err != nil {
		return err
	}
	depth := func(id int64) int {
		levels := 0
		for ; id != 0 && levels <= MaxDepth; id = folders[id].Parent {
			if id == folder {
				return -1
			}
			levels++
		}

		return levels
	}
	above := depth(parent)
	if above < 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "A folder cannot be inside of itself.",
			map[string]string{"field": "parentUlid", "reason": "circle"})
	}
	if above+height(folders, folder, 0) > MaxDepth {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many folders one inside of the other.",
			map[string]string{"field": "parentUlid", "reason": "depth"})
	}

	return nil
}

// height is how many levels a folder has, counting itself.
func height(folders map[int64]Folder, id int64, so int) int {
	tallest := 0
	if so <= MaxDepth && id != 0 {
		for inner, folder := range folders {
			if folder.Parent == id {
				tallest = max(tallest, height(folders, inner, so+1))
			}
		}
	}

	return tallest + 1
}

// Opening is who would see or change something in another folder and cannot now.
type Opening struct {
	// Everybody: it goes to where nothing is closed, so whoever comes later sees it too.
	Everybody bool `json:"everybody,omitzero"`
	People    int  `json:"people"`
}

// Opens compares who has access in two folders, and gives nil when nobody gets more. Nil is for
// what is in no folder.
func Opens(ctx context.Context, from, to *int64) (*Opening, error) {
	folders, err := Folders(ctx)
	if err != nil {
		return nil, err
	}
	closed := func(at *int64) []int64 {
		var closed []int64
		if at != nil {
			id := *at
			for levels := 0; id != 0 && levels <= MaxDepth; id, levels = folders[id].Parent, levels+1 {
				if folders[id].Restricted {
					closed = append(closed, id)
				}
			}
		}

		return closed
	}
	before, after := closed(from), closed(to)
	if !slices.ContainsFunc(before, func(id int64) bool { return !slices.Contains(after, id) }) {
		return nil, nil // every door is still in the way
	}
	access, err := db.Select[struct {
		UserID     int64
		Role       models.Role
		SubjectID  *int64
		Permission *string
	}](ctx, `
		SELECT m.user_id, m.role, g.subject_id, g.permission FROM organization_user m
			LEFT JOIN access_grants g ON g.organization_id = m.organization_id AND g.user_id = m.user_id AND g.subject_type = 'collection'
			WHERE m.organization_id = ? AND m.deactivated_at IS NULL
		UNION ALL SELECT m.user_id, m.role, g.subject_id, g.permission FROM organization_user m
			JOIN access_group_members i ON i.organization_id = m.organization_id AND i.user_id = m.user_id
			JOIN group_access_grants g ON g.organization_id = i.organization_id AND g.access_group_id = i.access_group_id
			WHERE m.organization_id = ? AND m.deactivated_at IS NULL AND g.subject_type = 'collection'`,
		tenant.Organization(ctx).ID, tenant.Organization(ctx).ID)
	if err != nil {
		return nil, err
	}
	people := map[int64]models.Role{}
	granted := map[[2]int64]int{}
	for _, row := range access {
		people[row.UserID] = row.Role
		if row.SubjectID != nil && row.Permission != nil {
			of := [2]int64{row.UserID, *row.SubjectID}
			granted[of] = max(granted[of], levels[*row.Permission])
		}
	}
	reach := func(user int64, doors []int64) int {
		level := edit
		for _, door := range doors {
			if folders[door].Person != user {
				level = min(level, granted[[2]int64{user, door}])
			}
		}
		if !people[user].Includes(models.Editor) {
			level = min(level, view)
		}

		return level
	}
	opening := &Opening{Everybody: len(after) == 0}
	for user := range maps.Keys(people) {
		if !people[user].Includes(models.Admin) && reach(user, after) > reach(user, before) {
			opening.People++
		}
	}
	if !opening.Everybody && opening.People == 0 {
		return nil, nil
	}

	return opening, nil
}
