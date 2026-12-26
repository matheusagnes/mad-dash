package deliveries

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"go.laravel.com/db"

	"app/api"
	"app/boards"
	"app/customers"
	"app/engine/failure"
	"app/engine/ordered"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// errDenied stops a delivery whose owner may no longer see all that is in it.
var errDenied = errors.New("whoever saved it does not have the access it needs")

func isDenied(err error) bool {
	if errors.Is(err, errDenied) {
		return true
	}
	if refused, ok := errors.AsType[*api.Error](err); ok {
		return refused.Code == api.AuthForbidden || refused.Code == api.LakeOtherCustomer
	}
	refused, ok := errors.AsType[*failure.Error](err)

	return ok && refused.Code == api.AuthForbidden
}

// permit is what the owner of a delivery may see at one moment.
type permit struct {
	owner *models.Membership
	may   *permissions.Permissions
	// customer is whose databases are read, or nil.
	customer *models.Customer
	// personal is for who only reads: what a screen shows them is what they are sent.
	personal bool
	// shown is where the card of an alert is read, or nil for one that is read by itself.
	shown *boards.Document
	// key changes with anything that decides what is sent, and to where.
	key string
}

// as works with the access of the owner.
func (p *permit) as(ctx context.Context) context.Context {
	ctx = tenant.WithMembership(ctx, p.owner)
	if p.customer != nil {
		ctx = tenant.WithDatabaseOf(ctx, p.customer.ID)
		if p.owner.External {
			ctx = tenant.WithCustomer(ctx, p.customer.ID)
		}
	}

	return ctx
}

// audience is who receives the delivery. The address of a person is read each time, for it may
// change, and nothing else that was stored counts.
func (p *permit) audience(ctx context.Context, recipients []string, groups []int64) (audience, error) {
	if p.personal {
		return audience{whole: []string{p.owner.User.Email}}, nil
	}

	return audienceOf(ctx, recipients, groups)
}

// look is the customer whose logo and color the message has.
func (p *permit) look(ctx context.Context, place *int64) (*models.Customer, error) {
	if p.customer != nil {
		return p.customer, nil
	}

	return customers.Of(ctx, place)
}

// attend is for a delivery to a customer, which the owner has to work for still. The place is
// the collection of what is sent.
func (p *permit) attend(ctx context.Context, customer, place *int64) error {
	if customer == nil {
		return nil
	}
	stands, err := customers.Stands(ctx, customer, place)
	if err != nil {
		return err
	}
	found, err := customers.Visible(p.as(ctx)).WhereEq("id", *customer).First(ctx)
	if db.IsNotFound(err) || err == nil && !stands {
		return errDenied
	}
	p.customer = &found

	return err
}

// Owners tells which of the people may still have something sent for them: the active
// members who may edit.
func Owners(ctx context.Context, users []int64) (map[int64]*models.Membership, error) {
	return active(ctx, users, models.Editor)
}

func active(ctx context.Context, users []int64, minimum models.Role) (map[int64]*models.Membership, error) {
	if len(users) == 0 {
		return nil, nil
	}
	found, err := tenant.Query[models.Membership](ctx).WhereIn("user_id", users).WhereNull("deactivated_at").With("user").Get(ctx)
	if err != nil {
		return nil, err
	}
	owners := map[int64]*models.Membership{}
	for i := range found {
		if m := &found[i]; m.User != nil && m.User.DeactivatedAt == nil && m.Role.Includes(minimum) {
			m.Organization = tenant.Organization(ctx)
			owners[m.UserID] = m
		}
	}

	return owners, nil
}

// become works as the owner.
func become(ctx context.Context, user *int64, bound, personal bool) (*permit, error) {
	if user == nil || !bound {
		return nil, errDenied
	}
	minimum := models.Editor
	if personal {
		minimum = models.Viewer
	}
	owners, err := active(ctx, []int64{*user}, minimum)
	if err != nil {
		return nil, err
	}
	if owners[*user] == nil {
		return nil, errDenied
	}
	p := &permit{owner: owners[*user], personal: personal}
	p.may, err = permissions.Of(p.as(ctx))

	return p, err
}

