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
	Customer   int64
	Restricted bool
	Archived   bool // its customer is
	Deleted    bool
}

// Folders are all the ones of the organization, by id. The ones in the trash are there too:
// what is in one does not open to everybody because it was deleted.
func Folders(ctx context.Context) (map[int64]Folder, error) {
	rows, err := db.Select[struct {
		ID         int64
		ParentID   int64
		PersonID   int64
		CustomerID int64
		Restricted bool
		Archived   bool
		Deleted    bool
	}](ctx, `SELECT f.id, COALESCE(f.parent_id, 0) AS parent_id, COALESCE(f.person_id, 0) AS person_id,
			COALESCE(f.customer_id, 0) AS customer_id, f.restricted, c.archived_at IS NOT NULL AS archived, f.deleted_at IS NOT NULL AS deleted
		FROM collections f LEFT JOIN customers c ON c.id = f.customer_id AND c.organization_id = f.organization_id
		WHERE f.organization_id = ?`, tenant.Organization(ctx).ID)
	folders := make(map[int64]Folder, len(rows))
	for _, row := range rows {
		folders[row.ID] = Folder{row.ParentID, row.PersonID, row.CustomerID, row.Restricted, row.Archived, row.Deleted}
	}

	return folders, err
}

// Within gives a folder and all the ones in it, those in the trash too.
func Within(folders map[int64]Folder, id int64) []int64 {
	found := []int64{id}
	for at := 0; at < len(found) && len(found) <= len(folders); at++ {
		for inner, folder := range folders {
			if folder.Parent == found[at] {
				found = append(found, inner)
			}
		}
	}

	return found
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
	// People are the ones of the organization.
	People    int        `json:"people"`
	Customers []Audience `json:"customers,omitzero"`
}

// Audience are the people of a customer. The name is only for who may know it.
type Audience struct {
	ID     int64  `json:"-"`
	Group  int64  `json:"-"`
	Name   string `json:"name,omitzero"`
	People int    `json:"people"`
}

// Opens compares who has access in two folders, and gives nil when nobody gets more. Nil is for
// what is in no folder.
func Opens(ctx context.Context, from, to *int64) (*Opening, error) {
	folders, err := Folders(ctx)
	if err != nil {
		return nil, err
	}
	in, err := peopleOf(ctx)
	if err != nil {
		return nil, err
	}

	return in.compare(in.reach(folders, from), in.reach(folders, to)), nil
}

// OpensFolder is Opens for a folder that goes inside of another one, or of none. There it is of
// the customer of that one.
func OpensFolder(ctx context.Context, id int64, parent *int64) (*Opening, error) {
	folders, err := Folders(ctx)
	if err != nil {
		return nil, err
	}
	in, err := peopleOf(ctx)
	if err != nil {
		return nil, err
	}
	before := in.reach(folders, &id)
	moved := folders[id]
	moved.Parent = 0
	if parent != nil {
		moved.Parent = *parent
		if of := folders[*parent].Customer; of != moved.Customer {
			moved.Customer, moved.Restricted = of, true
			// What it had given to other customers goes away.
			in.grants = slices.DeleteFunc(in.grants, func(g grant) bool { return g.SubjectID == id && g.CustomerID != 0 })
		}
	}
	folders[id] = moved

	return in.compare(before, in.reach(folders, &id)), nil
}

// audience is everybody in the organization, with what they were given.
type audience struct {
	members []struct {
		UserID   int64
		Role     models.Role
		External bool
	}
	grants    []grant
	customers []struct {
		UserID     int64
		GroupID    int64
		CustomerID int64
		Part       string
	}
}

type grant struct {
	UserID     int64
	SubjectID  int64
	Permission string
	CustomerID int64 // of the group that has it, zero for the others
}

