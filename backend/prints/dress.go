package prints

import (
	"context"

	"app/appearance"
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

// dressed takes the first of the themes that exists, as the screen does.
func dressed(ctx context.Context, themes ...*int64) (*dress, error) {
	organization := tenant.Organization(ctx)
	brand := organization.Brand()
	letters, err := appearance.Font(ctx, brand)
	if err != nil {
		return nil, err
	}
	chosen, err := appearance.Look(ctx, themes...)
	if err != nil {
		return nil, err
	}
	d := &dress{of: brand, Brand: paper.Brand{Font: letters}, charts: chart.Dress{Font: letters, Palette: organization.Palette()}}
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
