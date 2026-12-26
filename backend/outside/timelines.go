package outside

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/audit"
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
	customer := terms.For.Customer
	if customer == nil {
		if customer, err = customers.Of(ctx, timelines.Place(t)); err != nil {
			return nil, false, err
		}
	}
	what, numbers := shown{timeline: t}, terms.Numbers != nil && *terms.Numbers
	if terms.Numbers == nil {
		if now, err := what.link(ctx, terms.For); err != nil {
			return nil, false, err
		} else if now != nil {
			numbers = now.NumbersShown
		}
	}
	parts, err := offerTimeline(ctx, may, t, customer, numbers)
	if err != nil {
		return nil, false, err
	}
	theirs, err := customers.Whose(ctx, timelines.Place(t), parts)
	if err != nil {
		return nil, false, err
	}

	return what.publicize(ctx, theirs, terms)
}

// offerTimeline checks that the member may show a timeline outside, to a customer or to anybody, and
// returns what is in it.
func offerTimeline(ctx context.Context, may *permissions.Permissions, t *models.Timeline, customer *models.Customer, numbers bool) (customers.Parts, error) {
	events, err := eventsFor(ctx, t, customer, visitor(customer, numbers))
	if err != nil {
		return customers.Parts{}, err
	}
	parts, err := timelines.Parts(ctx, t, events...)
	if err != nil {
		return parts, err
	}
	if closed, err := customers.Closed(ctx, timelines.Place(t), parts); err != nil {
		return parts, err
	} else if closed {
		return parts, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"The timeline is of an archived customer, or has something of another one.", map[string]string{"reason": "customer"})
	}
	if !numbers {
		return parts, nil
	}

	return parts, mustKnow(ctx, may, events)
}

// TimelineTerms are what somebody asks a token of a timeline to allow.
type TimelineTerms struct {
	TTL      time.Duration    // none is the usual one
	Subject  *string          // who it is for, in the words of the site that embeds
	Numbers  bool             // whether the events show theirs
	ThemeID  *int64           // before the one of the organization
	Customer *models.Customer // who it is for
}

// IssueTimeline is Issue for a timeline.
func IssueTimeline(ctx context.Context, may *permissions.Permissions, t *models.Timeline, terms TimelineTerms) (*Token, error) {
	if t.Archived {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "An archived timeline opens nothing.", map[string]string{"reason": "archived"})
	}
	parts, err := offerTimeline(ctx, may, t, terms.Customer, terms.Numbers)
	if err != nil {
		return nil, err
	}
	place := timelines.Place(t)
	row := &models.EmbedToken{TimelineID: &t.ID, Subject: terms.Subject, Params: "{}", Allow: "[]", NumbersShown: terms.Numbers, ThemeID: terms.ThemeID}
	// Each customer has its own events, so the last token to compare with is of the same one.
	before := tenant.Query[models.EmbedToken](ctx).WhereEq("timeline_id", t.ID)
	if terms.Customer == nil {
		before = before.WhereNull("customer_id")
	} else {
		before = before.WhereEq("customer_id", terms.Customer.ID)
	}
	if err := agreed(waitsSince(ctx, before, func(agreed []int64) (bool, error) { return customers.Joined(ctx, place, parts, agreed) })); err != nil {
		return nil, err
	}
	if row.Customers.V, err = customers.Whose(ctx, place, parts); err != nil {
		return nil, err
	}
	row.Writes.V = []string{}

	return issue(ctx, row, claims{Subject: subject + t.ULID, Timeline: t.ULID, Params: jsontext.Value("{}"), Allow: []string{}, Numbers: terms.Numbers},
		terms.TTL, terms.Customer, audit.OfTimeline(t), audit.Details{"numbers": terms.Numbers})
}

