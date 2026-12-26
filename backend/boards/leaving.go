package boards

import (
	"context"
	"net/http"

	"app/api"
	"app/customers"
	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

var errOtherCustomer = api.Fail(http.StatusUnprocessableEntity, api.LakeOtherCustomer,
	"It has something that was copied to the lake from a customer, and only goes out in a dashboard of that customer.")

// goingTo is the context of somebody who may read everything but what is of another customer, so
// that what the member may not see is told apart from it.
func goingTo(ctx context.Context, customer *models.Customer) context.Context {
	organization := tenant.Organization(ctx)

	return rowaccess.GoingTo(tenant.WithMembership(ctx, &models.Membership{
		OrganizationID: organization.ID, Organization: organization, Role: models.Admin,
	}), customer)
}

// MayGoTo refuses a card with something in the lake that came from another customer than the one
// that it is for, which may be none.
func (c *Card) MayGoTo(ctx context.Context, customer *models.Customer) error {
	if c.Source == nil || c.Source.Engine != models.LakeEngine {
		return nil
	}
	conceals, err := c.Conceals(goingTo(ctx, customer))
	if err == nil && conceals {
		err = errOtherCustomer
	}

	return err
}

// MayGoOut asks MayGoTo of the whole dashboard, for the customer that it is of.
func (d *Document) MayGoOut(ctx context.Context) error {
	customer, err := customers.Of(ctx, d.Dashboard.CollectionID)
	if err != nil {
		return err
	}
	for _, ulid := range d.Layout.Widgets() {
		// One that cannot be read shows nothing.
		if card, _ := d.Card(ctx, ulid); card != nil {
			if err := card.MayGoTo(ctx, customer); err != nil {
				return err
			}
		}
	}
	for i := range d.Filters {
		if d.Filters[i].Source == nil {
			continue
		}
		dataset, err := d.Dataset(ctx, d.Filters[i].Source.Dataset)
		if err != nil || dataset.ID == 0 {
			continue
		}
		source, err := d.sourceOf(ctx, dataset)
		if err != nil || source.Engine != models.LakeEngine {
			continue
		}
		if err := semantic.MustKnowAll(goingTo(ctx, customer), source, dataset); err != nil {
			return errOtherCustomer
		}
	}

	return nil
}