// CardIsOf are the customers that what is sent of a card has something of.
func CardIsOf(ctx context.Context, w *models.Widget) ([]int64, error) {
	parts, err := boards.PartsOf(ctx, w.ULID)
	if err != nil {
		return nil, err
	}

	return customers.Whose(ctx, w.CollectionID, parts)
}

// SubscriptionIsOf are the customers that a dashboard has something of, as it is sent.
func SubscriptionIsOf(ctx context.Context, board *models.Dashboard) ([]int64, error) {
	document, err := boards.Draft(board)
	if board.PublishedVersionID != nil {
		var version models.DashboardVersion
		if version, err = boards.Versions(board).WhereEq("id", *board.PublishedVersionID).First(ctx); err == nil {
			document, err = boards.At(board, &version)
		}
	}
	if err != nil {
		return nil, err
	}
	parts, err := document.Parts(ctx)
	if err != nil {
		return nil, err
	}

	return customers.Whose(ctx, board.CollectionID, parts)
}

// stillOf refuses what has something of a customer that it did not have when somebody last chose
// who receives it: they never agreed to send that.
func stillOf(ctx context.Context, collection *int64, parts customers.Parts, agreed []int64) error {
	joined, err := customers.Joined(ctx, collection, parts, agreed)
	if err == nil && joined {
		err = errDenied
	}

	return err
}

// seal closes the permit over what it was given for.
func (p *permit) seal(parts ...any) error {
	text, err := ordered.Canonical(append([]any{p.owner.UserID}, parts...))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(text)
	p.key = hex.EncodeToString(sum[:])

	return nil
}

// sees refuses a card that the owner may not see, and gives what decides its numbers.
func (p *permit) sees(ctx context.Context, board *models.Dashboard, card *boards.Card) ([]any, error) {
	w := card.Widget
	if p.personal {
		if !card.Seen(p.may) {
			return nil, errDenied
		}
	} else if !p.may.SeeContent(place(w)) || !card.Sees(p.may) {
		return nil, errDenied
	}
	definition := ""
	if card.Dataset != nil {
		if !p.personal && !p.may.SeeContent(permissions.Place{Collection: card.Dataset.CollectionID, Source: &card.Dataset.DataSourceID}) {
			return nil, errDenied
		}
		definition = card.Dataset.Definition
	}
	if card.Source == nil {
		return []any{w.ULID}, nil
	}
	if !p.personal && !p.may.See(models.DataSourceSubject, card.Source.ID) {
		return nil, errDenied
	}
	from, err := card.Reads(p.as(ctx), board)
	if err != nil {
		return nil, err
	}
	connection, err := rowaccess.Fingerprint(from)
	if err != nil {
		return nil, err
	}
	rows := ""
	if card.Typed() {
		if err := rowaccess.MustReadAll(p.as(ctx), card.Source); err != nil {
			return nil, err
		}
	} else {
		scope, err := rowaccess.Scope(p.as(ctx), card.Source)
		if err != nil {
			return nil, err
		}
		if rows, err = scope.Key(); err != nil {
			return nil, err
		}
	}

	return append([]any{w.ULID, string(card.Kind), w.Spec, definition, connection, rows}, card.Written()...), nil
}

func place(w *models.Widget) permissions.Place {
	return permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}
}

// destinations are the channels and the groups of a delivery, and what identifies them in a
// permit. Who is in a group may change without anybody saving the delivery again.
func destinations(ctx context.Context, to, in Used, id int64) ([]models.NotificationChannel, []int64, []any, error) {
	channels, err := tenant.Query[models.NotificationChannel](ctx).
		WhereIn("id", db.Table(to.Table).WhereEq(to.Owner, id).Select(to.What)).
		OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := db.Table(in.Table).WhereEq(in.Owner, id).OrderBy(in.What).Pluck[int64](ctx, in.What)
	parts := []any{groups}
	for _, c := range channels {
		parts = append(parts, []any{c.ID, c.Type, c.Config, c.Enabled})
	}

	return channels, groups, parts, err
}
