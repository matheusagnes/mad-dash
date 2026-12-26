// Package permissions tells what a member may do with the data sources and collections of
// the organization. The role is the ceiling: a grant never gives an ability that the role
// does not have. Administrators are above grants, which they manage.
//
// What is of a customer opens to the team of the customer and to its people, and to nobody else
// without a grant. For the people of a customer everything is closed that nobody opened to them:
// what is of another customer stays closed even with a grant.
package permissions

import (
	"context"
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
	external   bool
	restricted map[subject]bool
	granted    map[subject]int
	// closed is above any grant.
	closed map[subject]bool
}

func Of(ctx context.Context) (*Permissions, error) {
	return For(ctx, tenant.UserID(ctx), tenant.Role(ctx))
}

// For are the permissions of another member of the organization.
func For(ctx context.Context, user int64, role models.Role) (*Permissions, error) {
	p := &Permissions{role: role, restricted: map[subject]bool{}, granted: map[subject]int{}, closed: map[subject]bool{}}
	if p.all() {
		return p, nil
	}

	// What is in the trash counts: the models of a restricted source do not open to
	// everybody because the source was deleted.
	organization := tenant.Organization(ctx).ID
	// In a list of one customer, the others of the person are closed as if they were not theirs.
	one, only := "", []any{}
	if customer := tenant.Customer(ctx); customer != 0 && user == tenant.UserID(ctx) {
		one, only = "AND g.customer_id = ?", []any{customer}
	}
	values := append([]any{organization, user, organization, organization, organization, user}, only...)
	values = append(values, organization, organization, user, organization, user)
	rows, err := db.Select[struct {
		Kind       models.Subject
		ID         int64
		Permission string
	}](ctx, `
		WITH me AS (SELECT external FROM organization_user WHERE organization_id = ? AND user_id = ? AND external = true),
		things AS (
			SELECT 'datasource' AS kind, id, restricted, customer_id, deleted_at FROM data_sources WHERE organization_id = ?
			UNION ALL SELECT 'collection', id, restricted, customer_id, deleted_at FROM collections WHERE organization_id = ?
		),
		mine AS (
			SELECT g.customer_id, g.customer_part FROM access_groups g
				JOIN access_group_members m ON m.organization_id = g.organization_id AND m.access_group_id = g.id
				WHERE g.organization_id = ? AND m.user_id = ? AND g.customer_id IS NOT NULL `+one+`
		)
		SELECT '' AS kind, 0 AS id, 'external' AS permission FROM me
		UNION ALL SELECT kind, id, 'restricted' FROM things
			WHERE restricted = true OR customer_id IS NOT NULL OR EXISTS (SELECT 1 FROM me)
		UNION ALL SELECT kind, id, 'closed' FROM things
			WHERE customer_id IN (SELECT id FROM customers WHERE organization_id = ? AND archived_at IS NOT NULL)
				OR customer_id IS NOT NULL AND EXISTS (SELECT 1 FROM me) AND customer_id NOT IN (SELECT customer_id FROM mine)
		UNION ALL SELECT t.kind, t.id, CASE WHEN mine.customer_part = 'team' THEN 'edit' ELSE 'view' END
			FROM things t JOIN mine ON mine.customer_id = t.customer_id WHERE t.deleted_at IS NULL
		UNION ALL SELECT subject_type, subject_id, permission FROM access_grants
			WHERE organization_id = ? AND user_id = ?
		UNION ALL SELECT subject_type, subject_id, permission FROM group_access_grants g
			JOIN access_group_members m ON m.organization_id = g.organization_id AND m.access_group_id = g.access_group_id
			WHERE g.organization_id = ? AND m.user_id = ?`,
		values...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		of := subject{row.Kind, row.ID}
		switch row.Permission {
		case "external":
			p.external, p.role = true, models.Viewer
		case "restricted":
			p.restricted[of] = true
		case "closed":
			p.closed[of] = true
		default:
			p.granted[of] = max(p.granted[of], levels[row.Permission])
		}
	}

	return p, nil
}

func (p *Permissions) all() bool { return p.role.Includes(models.Admin) }

func (p *Permissions) reaches(of subject, level int) bool {
	return !p.closed[of] && (!p.restricted[of] && !p.external || p.granted[of] >= level)
}

// External tells whether they are of a customer, and not of the organization.
func (p *Permissions) External() bool { return p.external }

func (p *Permissions) See(kind models.Subject, id int64) bool {
	return p.all() || p.reaches(subject{kind, id}, view)
}

func (p *Permissions) Edit(kind models.Subject, id int64) bool {
	return p.all() || p.role.Includes(models.Editor) && p.reaches(subject{kind, id}, edit)
}

// Manage is to decide who has access. A resource open to everybody is still not theirs to
// restrict.
func (p *Permissions) Manage(kind models.Subject, id int64) bool {
	of := subject{kind, id}

	return p.all() || p.role.Includes(models.Editor) && p.granted[of] >= manage && !p.closed[of]
}

func (p *Permissions) Abilities(kind models.Subject, id int64) models.Abilities {
	return models.Abilities{Edit: p.Edit(kind, id), ManageAccess: p.Manage(kind, id)}
}

// Hidden lists what the member may not know that exists, to leave out of a query.
func (p *Permissions) Hidden(kind models.Subject) []int64 {
	hidden := []int64{}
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
