package permissions

import (
	"context"

	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// Place is what decides who sees a piece of content and who changes it: the collection it
// is filed in and the data source it reads. Nil is for none.
type Place struct {
	Collection, Source *int64
}

func (p *Permissions) SeeContent(at Place) bool {
	// What is in no collection is for the whole organization, which people of a customer are not.
	return (at.Collection == nil && !p.external || at.Collection != nil && p.See(models.CollectionSubject, *at.Collection)) &&
		(at.Source == nil || p.See(models.DataSourceSubject, *at.Source))
}

// Includes tells whether a card may be made of something for the member. The people of a customer
// see no models, only cards, which whoever made them chose to show, so for them this is about
// what is of another customer.
func (p *Permissions) Includes(at Place) bool {
	if !p.external {
		return p.SeeContent(at)
	}

	return (at.Collection == nil || !p.closed[subject{models.CollectionSubject, *at.Collection}]) &&
		(at.Source == nil || !p.closed[subject{models.DataSourceSubject, *at.Source}])
}

// EditContent needs no more than to see the data source: changing a model does not change
// the connection.
func (p *Permissions) EditContent(at Place) bool {
	return p.role.Includes(models.Editor) && p.SeeContent(at) &&
		(at.Collection == nil || p.Edit(models.CollectionSubject, *at.Collection))
}

// MustEditContent is for content that was already found, so the member sees it.
func (p *Permissions) MustEditContent(at Place) error {
	if !p.EditContent(at) {
		return needs("This resource is read-only for you.", "edit")
	}

	return nil
}

// Collection finds the one to file content in, which takes the right to edit it.
func (p *Permissions) Collection(ctx context.Context, ulid string) (*models.Collection, error) {
	collection, err := tenant.Query[models.Collection](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}

	return &collection, p.MustEdit(models.CollectionSubject, collection.ID)
}

// Except leaves out of a query the rows whose column names something of a kind that the
// member may not know that exists.
func Except[M any](query *model.Builder[M], p *Permissions, kind models.Subject, column string) *model.Builder[M] {
	hidden := p.Hidden(kind)
	if p.external && kind == models.CollectionSubject {
		return query.WhereNotNull(column).WhereNotIn(column, hidden)
	}
	if len(hidden) == 0 {
		return query
	}

	return query.WhereGroup(func(q *model.Builder[M]) *model.Builder[M] {
		return q.WhereNull(column).OrWhereGroup(func(q *model.Builder[M]) *model.Builder[M] {
			return q.WhereNotIn(column, hidden)
		})
	})
}
