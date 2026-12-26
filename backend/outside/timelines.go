package outside

import (
	"context"
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/boards"
	"app/customers"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
	"app/timelines"
)

// MostEvents are the ones that a page shows, from the last one.
const MostEvents = 1000

// EnterTimeline is EnterWithLink for a link to a timeline.
func EnterTimeline(ctx context.Context, token, key string) (context.Context, error) {
	return enter(ctx, token, key, true)
}

// timelineOf is out of sight while what it is about is in the trash, or while it is archived.
func timelineOf(ctx context.Context, id int64) (*models.Timeline, error) {
	t, err := tenant.Query[models.Timeline](ctx).WhereEq("id", id).WhereEq("archived", false).With("dashboard").With("dataset").First(ctx)
	if err != nil {
		return nil, err
	}
	if t.DashboardID != nil && (t.Dashboard == nil || t.Dashboard.DeletedAt != nil) || t.DatasetID != nil && (t.Dataset == nil || t.Dataset.DeletedAt != nil) {
		return nil, api.NotFound()
	}

	return &t, nil
}

// TimelineLinks are the ones of a timeline, also when their last day is over.
func TimelineLinks(ctx context.Context, t *models.Timeline) ([]models.PublicLink, error) {
	return customers.Known(ctx, standing(tenant.Query[models.PublicLink](ctx))).WhereEq("timeline_id", t.ID).OrderBy("id").Get(ctx)
}

// PublicizeTimeline returns the link of a timeline, and whether it is new. Nobody shows others the
// numbers that they do not see.
func PublicizeTimeline(ctx context.Context, may *permissions.Permissions, t *models.Timeline, terms LinkTerms) (link *models.PublicLink, created bool, err error) {
	terms.Downloads = new(false)
	events, err := eventsFor(ctx, t, terms.For.id())
	if err != nil {
		return nil, false, err
	}
	parts, err := timelines.Parts(ctx, t, events...)
	if err != nil {
		return nil, false, err
	}
	if closed, err := customers.Closed(ctx, timelines.Place(t), parts); err != nil {
		return nil, false, err
	} else if closed {
		return nil, false, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"The timeline is of an archived customer, or has something of another one.", map[string]string{"reason": "customer"})
	}
	what := shown{timeline: t}
	shows := terms.Numbers
	if shows == nil {
		if now, err := what.link(ctx, terms.For); err != nil {
			return nil, false, err
		} else if now != nil {
			shows = &now.NumbersShown
		}
	}
	if shows != nil && *shows {
		had := countNumbers(events)
		if err := timelines.Reveal(ctx, events, timelines.Member(may)); err != nil {
			return nil, false, err
		}
		if countNumbers(events) < had {
			return nil, false, api.Fail(http.StatusForbidden, api.AuthForbidden, "Some of the numbers came from something that you do not see.",
				map[string]string{"reason": "numbers"})
		}
	}
	theirs, err := customers.Whose(ctx, timelines.Place(t), parts)
	if err != nil {
		return nil, false, err
	}

	return what.publicize(ctx, theirs, terms)
}

func countNumbers(events []models.TimelineEvent) int {
	count := 0
	for _, e := range events {
		if e.Number != nil {
			count++
		}
	}

	return count
}

// WithdrawTimeline makes the link of a timeline stop working for good.
func WithdrawTimeline(ctx context.Context, t *models.Timeline, to Audience) error {
	return shown{timeline: t}.withdraw(ctx, to)
}

// TimelineStands tells what a link to a timeline opens, to the members who may change it.
func TimelineStands(ctx context.Context, t *models.Timeline, link *models.PublicLink) (Standing, error) {
	if t.Archived {
		return Standing{Closed: true}, nil
	}
	_, standing, err := opened(ctx, t, link.CustomerID, link.Customers.V)

	return standing, err
}

// opened are the events that a link shows, and whether it opens them.
func opened(ctx context.Context, t *models.Timeline, customer *int64, agreed []int64) ([]models.TimelineEvent, Standing, error) {
	if stands, err := customers.Stands(ctx, customer, timelines.Place(t)); err != nil || !stands {
		return nil, Standing{Closed: true}, err
	}
	events, err := eventsFor(ctx, t, customer)
	if err != nil {
		return nil, Standing{}, err
	}
	parts, err := timelines.Parts(ctx, t, events...)
	if err != nil {
		return nil, Standing{}, err
	}
	if closed, err := customers.Closed(ctx, timelines.Place(t), parts); err != nil || closed {
		return nil, Standing{Closed: true}, err
	}
	waits, err := customers.Joined(ctx, timelines.Place(t), parts, agreed)

	return events, Standing{waits, waits}, err
}

// eventsFor leaves out the ones with a number of a customer that the link is not for.
func eventsFor(ctx context.Context, t *models.Timeline, customer *int64) ([]models.TimelineEvent, error) {
	if customer == nil {
		owner, err := customers.Of(ctx, timelines.Place(t))
		if err != nil {
			return nil, err
		}
		if owner != nil {
			customer = &owner.ID
		}
	}

	return tenant.Query[models.TimelineEvent](ctx).WhereEq("timeline_id", t.ID).
		WhereGroup(func(q *model.Builder[models.TimelineEvent]) *model.Builder[models.TimelineEvent] {
			q = q.WhereNull("customer_id")
			if customer != nil {
				q = q.OrWhereEq("customer_id", *customer)
			}

			return q
		}).OrderByDesc("occurred_at").OrderByDesc("id").Limit(MostEvents).Get(ctx)
}

// Events are the ones of the timeline of the visit, from the last one, with the numbers that a
// visitor may know.
func (v *Visit) Events(ctx context.Context) ([]models.TimelineEvent, error) {
	events, standing, err := opened(ctx, v.Timeline, v.CustomerID, v.agreed)
	if err != nil {
		return nil, err
	}
	if standing.Closed {
		if standing.Waits && !v.told {
			if _, err := queue.Dispatch(ctx, TellClosed{LinkID: v.LinkID}); err != nil {
				return nil, err
			}
		}

		return nil, api.NotFound()
	}
	if !v.Numbers {
		return events, timelines.Reveal(ctx, events, timelines.Nobody)
	}
	customer, err := v.Customer(ctx)
	if err != nil {
		return nil, err
	}

	return events, timelines.Reveal(ctx, events, func(ctx context.Context, card *boards.Card) (bool, error) {
		if card.Source == nil {
			return true, nil
		}
		// A visitor is nobody that a rule about rows could be about.
		if restricted, err := rowaccess.Restricted(ctx, card.Source); err != nil || restricted {
			return false, err
		}

		return true, card.MayGoTo(ctx, customer)
	})
}
