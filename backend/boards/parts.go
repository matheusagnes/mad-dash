package boards

import (
	"context"
	"maps"
	"slices"
	"strings"

	"app/customers"
	"app/models"
	"app/tenant"
)

// Parts are what the dashboard is made of, for whoever asks whose each one is.
func (d *Document) Parts(ctx context.Context) (customers.Parts, error) {
	var parts customers.Parts
	if d.IsDraft() {
		var err error
		if parts, err = PartsOf(ctx, d.Layout.Widgets()...); err != nil {
			return parts, err
		}
	} else {
		parts.Cards, parts.Models = d.Layout.Widgets(), slices.Collect(maps.Keys(d.version.Datasets))
		parts.Sources, _ = d.Sources()
		for key := range d.version.Feeds {
			if ulid, isCard := strings.CutPrefix(key, "widget:"); isCard {
				parts.Cards = append(parts.Cards, ulid)
			}
		}
	}
	for i := range d.Filters {
		if from := d.Filters[i].Source; from != nil {
			parts.Models = append(parts.Models, from.Dataset)
		}
	}

	return parts, nil
}

// PartsOf are the ones of some cards as they are now, with everything that their questions read.
func PartsOf(ctx context.Context, cards ...string) (customers.Parts, error) {
	var parts customers.Parts
	var own []int64 // the models of the cards
	for waiting := cards; len(waiting) > 0; {
		found, err := tenant.WithTrash[models.Widget](ctx).WhereIn("ulid", waiting).Get(ctx)
		if err != nil {
			return parts, err
		}
		parts.Cards, waiting = append(parts.Cards, waiting...), nil
		for i := range found {
			if found[i].DatasetID != nil {
				own = append(own, *found[i].DatasetID)
			}
			spec, err := specOf(found[i].Kind, found[i].Spec)
			if err != nil {
				continue // nobody can draw it
			}
			others := []string{}
			for _, line := range spec.Display.Style.Goals {
				others = append(others, line.Card)
			}
			for _, source := range spec.Sources() {
				others = append(others, source.Widget)
				if source.Model != "" {
					parts.Models = append(parts.Models, source.Model)
				}
			}
			for _, ulid := range others {
				if ulid != "" && !slices.Contains(parts.Cards, ulid) && !slices.Contains(waiting, ulid) {
					waiting = append(waiting, ulid)
				}
			}
		}
	}
	if len(own) == 0 {
		return parts, nil
	}
	ulids, err := tenant.WithTrash[models.Dataset](ctx).WhereIn("id", own).Pluck[string](ctx, "ulid")
	parts.Models = append(parts.Models, ulids...)

	return parts, err
}