// mustKnow refuses who does not see a number of the events, or how one of the goals ended.
func mustKnow(ctx context.Context, may *permissions.Permissions, events []models.TimelineEvent) error {
	ids := make([]int64, len(events))
	for i := range events {
		ids[i] = events[i].ID
	}
	told, err := timelines.Told(ctx, func() *model.Builder[models.TimelineEvent] {
		return tenant.Query[models.TimelineEvent](ctx).WhereIn("id", ids)
	}, timelines.Member(may))
	if err != nil {
		return err
	}
	theirs, err := told.Get(ctx)
	if err != nil {
		return err
	}
	if err := timelines.Reveal(ctx, theirs, timelines.Member(may)); err != nil {
		return err
	}
	if len(theirs) == len(events) && countNumbers(theirs) == countNumbers(events) {
		return nil
	}

	return api.Fail(http.StatusForbidden, api.AuthForbidden, "Some of the numbers came from something that you do not see.",
		map[string]string{"reason": "numbers"})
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
	_, standing, err := opened(ctx, t, link.CustomerID, link.Customers.V, link.NumbersShown)

	return standing, err
}

// opened are the events that a link shows, and whether it opens them.
func opened(ctx context.Context, t *models.Timeline, customerID *int64, agreed []int64, numbers bool) ([]models.TimelineEvent, Standing, error) {
	if stands, err := customers.Stands(ctx, customerID, timelines.Place(t)); err != nil || !stands {
		return nil, Standing{Closed: true}, err
	}
	customer, err := customerFor(ctx, customerID, timelines.Place(t))
	if err != nil {
		return nil, Standing{}, err
	}
	events, err := eventsFor(ctx, t, customer, visitor(customer, numbers))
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

// eventsFor leaves out the ones with a number of a customer that the link is not for, and the ones of
// goals that may does not know.
func eventsFor(ctx context.Context, t *models.Timeline, customer *models.Customer, may timelines.Reader) ([]models.TimelineEvent, error) {
	told, err := timelines.Told(ctx, func() *model.Builder[models.TimelineEvent] {
		return tenant.Query[models.TimelineEvent](ctx).WhereEq("timeline_id", t.ID).
			WhereGroup(func(q *model.Builder[models.TimelineEvent]) *model.Builder[models.TimelineEvent] {
				q = q.WhereNull("customer_id")
				if customer != nil {
					q = q.OrWhereEq("customer_id", customer.ID)
				}

				return q
			})
	}, may)
	if err != nil {
		return nil, err
	}

	return told.OrderByDesc("occurred_at").OrderByDesc("id").Limit(MostEvents).Get(ctx)
}

// visitor reads the numbers that may go to the customer, when the link shows any.
func visitor(customer *models.Customer, numbers bool) timelines.Reader {
	if !numbers {
		return timelines.Nobody
	}

	return func(ctx context.Context, card *boards.Card) (bool, error) {
		if card.Source == nil {
			return true, nil
		}
		// A visitor is nobody that a rule about rows could be about.
		if restricted, err := rowaccess.Restricted(ctx, card.Source); err != nil || restricted {
			return false, err
		}

		return true, card.MayGoTo(ctx, customer)
	}
}

// Events are the ones of the timeline of the visit, from the last one, with the numbers that a
// visitor may know.
func (v *Visit) Events(ctx context.Context) ([]models.TimelineEvent, error) {
	events, standing, err := opened(ctx, v.Timeline, v.CustomerID, v.agreed, v.Numbers)
	if err != nil {
		return nil, err
	}
	if standing.Closed && v.Channel == models.EmbedChannel {
		return nil, InvalidToken()
	}
	if standing.Closed {
		if standing.Waits && !v.told {
			if _, err := queue.Dispatch(ctx, TellClosed{LinkID: v.LinkID}); err != nil {
				return nil, err
			}
		}

		return nil, api.NotFound()
	}
	customer, err := v.Customer(ctx)
	if err != nil {
		return nil, err
	}

	return events, timelines.Reveal(ctx, events, visitor(customer, v.Numbers))
}