func peopleOf(ctx context.Context) (*audience, error) {
	organization := tenant.Organization(ctx).ID
	in := &audience{}
	var err error
	if in.members, err = db.Select[struct {
		UserID   int64
		Role     models.Role
		External bool
	}](ctx, "SELECT user_id, role, external FROM organization_user WHERE organization_id = ? AND deactivated_at IS NULL", organization); err != nil {
		return nil, err
	}
	if in.grants, err = db.Select[grant](ctx, `
		SELECT user_id, subject_id, permission, 0 AS customer_id FROM access_grants WHERE organization_id = ? AND subject_type = 'collection'
		UNION ALL SELECT i.user_id, g.subject_id, g.permission, COALESCE(a.customer_id, 0) FROM group_access_grants g
			JOIN access_groups a ON a.organization_id = g.organization_id AND a.id = g.access_group_id
			JOIN access_group_members i ON i.organization_id = g.organization_id AND i.access_group_id = g.access_group_id
			WHERE g.organization_id = ? AND g.subject_type = 'collection'`, organization, organization); err != nil {
		return nil, err
	}
	in.customers, err = db.Select[struct {
		UserID     int64
		GroupID    int64
		CustomerID int64
		Part       string
	}](ctx, `SELECT i.user_id, a.id AS group_id, a.customer_id, a.customer_part AS part FROM access_groups a
		JOIN access_group_members i ON i.organization_id = a.organization_id AND i.access_group_id = a.id
		WHERE a.organization_id = ? AND a.customer_id IS NOT NULL`, organization)

	return in, err
}

// reached is how far each member gets in a folder.
type reached struct {
	open     bool // nothing is closed on the way
	customer int64
	levels   map[int64]int
}

func (in *audience) reach(folders map[int64]Folder, at *int64) reached {
	shared := Permissions{restricted: map[subject]bool{}, parents: map[int64]int64{}}
	archived, of := map[subject]bool{}, map[int64][]subject{}
	for id, folder := range folders {
		s := subject{models.CollectionSubject, id}
		shared.parents[id] = folder.Parent
		shared.restricted[s] = folder.Restricted || folder.Customer != 0
		archived[s] = folder.Archived
		of[folder.Customer] = append(of[folder.Customer], s)
	}
	people := map[int64]*Permissions{}
	for _, m := range in.members {
		p := shared
		p.role, p.external, p.granted, p.closed = m.Role, m.External, map[subject]int{}, archived
		if m.External {
			p.role, p.closed = models.Viewer, maps.Clone(archived)
			for customer, theirs := range of {
				for _, s := range theirs {
					p.closed[s] = p.closed[s] || customer != 0
				}
			}
		}
		people[m.UserID] = &p
	}
	give := func(user int64, s subject, level int) {
		if p := people[user]; p != nil {
			p.granted[s] = max(p.granted[s], level)
		}
	}
	for _, g := range in.grants {
		give(g.UserID, subject{models.CollectionSubject, g.SubjectID}, levels[g.Permission])
	}
	for id, folder := range folders {
		if folder.Person != 0 {
			give(folder.Person, subject{models.CollectionSubject, id}, edit)
		}
	}
	for _, c := range in.customers {
		level := view
		if c.Part == models.Team {
			level = edit
		}
		for _, s := range of[c.CustomerID] {
			if p := people[c.UserID]; p != nil && p.external {
				p.closed[s] = archived[s]
			}
			if !folders[s.ID].Deleted {
				give(c.UserID, s, level)
			}
		}
	}

	got := reached{open: true, levels: map[int64]int{}}
	if at != nil {
		got.customer = folders[*at].Customer
		for s := range shared.within(models.CollectionSubject, *at) {
			got.open = got.open && !shared.restricted[s]
		}
	}
	for user, p := range people {
		switch {
		case p.all(): // whatever happens
		case at == nil && p.external:
		case at == nil && p.role.Includes(models.Editor), at != nil && p.Edit(models.CollectionSubject, *at):
			got.levels[user] = edit
		case at == nil, p.See(models.CollectionSubject, *at):
			got.levels[user] = view
		}
	}

	return got
}

func (in *audience) compare(before, after reached) *Opening {
	opening := &Opening{Everybody: after.open && !before.open}
	of := map[int64]*Audience{}
	for _, m := range in.members {
		if after.levels[m.UserID] <= before.levels[m.UserID] {
			continue
		}
		if !m.External {
			opening.People++

			continue
		}
		for _, c := range in.customers {
			if c.UserID != m.UserID || after.customer != 0 && c.CustomerID != after.customer {
				continue
			}
			if of[c.CustomerID] == nil {
				of[c.CustomerID] = &Audience{ID: c.CustomerID, Group: c.GroupID}
			}
			of[c.CustomerID].People++
		}
	}
	for _, id := range slices.Sorted(maps.Keys(of)) {
		opening.Customers = append(opening.Customers, *of[id])
	}
	if !opening.Everybody && opening.People == 0 && opening.Customers == nil {
		return nil
	}

	return opening
}
