package deliveries

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"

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
	// key changes with anything that decides what is sent, and to where.
	key string
}

// as works with the access of the owner.
func (p *permit) as(ctx context.Context) context.Context { return tenant.WithMembership(ctx, p.owner) }

// Owners tells which of the people may still have something sent for them: the active
// members who may edit.
func Owners(ctx context.Context, users []int64) (map[int64]*models.Membership, error) {
	if len(users) == 0 {
		return nil, nil
	}
	found, err := tenant.Query[models.Membership](ctx).WhereIn("user_id", users).WhereNull("deactivated_at").With("user").Get(ctx)
	if err != nil {
		return nil, err
	}
	owners := map[int64]*models.Membership{}
	for i := range found {
		if m := &found[i]; m.User != nil && m.User.DeactivatedAt == nil && m.Role.Includes(models.Editor) {
			m.Organization = tenant.Organization(ctx)
			owners[m.UserID] = m
		}
	}

	return owners, nil
}

// become works as the owner.
func become(ctx context.Context, user *int64, bound bool) (*permit, error) {
	if user == nil || !bound {
		return nil, errDenied
	}
	owners, err := Owners(ctx, []int64{*user})
	if err != nil {
		return nil, err
	}
	if owners[*user] == nil {
		return nil, errDenied
	}
	p := &permit{owner: owners[*user]}
	p.may, err = permissions.Of(p.as(ctx))

	return p, err
}

// AlertIsOf are the customers that an alert on a card has something of.
func AlertIsOf(ctx context.Context, w *models.Widget) ([]int64, error) {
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
	whose, err := customers.Whose(ctx, collection, parts)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(whose, func(id int64) bool { return !slices.Contains(agreed, id) }) {
		return errDenied
	}

	return nil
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
func (p *permit) sees(ctx context.Context, card *boards.Card) ([]any, error) {
	w := card.Widget
	if !p.may.SeeContent(place(w)) || !card.Sees(p.may) {
		return nil, errDenied
	}
	definition := ""
	if card.Dataset != nil {
		if !p.may.SeeContent(permissions.Place{Collection: card.Dataset.CollectionID, Source: &card.Dataset.DataSourceID}) {
			return nil, errDenied
		}
		definition = card.Dataset.Definition
	}
	if card.Source == nil {
		return []any{w.ULID}, nil
	}
	if !p.may.See(models.DataSourceSubject, card.Source.ID) {
		return nil, errDenied
	}
	connection, err := rowaccess.Fingerprint(card.Source)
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

// destinations are the channels of a delivery, and what identifies them in a permit.
func destinations(ctx context.Context, pivot, column string, id int64) ([]models.NotificationChannel, []any, error) {
	channels, err := tenant.Query[models.NotificationChannel](ctx).
		WhereIn("id", db.Table(pivot).WhereEq(column, id).Select("notification_channel_id")).
		OrderBy("id").Get(ctx)
	parts := []any{}
	for _, c := range channels {
		parts = append(parts, []any{c.ID, c.Type, c.Config, c.Enabled})
	}

	return channels, parts, err
}
