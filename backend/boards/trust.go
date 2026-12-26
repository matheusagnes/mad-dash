package boards

import (
	"context"
	"encoding/json/jsontext"
	"slices"

	"app/content"
	"app/engine/ordered"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// TryOn is Try with a model that the member sees.
func TryOn(ctx context.Context, may *permissions.Permissions, kind string, written jsontext.Value, dataset string) (*Card, error) {
	about, err := content.Find[models.Dataset](ctx, may, dataset)
	if err != nil {
		return nil, err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", about.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}
	spec, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}

	return Try(ctx, kind, spec, about, &source)
}

// Stands tells whether an administrator answers for each model that the card reads. Nobody does
// for a SELECT, for a table, or for the number of another card.
func (c *Card) Stands() bool {
	if c.Kind == widget.SQL || c.borrows() {
		return false
	}
	if c.Dataset == nil && !c.Spec.AsksQuestion() || c.Dataset != nil && !c.Dataset.Stands() {
		return false
	}

	return !slices.ContainsFunc(c.Feeds(), func(feed *Feed) bool {
		return feed.Dataset != nil && !feed.Dataset.Stands() // without one, it asks another that is here too
	})
}

func (c *Card) borrows() bool { return len(c.Spec.Display.Style.Borrowed()) > 0 }

func fromCard(line widget.GoalLine) bool { return line.Card != "" }

// ByItself takes out what is made with the number of another card, for who keeps what was drawn
// and only knows how to ask again for the access to this one.
func (c *Card) ByItself() {
	if !c.borrows() {
		return
	}
	spec := *c.Spec
	spec.Display.Style.Goals = slices.DeleteFunc(slices.Clone(spec.Display.Style.Goals), fromCard)
	if mix := spec.Display.Style.Mix; mix != nil {
		// Without the others there is no result, and the number of this card alone is not it.
		spec.Display.Style.Mix = &widget.Mix{Formula: "null", Label: mix.Label, Format: mix.Format}
	}
	c.Spec = &spec
}

// Names are of the models, the questions and the tables that the card reads.
func (c *Card) Names() []string {
	names := []string{}
	if c.Dataset != nil {
		names = append(names, c.Dataset.Name)
	}
	if c.feeds == nil {
		return names
	}
	for _, source := range c.Spec.Sources() {
		if name := c.feeds.of[source].Name; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}
