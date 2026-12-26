package seeders

import (
	"context"
	_ "embed"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/rollup"
	"app/models"
	"app/outside"
	"app/tenant"
)

//go:embed enterprise.mad-dash.json
var enterpriseContent []byte

// enterprise is the product at the size of a company: five tables, four years, and the
// dashboards of the images in the documentation.
func enterprise(ctx context.Context) error {
	ctx, err := enter(ctx)
	if err != nil {
		return err
	}
	published, err := install(ctx, enterpriseContent, database{"acme", acme})
	if err != nil || len(published) == 0 {
		return err
	}
	if err := speakEnglish(ctx); err != nil {
		return err
	}
	board := published[0]
	if err := explain(ctx, board, "Revenue milestones", "What explains the curves: prices, product and market.", []event{
		{22, 1, "Enterprise plan launch", "Single sign-on, an audit log and a contract about support."},
		{14, 7, "Annual price increase", "5% when a contract is renewed, for the same product."},
		{7, 13, "Availability incident", "Part of the product was down for 4h20."},
		{3, 1, "Customer success split by segment", "People of their own for Enterprise and Mid-Market."},
	}); err != nil {
		return err
	}
	if err := precompute(ctx, "Recurring revenue", "ARR by segment, region and month", rollup.Definition{
		Dimensions: []string{"segment", "region"}, Time: &rollup.Time{Field: "month_date", Grain: "month"},
		Metrics: []string{"arr", "mrr", "subscriptions"},
	}); err != nil {
		return err
	}
	if err := recommend(ctx, board, "ARR checked against the books of the month."); err != nil {
		return err
	}
	document, err := outside.Published(ctx, board)
	if err != nil {
		return err
	}
	_, _, err = outside.Publicize(ctx, document, outside.LinkTerms{Downloads: new(true)})

	return err
}

// speakEnglish makes the studio and the public pages speak the language of the dashboards.
func speakEnglish(ctx context.Context) error {
	organization := tenant.Organization(ctx)
	if err := organization.Speak(new("en")); err != nil {
		return err
	}
	if err := model.Save(ctx, organization); err != nil {
		return err
	}
	_, err := model.Query[models.User]().WhereEq("id", tenant.UserID(ctx)).Update(ctx, db.Values{"locale": "en"})

	return err
}
