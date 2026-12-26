// Package permissions tells what a member may do with the data sources and collections of
// the organization. The role is the ceiling: a grant never gives an ability that the role
// does not have. Administrators are above grants, which they manage.
package permissions

import (
	"context"
	"iter"
	"net/http"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/tenant"
)

// levels in the order of what they allow. Each one includes the ones before it.
var levels = map[string]int{"view": view, "edit": edit, "manage": manage}

const (
	view = iota + 1
	edit
	manage
)

// Levels are the names a grant can have.
var Levels = []string{"view", "edit", "manage"}

type subject struct {
	Kind models.Subject
	ID   int64
}

// Permissions are the ones of a member.
type Permissions struct {
	role       models.Role
	restricted map[subject]bool
	granted    map[subject]int
	parents    map[int64]int64 // of the folders, zero for the ones that are in no other
}

func Of(ctx context.Context) (*Permissions, error) {
	return For(ctx, tenant.UserID(ctx), tenant.Role(ctx))
}

// For are the permissions of another member of the organization.
func For(ctx context.Context, user int64, role models.Role) (*Permissions, error) {
	p := &Permissions{role: role, restricted: map[subject]bool{}, granted: map[subject]int{}, parents: map[int64]int64{}}
	if p.all() {
		return p, nil
	}

	// What is in the trash counts: the models of a restricted source do not open to
	// everybody because the source was deleted.
	organization := tenant.Organization(ctx).ID
	rows, err := db.Select[struct {
		Kind       models.Subject
		ID         int64
		Permission string
	}](ctx, `
		SELECT 'datasource' AS kind, id, '' AS permission FROM data_sources
			WHERE organization_id = ? AND restricted = true
		UNION ALL SELECT 'collection', id, '' FROM collections
			WHERE organization_id = ? AND restricted = true
		UNION ALL SELECT 'collection', id, 'edit' FROM collections
			WHERE organization_id = ? AND person_id = ?
		UNION ALL SELECT subject_type, subject_id, permission FROM access_grants
			WHERE organization_id = ? AND user_id = ?
		UNION ALL SELECT subject_type, subject_id, permission FROM group_access_grants g
			JOIN access_group_members m ON m.organization_id = g.organization_id AND m.access_group_id = g.access_group_id
			WHERE g.organization_id = ? AND m.user_id = ?`,
		organization, organization, organization, user, organization, user, organization, user)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		of := subject{row.Kind, row.ID}
		if row.Permission == "" {
			p.restricted[of] = true
		} else {
			p.granted[of] = max(p.granted[of], levels[row.Permission])
		}
	}

	folders, err := Folders(ctx)
	if err != nil {
		return nil, err
	}
	for id, folder := range folders {
		p.parents[id] = folder.Parent
	}

	return p, nil
}

func (p *Permissions) all() bool { return p.role.Includes(models.Admin) }

// reaches tells whether the member has a level in the resource and in every folder that it is
// in. A folder says less than the one around it, and never more.
func (p *Permissions) reaches(kind models.Subject, id int64, level int) bool {
	for of := range p.within(kind, id) {
		if p.restricted[of] && p.granted[of] < level {
			return false
		}
	}

	return true
}

// within gives the resource, and then the folders around it.
func (p *Permissions) within(kind models.Subject, id int64) iter.Seq[subject] {
	return func(yield func(subject) bool) {
		for range MaxDepth + 1 {
			if !yield(subject{kind, id}) || kind != models.CollectionSubject || p.parents[id] == 0 {
				return
			}
			id = p.parents[id]
		}
	}
}

func (p *Permissions) See(kind models.Subject, id int64) bool {
	return p.all() || p.reaches(kind, id, view)
}

func (p *Permissions) Edit(kind models.Subject, id int64) bool {
	return p.all() || p.role.Includes(models.Editor) && p.reaches(kind, id, edit)
}

// Manage is to decide who has access. A resource open to everybody is still not theirs to
// restrict. Whoever manages a folder manages the ones in it.
func (p *Permissions) Manage(kind models.Subject, id int64) bool {
	if p.all() {
		return true
	}
	if !p.Edit(kind, id) {
		return false
	}
	for of := range p.within(kind, id) {
		if p.granted[of] >= manage {
			return true
		}
	}

	return false
}

func (p *Permissions) Abilities(kind models.Subject, id int64) models.Abilities {
	return models.Abilities{Edit: p.Edit(kind, id), ManageAccess: p.Manage(kind, id)}
}

// Hidden lists what the member may not know that exists, to leave out of a query.
func (p *Permissions) Hidden(kind models.Subject) []int64 {
	hidden := []int64{}
	if kind == models.CollectionSubject {
		for id := range p.parents {
			if !p.See(kind, id) {
				hidden = append(hidden, id)
			}
		}

		return hidden
	}
	for of := range p.restricted {
		if of.Kind == kind && !p.See(kind, of.ID) {
			hidden = append(hidden, of.ID)
		}
	}

	return hidden
}

// MustEdit refuses whoever may not change the resource. To someone who may not see it, it
// does not exist.
func (p *Permissions) MustEdit(kind models.Subject, id int64) error {
	if !p.See(kind, id) {
		return api.NotFound()
	}
	if !p.Edit(kind, id) {
		return needs("This resource is read-only for you.", "edit")
	}

	return nil
}

func (p *Permissions) MustManage(kind models.Subject, id int64) error {
	if err := p.MustEdit(kind, id); err != nil {
		return err
	}
	if !p.Manage(kind, id) {
		return needs("Managing access requires a manage grant.", "manage")
	}

	return nil
}

func needs(message, permission string) error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden, message, map[string]string{"requiredPermission": permission})
}
