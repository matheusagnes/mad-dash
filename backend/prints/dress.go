package prints

import (
	"context"

	"app/appearance"
	"app/customers"
	"app/engine/chart"
	"app/engine/paper"
	"app/models"
	"app/tenant"
)

// dress is how the organization wants what it shows, on a page that is always white.
type dress struct {
	paper.Brand
	of     models.Brand
	charts chart.Dress
}

// dressed takes the first of the themes that exists, as the screen does. The customer is the one
// that the pages are of, or nil.
func dressed(ctx context.Context, customer *models.Customer, themes ...*int64) (*dress, error) {
	organization, brand := tenant.Organization(ctx), appearance.Brand(ctx, customer)
	letters, err := appearance.Font(ctx, brand)
	if err != nil {
		return nil, err
	}
	chosen, err := appearance.Look(ctx, customer, themes...)
	if err != nil {
		return nil, err
	}
	d := &dress{of: brand, Brand: paper.Brand{Font: letters}, charts: chart.Dress{Font: letters, Palette: organization.Palette(), Formats: organization.Formats()}}
	if chosen == nil {
		return d, nil
	}
	d.Accent, d.Strong = chosen.OnPaper()
	if len(chosen.Palette) > 0 {
		d.charts.Palette = chosen.Palette
	}
	if len(d.charts.Palette) == 0 {
		d.charts.Palette = []string{d.Accent}
	}

	return d, nil
}

// sign puts the logo, for the files that people take as documents.
func (d *dress) sign(ctx context.Context) error {
	logo, err := appearance.Logo(ctx, d.of)
	if err == nil && logo != nil {
		d.Logo = logo.Content
	}

	return err
}

// Dress is how a file looks that is not a dashboard on pages. It looks like the dashboard that it
// is about, or like the organization with nil.
func Dress(ctx context.Context, about *models.Dashboard) (paper.Brand, chart.Dress, error) {
	var customer *models.Customer
	var themes []*int64
	if about != nil {
		var err error
		if customer, err = customers.Of(ctx, about.CollectionID); err != nil {
			return paper.Brand{}, chart.Dress{}, err
		}
		themes = append(themes, about.ThemeID)
	}
	d, err := dressed(ctx, customer, themes...)
	if err != nil {
		return paper.Brand{}, chart.Dress{}, err
	}
	if err := d.sign(ctx); err != nil {
		return paper.Brand{}, chart.Dress{}, err
	}

	return d.Brand, d.charts, nil
}
