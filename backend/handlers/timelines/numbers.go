package timelines

import (
	"cmp"
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/boards"
	"app/customers"
	"app/engine/insight"
	enginemodel "app/engine/model"
	"app/handlers/exports"
	"app/input"
	"app/models"
	"app/permissions"
	"app/prints"
	"app/rowaccess"
	"app/tenant"
	"app/timelines"
)

// Number is the one of an event, for who may know it.
type Number struct {
	Label   string              `json:"label"`
	Value   float64             `json:"value"`
	Format  *enginemodel.Format `json:"format"`
	Filters []string            `json:"filters"`
	Target  *float64            `json:"target"`
	State   *string             `json:"state"`
}

// NumberOf describes the one that Reveal left in an event.
func NumberOf(e *models.TimelineEvent) *Number {
	if e.Number == nil {
		return nil
	}
	shown := Number{
		Label: e.Number.V.Label, Value: e.Number.V.Value, Format: e.Number.V.Format,
		Filters: append([]string{}, e.Number.V.Filters...), Target: e.Number.V.Target,
	}
	if e.Number.V.State != "" {
		shown.State = &e.Number.V.State
	}

	return &shown
}

// numberFields are the card whose number goes with an event, and how it is being read.
func numberFields() []input.Field {
	return []input.Field{
		input.F("widget", "sometimes|nullable|string|size:26"),
		input.F("dashboard", "sometimes|nullable|string|size:26"),
		input.F("metric", "sometimes|nullable|string|max:255"),
		input.F("point", "sometimes|nullable|string|max:64"),
		input.F("params", "sometimes|nullable"),
		input.F("filters", "sometimes|nullable"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
	}
}

// take reads the number that a card shows now to the member, and leaves it in the event. Nobody
// writes one by hand: it would not be the one of the card.
func take(r *web.Request, may *permissions.Permissions, data input.Data, e *models.TimelineEvent) error {
	e.Number, e.WidgetID, e.GoalID, e.CustomerID = nil, nil, nil, nil
	if data.String("widget") == "" {
		return nil
	}
	if err := access.MustRead(r); err != nil {
		return err
	}
	request := &boards.Request{Origin: "render"}
	request.Access.Studio = true
	card, err := boards.Find(r, may, request, data.String("widget"), data.String("dashboard"), false)
	if err != nil {
		return err
	}
	if err := request.Read(data); err != nil {
		return err
	}
	var place *int64
	if request.Dashboard != nil {
		place = request.Dashboard.CollectionID
	}
	customer, err := customers.Reader(r, data.String(customers.Field), cmp.Or(place, card.Widget.CollectionID))
	if err != nil {
		return err
	}
	ctx := r.Context()
	if customer != nil {
		ctx = tenant.WithDatabaseOf(ctx, customer.ID)
	}
	// The number is for others to read too, so it cannot be of the rows of one person.
	if card.Source != nil {
		if err := rowaccess.MustReadAll(ctx, card.Source); err != nil {
			return err
		}
	}
	if e.CustomerID, err = customerOf(ctx, e.Timeline, card, customer); err != nil {
		return err
	}
	drawing, err := card.Draw(ctx, request)
	if err != nil {
		return err
	}
	picked, err := insight.Pick(drawing.Answer(), data.String("metric"), data.String("point"))
	if err != nil {
		return err
	}
	effect, err := card.Effect(ctx, request)
	if err != nil {
		return err
	}
	e.WidgetID = &card.Widget.ID
	e.Number = &db.JSON[models.EventNumber]{V: models.EventNumber{
		Label: label(card.Name, picked.Name), Value: picked.Value, Format: picked.Format,
		Filters: prints.Filters(ctx, effect, *exports.Reader(r, input.Data{})),
	}}

	return nil
}

// customerOf is whose the number of a card is: of the customer that it was read for, or that the
// card is of.
func customerOf(ctx context.Context, t *models.Timeline, card *boards.Card, reader *models.Customer) (*int64, error) {
	parts, err := boards.PartsOf(ctx, card.Widget.ULID)
	if err != nil {
		return nil, err
	}
	whose, err := customers.Whose(ctx, card.Widget.CollectionID, parts)
	if err != nil {
		return nil, err
	}
	if reader != nil {
		whose = append(whose, reader.ID)
	}

	return timelines.Whose(ctx, t, whose)
}

// mustKnow refuses who does not see the number of an event.
func mustKnow(ctx context.Context, may *permissions.Permissions, e *models.TimelineEvent) error {
	seen := []models.TimelineEvent{*e}
	if err := timelines.Reveal(ctx, seen, timelines.Member(may)); err != nil {
		return err
	}
	if e.Number != nil && seen[0].Number == nil {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "The number came from something that you do not see.", map[string]string{"reason": "numbers"})
	}

	return nil
}

func label(card, metric string) string {
	if metric == "" || metric == card {
		return card
	}

	return card + ": " + metric
}

var errNumber = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The number of an event cannot be changed. Send `widget` as null to take it out.",
	map[string][]string{"widget": {"prohibited"}})
