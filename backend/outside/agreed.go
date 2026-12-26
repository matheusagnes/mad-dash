package outside

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/boards"
	"app/customers"
	"app/deliveries"
	"app/models"
	"app/notify"
	"app/tenant"
)

// joined tells whether something became of another customer after somebody opened the dashboard to
// visitors. Whoever opened it did not know, so it stays closed until a person opens it again.
func joined(ctx context.Context, document *boards.Document, agreed []int64) (bool, error) {
	parts, err := document.Parts(ctx)
	if err != nil {
		return false, err
	}

	return customers.Joined(ctx, document.Dashboard.CollectionID, parts, agreed)
}

func refused(err error) bool {
	_, isRefusal := errors.AsType[*api.Error](err)

	return isRefusal
}

func whose(ctx context.Context, document *boards.Document) ([]int64, error) {
	parts, err := document.Parts(ctx)
	if err != nil {
		return nil, err
	}

	return customers.Whose(ctx, document.Dashboard.CollectionID, parts)
}

// Standing is what a link opens now.
type Standing struct {
	// Closed: nothing.
	Closed bool
	// Waits: only because it has something of another customer, and somebody may confirm it.
	Waits bool
}

// Stands tells what a link opens, to the members who may change it.
func Stands(ctx context.Context, board *models.Dashboard, link *models.PublicLink) (Standing, error) {
	// A link of a customer stays closed when the dashboard goes to another: a new one is made for that.
	if stands, err := customers.Stands(ctx, link.CustomerID, board.CollectionID); err != nil || !stands {
		return Standing{Closed: true}, err
	}
	document, err := open(ctx, board, board.PublishedVersionID, text(link.WidgetULID))
	if refused(err) {
		return Standing{Closed: true}, nil
	}
	if err != nil {
		return Standing{}, err
	}
	if isClosed, err := closed(ctx, document); err != nil || isClosed {
		return Standing{Closed: true}, err
	}
	if err := mayLeave(ctx, document); err != nil {
		if refused(err) {
			err = nil
		}

		return Standing{Closed: true}, err
	}
	waits, err := joined(ctx, document, link.Customers.V)

	return Standing{waits, waits}, err
}

// agree refuses a token for a key of the API when the dashboard has something of a customer that it
// did not have in the last token: only a person says that visitors may see that.
func agree(ctx context.Context, document *boards.Document) error {
	return agreed(keyWaits(ctx, document))
}

func agreed(waits bool, err error) error {
	if err != nil || !waits {
		return err
	}

	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
		"It has something of a customer that it did not have before. A person has to make a token of it in the studio first.",
		map[string]string{"reason": "new_customer"})
}

// keyWaits tells whether that is the case of whoever asks, and has a person told of it.
func keyWaits(ctx context.Context, document *boards.Document) (bool, error) {
	return waitsSince(ctx, tenant.Query[models.EmbedToken](ctx).WhereEq("dashboard_id", document.Dashboard.ID),
		func(agreed []int64) (bool, error) { return joined(ctx, document, agreed) })
}

// waitsSince is keyWaits for the last of the tokens of one thing.
func waitsSince(ctx context.Context, tokens *model.Builder[models.EmbedToken], waits func(agreed []int64) (bool, error)) (bool, error) {
	member, err := tenant.Query[models.Membership](ctx).WhereEq("user_id", tenant.UserID(ctx)).With("user").First(ctx)
	if err != nil || !member.User.Service {
		return false, err
	}
	last, err := tokens.OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	isWaiting, err := waits(last.Customers.V)
	if err != nil || !isWaiting || last.StoppedAt != nil {
		return isWaiting, err
	}
	_, err = queue.Dispatch(ctx, TellClosed{TokenID: last.ID})

	return true, err
}

// TellClosed writes once to whoever opened a dashboard to visitors that it is closed.
type TellClosed struct{ LinkID, TokenID int64 }

func (TellClosed) JobName() string { return "outside.closed" }
func (j TellClosed) UniqueID() string {
	return strconv.FormatInt(j.LinkID, 10) + "-" + strconv.FormatInt(j.TokenID, 10)
}

func (j TellClosed) Handle(ctx context.Context) error {
	if j.LinkID != 0 {
		link, err := tenant.Unscoped[models.PublicLink](
			"a job only knows the id, and works in the organization of the row").WhereEq("id", j.LinkID).WhereNull("revoked_at").First(ctx)
		if err != nil {
			return missing(err)
		}

		if link.TimelineID != nil {
			return tellClosedTimeline[models.PublicLink](ctx, link.ID, link.OrganizationID, *link.TimelineID, link.CreatedBy)
		}

		return tellClosed[models.PublicLink](ctx, link.ID, link.OrganizationID, *link.DashboardID, link.CreatedBy)
	}
	token, err := tenant.Unscoped[models.EmbedToken](
		"a job only knows the id, and works in the organization of the row").WhereEq("id", j.TokenID).First(ctx)
	if err != nil {
		return missing(err)
	}

	if token.TimelineID != nil {
		return tellClosedTimeline[models.EmbedToken](ctx, token.ID, token.OrganizationID, *token.TimelineID, token.IssuedBy)
	}

	return tellClosed[models.EmbedToken](ctx, token.ID, token.OrganizationID, *token.DashboardID, token.IssuedBy)
}

func tellClosed[M any](ctx context.Context, id, organizationID, dashboardID int64, saved *int64) error {
	organization, board, err := find(ctx, organizationID, "id", dashboardID, "id")
	if err != nil {
		return missing(err)
	}

	return tellOnce[M](tenant.WithOrganization(ctx, organization), id, saved, board.Name, "/dashboards/"+board.ULID)
}

func tellClosedTimeline[M any](ctx context.Context, id, organizationID, timelineID int64, saved *int64) error {
	organization, err := home(ctx, "id", organizationID)
	if err != nil {
		return missing(err)
	}
	ctx = tenant.WithOrganization(ctx, organization)
	t, err := timelineOf(ctx, timelineID)
	if err != nil {
		return missing(err)
	}

	return tellOnce[M](ctx, id, saved, t.Name, "/timelines")
}

func tellOnce[M any](ctx context.Context, id int64, saved *int64, name, path string) error {
	first, err := tenant.Query[M](ctx).WhereEq("id", id).WhereNull("stopped_at").Update(ctx, db.Values{"stopped_at": date.Now(ctx)})
	if err != nil || first == 0 {
		return err
	}

	return deliveries.TellStopped(ctx, notify.LinkClosed, saved, name, path)
}

func missing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}
