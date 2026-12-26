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
	"iter"
	"net/http"
	"slices"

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

// Queries are what a grant of a connection lets somebody ask it by themselves, each one with the
// ones before it: nothing, so that they only see what others made; with the builder, over tables
// and models; and SQL.
var Queries = []string{"none", "builder", "sql"}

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
	closed  map[subject]bool
	parents map[int64]int64 // of the folders, zero for the ones that are in no other
	// asks is what the grants of each connection let the member ask it by themselves.
	asks map[int64]int
	// inPage keeps SQL out of the page of another system, whatever the grants say.
	inPage bool
}

func Of(ctx context.Context) (*Permissions, error) {
	return For(ctx, tenant.UserID(ctx), tenant.Role(ctx))
}

// For are the permissions of another member of the organization.
func For(ctx context.Context, user int64, role models.Role) (*Permissions, error) {
	p := &Permissions{
		role: role, restricted: map[subject]bool{}, granted: map[subject]int{}, closed: map[subject]bool{}, parents: map[int64]int64{},
		asks: map[int64]int{}, inPage: tenant.InPage(ctx),
	}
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
	values = append(values, organization, organization, user, organization, user, organization, user)
	rows, err := db.Select[struct {
		Kind       models.Subject
		ID         int64
		Permission string
		Queries    string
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
		SELECT '' AS kind, 0 AS id, 'external' AS permission, '' AS queries FROM me
		UNION ALL SELECT kind, id, 'restricted', '' FROM things
			WHERE restricted = true OR customer_id IS NOT NULL OR kind = 'datasource' AND EXISTS (SELECT 1 FROM me)
		UNION ALL SELECT kind, id, 'closed', '' FROM things
			WHERE customer_id IN (SELECT id FROM customers WHERE organization_id = ? AND archived_at IS NOT NULL)
				OR customer_id IS NOT NULL AND EXISTS (SELECT 1 FROM me) AND customer_id NOT IN (SELECT customer_id FROM mine)
		UNION ALL SELECT t.kind, t.id, CASE WHEN mine.customer_part = 'team' THEN 'edit' ELSE 'view' END, ''
			FROM things t JOIN mine ON mine.customer_id = t.customer_id WHERE t.deleted_at IS NULL
		UNION ALL SELECT 'collection', id, 'edit', '' FROM collections WHERE organization_id = ? AND person_id = ?
		UNION ALL SELECT subject_type, subject_id, permission, queries FROM access_grants
			WHERE organization_id = ? AND user_id = ?
		UNION ALL SELECT subject_type, subject_id, permission, queries FROM group_access_grants g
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
			if row.Kind == models.DataSourceSubject && row.Queries != "" {
				p.asks[row.ID] = max(p.asks[row.ID], 1+slices.Index(Queries, row.Queries))
			}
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
// in. A folder says less than the one around it, and never more. To the people of a customer
// one of them was given, because nothing is open to them by itself.
func (p *Permissions) reaches(kind models.Subject, id int64, level int) bool {
	given := !p.external
	for of := range p.within(kind, id) {
		switch {
		case p.closed[of]:
			return false
		case p.granted[of] >= level:
			given = true
		case p.restricted[of]:
			return false
		}
	}

	return given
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

// External tells whether they are of a customer, and not of the organization.
func (p *Permissions) External() bool { return p.external }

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
	can := models.Abilities{Edit: p.Edit(kind, id), ManageAccess: p.Manage(kind, id)}
	if kind == models.DataSourceSubject {
		if asks := p.Asks(id); asks != "sql" {
			can.Queries = asks
		}
	}

	return can
}

// Asks is what the member may ask a connection by themselves. Without a grant that says it, it is
// what their role allows.
func (p *Permissions) Asks(source int64) string {
	of := subject{models.DataSourceSubject, source}
	asks := "sql"
	if level := p.asks[source]; p.restricted[of] && level > 0 {
		asks = Queries[level-1]
	}
	if p.inPage && asks == "sql" {
		return "builder"
	}

	return asks
}

// MustAsk refuses a question that the grants of the connection do not let the member write.
func (p *Permissions) MustAsk(source int64, sql bool) error {
	switch asks := p.Asks(source); {
	case asks == "none":
		return needs("You may see what others made with this connection, and not ask it anything new.", "builder")
	case sql && asks != "sql":
		return needs("You may use the builder with this connection, and not SQL.", "sql")
	}

	return nil
}

// MayAsk is MustAsk for who the context is of. What the server does by itself is nobody's.
func MayAsk(ctx context.Context, source int64, sql bool) error {
	if tenant.UserID(ctx) == 0 {
		return nil
	}
	p, err := Of(ctx)
	if err != nil {
		return err
	}

	return p.MustAsk(source, sql)
}

// Writes tells whether the member may use something that writes. It takes a grant of its own, which
// any role may have: nobody writes because of what they may see or edit.
func (p *Permissions) Writes(target int64) bool {
	return p.all() || p.granted[subject{models.WritingSubject, target}] > 0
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
