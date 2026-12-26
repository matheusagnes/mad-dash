package timelines

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/customers"
	"app/engine/failure"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Place is the collection of what the timeline is about, which says whose it is. It needs the
// dashboard and the model loaded.
func Place(t *models.Timeline) *int64 {
	switch {
	case t.Dashboard != nil:
		return t.Dashboard.CollectionID
	case t.Dataset != nil:
		return t.Dataset.CollectionID
	}

	return nil
}

// Parts are the model that the timeline is about, and what the numbers of some of its events came
// from, for whoever asks whose each one is.
func Parts(ctx context.Context, t *models.Timeline, events ...models.TimelineEvent) (customers.Parts, error) {
	var cards, goals []int64
	for _, e := range events {
		if e.WidgetID != nil {
			cards = append(cards, *e.WidgetID)
		}
		if e.GoalID != nil {
			goals = append(goals, *e.GoalID)
		}
	}
	ulids, err := tenant.WithTrash[models.Widget](ctx).WhereIn("id", cards).Pluck[string](ctx, "ulid")
	if err != nil {
		return customers.Parts{}, err
	}
	parts, err := boards.PartsOf(ctx, ulids...)
	if err != nil {
		return parts, err
	}
	datasets, err := tenant.WithTrash[models.Dataset](ctx).
		WhereIn("id", tenant.WithTrash[models.Goal](ctx).WhereIn("id", goals).Select("dataset_id")).Pluck[string](ctx, "ulid")
	parts.Models = append(parts.Models, datasets...)
	if t.Dataset != nil {
		parts.Models = append(parts.Models, t.Dataset.ULID)
	}

	return parts, err
}

// Whose is the customer that a number in the timeline is of, or nil. It refuses one that has
// something of another customer than the timeline.
func Whose(ctx context.Context, t *models.Timeline, number []int64) (*int64, error) {
	parts, err := Parts(ctx, t)
	if err != nil {
		return nil, err
	}
	theirs, err := customers.Whose(ctx, Place(t), parts)
	if err != nil {
		return nil, err
	}
	all := slices.Concat(theirs, number)
	slices.Sort(all)
	if len(slices.Compact(all)) > 1 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The number is of another customer than the timeline.",
			map[string]string{"reason": "customer"})
	}
	if len(number) == 0 {
		return nil, nil
	}

	return &number[0], nil
}

// Reader tells whether somebody may know a number of a card.
type Reader func(context.Context, *boards.Card) (bool, error)

// Member reads the numbers of the cards that they see, if they read all of the rows: the number
// is of all of them.
func Member(may *permissions.Permissions) Reader {
	return func(ctx context.Context, card *boards.Card) (bool, error) {
		if !card.Seen(may) || card.DatasetID() != nil && !may.SeeContent(boards.PlaceOf(card.Dataset)) {
			return false, nil
		}
		if card.Source == nil {
			return true, nil
		}
		restricted, err := rowaccess.Restricted(ctx, card.Source)

		return !restricted, err
	}
}

// Nobody reads no number.
func Nobody(context.Context, *boards.Card) (bool, error) { return false, nil }

// Told leaves out the events that goals wrote for who may not know how those ended, because the title
// says it. It asks for the query twice, so that has to have no order yet.
func Told(ctx context.Context, events func() *model.Builder[models.TimelineEvent], may Reader) (*model.Builder[models.TimelineEvent], error) {
	goals, err := events().WhereNotNull("goal_id").Distinct().Pluck[int64](ctx, "goal_id")
	if err != nil {
		return nil, err
	}
	var known []int64
	for _, id := range goals {
		if knows, err := mayKnow(ctx, id, goalOf, may); err != nil {
			return nil, err
		} else if knows {
			known = append(known, id)
		}
	}

	return events().WhereGroup(func(q *model.Builder[models.TimelineEvent]) *model.Builder[models.TimelineEvent] {
		q = q.WhereNull("goal_id")
		if known != nil {
			q = q.OrWhereGroup(func(q *model.Builder[models.TimelineEvent]) *model.Builder[models.TimelineEvent] {
				return q.WhereIn("goal_id", known)
			})
		}

		return q
	}), nil
}

// Reveal leaves in the events only the numbers that the reader may know. One whose card or goal
// is not there any more is of nobody, because nothing says who could see it.
func Reveal(ctx context.Context, events []models.TimelineEvent, may Reader) error {
	cards, goals := map[int64]bool{}, map[int64]bool{}
	for i := range events {
		e := &events[i]
		if e.Number == nil {
			continue
		}
		known, id, find := cards, e.WidgetID, cardOf
		if e.GoalID != nil {
			known, id, find = goals, e.GoalID, goalOf
		}
		if id == nil {
			e.Number = nil

			continue
		}
		if _, asked := known[*id]; !asked {
			var err error
			if known[*id], err = mayKnow(ctx, *id, find, may); err != nil {
				return err
			}
		}
		if !known[*id] {
			e.Number = nil
		}
	}

	return nil
}

func mayKnow(ctx context.Context, id int64, find func(context.Context, int64) (*boards.Card, error), may Reader) (bool, error) {
	card, err := find(ctx, id)
	var known bool
	if err == nil {
		known, err = may(ctx, card)
	}
	if refused(err) {
		return false, nil
	}

	return known, err
}

func cardOf(ctx context.Context, id int64) (*boards.Card, error) {
	w, err := tenant.Query[models.Widget](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}

	return boards.Live(ctx, &w)
}

func goalOf(ctx context.Context, id int64) (*boards.Card, error) {
	goal, err := tenant.Query[models.Goal](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}
	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", goal.DatasetID).First(ctx)
	if err != nil {
		return nil, err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if err != nil {
		return nil, err
	}
	goal.Dataset = &dataset

	return boards.GoalCard(ctx, &goal, &source)
}

func refused(err error) bool {
	if _, isRefusal := errors.AsType[*api.Error](err); isRefusal {
		return true
	}
	_, isBroken := errors.AsType[*failure.Error](err)

	return isBroken || db.IsNotFound(err)
}
