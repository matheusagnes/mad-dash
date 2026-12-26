package boards

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"

	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/kit"
	"app/engine/ordered"
	"app/models"
	"app/tenant"
)

// Drawable leaves out the cards that cannot be saved over the model. Whoever wrote the
// model did not know that somebody would plan a dashboard over it.
func Drawable(ctx context.Context, cards []kit.Card, dataset *models.Dataset, source *models.DataSource) ([]kit.Card, error) {
	var kept []kit.Card
	for _, card := range cards {
		_, err := FromCard(ctx, card, dataset, source)
		if _, refused := errors.AsType[*failure.Error](err); refused {
			slog.WarnContext(ctx, "A planned card was left out.", "card", card.Spec.Display.Type, "error", err)
			continue
		}
		if err != nil {
			return nil, err
		}
		kept = append(kept, card)
	}

	return kept, nil
}

// Build stores a dashboard with the cards that somebody planned, and returns the ULIDs of
// their widgets. It belongs in a transaction.
func Build(ctx context.Context, board *models.Dashboard, cards []kit.Card, dataset *models.Dataset, source *models.DataSource) ([]string, error) {
	ulids := make([]string, len(cards))
	for i, card := range cards {
		w, err := FromCard(ctx, card, dataset, source)
		if err != nil {
			return nil, err
		}
		w.CreatedBy = tenant.Author(ctx)
		if err := tenant.Create(ctx, w); err != nil {
			return nil, err
		}
		ulids[i] = w.ULID
	}

	return ulids, CreateWith(ctx, board, cards, ulids)
}

// CreateWith stores a dashboard with the widgets that were made of the cards.
func CreateWith(ctx context.Context, board *models.Dashboard, cards []kit.Card, ulids []string) error {
	layout := &dashboard.Layout{Tabs: []dashboard.Tab{}, Items: make([]dashboard.Item, len(cards))}
	for i, at := range kit.Layout(cards) {
		layout.Items[i] = dashboard.Item{Card: &dashboard.Card{Widget: ulids[i]}, X: at.X, Y: at.Y, W: at.W, H: at.H}
	}
	if err := Arrange(board, layout, []dashboard.Filter{}); err != nil {
		return err
	}

	return Create(ctx, board)
}

// FromCard is the widget of a card, which nobody stored yet.
func FromCard(ctx context.Context, card kit.Card, dataset *models.Dataset, source *models.DataSource) (*models.Widget, error) {
	const longestName = 120

	written, err := json.Marshal(card.Spec)
	if err != nil {
		return nil, err
	}
	spec, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	name := []rune(card.Name)
	w := &models.Widget{Name: string(name[:min(len(name), longestName)])}
	if card.Spec.SQL != "" {
		dataset = nil
	}

	return w, Define(ctx, w, string(card.Spec.Kind), spec, dataset, source)
}
