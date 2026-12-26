// Package governance is how people find what matters: the stars of each one, what the
// organization pins, what each one used last, and the badge of content that can be trusted.
package governance

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

const (
	starsShown   = 12
	pinsShown    = 12 // and as many as a page can have
	recentsShown = 8

	recentlyMeans = 30 * 24 * time.Hour
)

// Home is what the first page of the studio shows.
func Home(r *web.Request) *web.Response {
	data, may, err := read(r, pageOf("collection"))
	if err != nil {
		return web.Fail(err)
	}
	page, err := scope(r, may, data.String("collection"))
	if err != nil {
		return web.Fail(err)
	}
	pinned, err := pins(r, may, page)
	if err != nil {
		return web.Fail(err)
	}
	favorites, err := stars(r, may, "", starsShown)
	if err != nil {
		return web.Fail(err)
	}
	recents, err := recents(r, may, recentsShown)
	if err != nil {
		return web.Fail(err)
	}

	first, err := first(r, may)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Pinned    []content.Card `json:"pinned"`
		Favorites []content.Card `json:"favorites"`
		Recents   []content.Card `json:"recents"`
		// Dashboard is the one that an administrator chose to begin with, for who may open it.
		Dashboard *string `json:"dashboard,omitzero"`
	}{pinned, favorites, recents, first})
}

func first(ctx context.Context, may *permissions.Permissions) (*string, error) {
	ulid := tenant.Organization(ctx).HomePage()
	if ulid == "" {
		return nil, nil
	}
	board, err := content.Find[models.Dashboard](ctx, may, ulid)
	if db.IsNotFound(err) || err == nil && board.PublishedVersionID == nil && !tenant.Role(ctx).Includes(models.Editor) {
		return nil, nil
	}

	return &ulid, err
}

func IndexFavorites(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("type", "sometimes|string", input.In(names(models.Kinds)...)),
		input.F("limit", "sometimes|integer|between:1,50"),
	)
	if err != nil {
		return web.Fail(err)
	}

	return cards(stars(r, may, models.Kind(data.String("type")), limit(data, starsShown)))
}

func IndexRecents(r *web.Request) *web.Response {
	data, may, err := read(r, input.F("limit", "sometimes|integer|between:1,16"))
	if err != nil {
		return web.Fail(err)
	}

	return cards(recents(r, may, limit(data, recentsShown)))
}

func IndexPins(r *web.Request) *web.Response {
	data, may, err := read(r, pageOf("collection"))
	if err != nil {
		return web.Fail(err)
	}
	page, err := scope(r, may, data.String("collection"))
	if err != nil {
		return web.Fail(err)
	}

	return cards(pins(r, may, page))
}

func Star(r *web.Request) *web.Response {
	subject, may, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	_, err = db.Table("favorites").InsertOrIgnore(r, db.Values{
		"organization_id": tenant.Organization(r).ID, "user_id": tenant.UserID(r),
		"subject_type": subject.Kind, "subject_id": subject.ID, "created_at": date.Now(r),
	})
	if err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

func Unstar(r *web.Request) *web.Response {
	subject, may, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := starred(r).WhereEq("subject_type", subject.Kind).WhereEq("subject_id", subject.ID).Delete(r); err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

// Pin puts something at the end of a page: the one of a collection, or the first one of
// the studio. What is already pinned to another page moves.
func Pin(r *web.Request) *web.Response {
	subject, may, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, pageOf("collectionUlid"))
	if err != nil {
		return web.Fail(err)
	}
	page, err := editable(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	ref := content.Ref{Kind: subject.Kind, ID: subject.ID}

	err = change(r, func(ctx context.Context) error {
		here, err := pinned(ctx, page)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(here, func(p pin) bool { return p.Ref == ref }) {
			return nil
		}
		if full, err := isFull(ctx, here); err != nil || full {
			return cmp.Or(err, error(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
				"This page already has the maximum number of pinned items.", map[string]string{"reason": "too_many_pins"})))
		}

		was, _, err := taken(ctx, may, ref)
		if err != nil {
			return err
		}

		now := date.Now(ctx)
		values := db.Values{"collection_id": page, "position": 0, "pinned_by": tenant.Author(ctx), "updated_at": now}
		if len(here) > 0 {
			values["position"] = here[len(here)-1].Position + 1
		}
		if was {
			_, err := pinnedAs(ctx, ref).Update(ctx, values)

			return err
		}
		maps.Copy(values, db.Values{
			"organization_id": tenant.Organization(ctx).ID, "subject_type": ref.Kind, "subject_id": ref.ID, "created_at": now,
		})

		return db.Table("pinned_items").Insert(ctx, values)
	})
	if err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

// isFull does not count what is in the trash, which nobody sees and could not take away.
func isFull(ctx context.Context, page []pin) (bool, error) {
	if len(page) < pinsShown {
		return false, nil
	}
	all, err := permissions.For(ctx, 0, models.Owner)
	if err != nil {
		return false, err
	}
	left, err := content.Cards(ctx, all, pinsShown, refs(page))

	return len(left) == pinsShown, err
}

func Unpin(r *web.Request) *web.Response {
	subject, may, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	err = change(r, func(ctx context.Context) error {
		ref := content.Ref{Kind: subject.Kind, ID: subject.ID}
		was, page, err := taken(ctx, may, ref)
		if err != nil || !was {
			return err
		}
		if _, err := pinnedAs(ctx, ref).Delete(ctx); err != nil {
			return err
		}
		left, err := pinned(ctx, page)
		if err != nil {
			return err
		}

		return arrange(ctx, left)
	})
	if err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

// Order puts the pins of a page in the order sent. The ones it does not name, which may be
// ones the member does not see, go after them.
func Order(r *web.Request) *web.Response {
	data, may, err := read(r, pageOf("collectionUlid"),
		input.F("items", fmt.Sprintf("required|array|max:%d", pinsShown)),
		input.F("items.*.type", "required|string", input.In(names(models.Kinds)...)),
		input.F("items.*.ulid", "required|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	page, err := editable(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	var first []content.Ref
	items, _ := data.Get("items")
	for _, item := range ordered.Entries(items) {
		sent := input.NewData(item)
		subject, err := content.Resolve(r, may, models.Kind(sent.String("type")), sent.String("ulid"))
		if web.StatusOf(err) == http.StatusNotFound {
			continue // deleted since the page was opened
		}
		if err != nil {
			return web.Fail(err)
		}
		first = append(first, content.Ref{Kind: subject.Kind, ID: subject.ID})
	}

	err = change(r, func(ctx context.Context) error {
		here, err := pinned(ctx, page)
		if err != nil {
			return err
		}
		rank := func(p pin) int {
			if i := slices.Index(first, p.Ref); i >= 0 {
				return i
			}

			return len(first)
		}
		slices.SortStableFunc(here, func(a, b pin) int { return rank(a) - rank(b) })

		return arrange(ctx, here)
	})
	if err != nil {
		return web.Fail(err)
	}

	return cards(pins(r, may, page))
}

// editable is the page to change. The one of a collection is part of the collection.
func editable(ctx context.Context, may *permissions.Permissions, data input.Data) (*int64, error) {
	page, err := scope(ctx, may, data.String("collectionUlid"))
	if err != nil || page == nil {
		return nil, err
	}

	return page, may.MustEdit(models.CollectionSubject, *page)
}

// taken finds the page that something is pinned to, to take it away from there.
func taken(ctx context.Context, may *permissions.Permissions, ref content.Ref) (was bool, page *int64, err error) {
	page, err = pinnedAs(ctx, ref).Value[*int64](ctx, "collection_id")
	if db.IsNotFound(err) {
		return false, nil, nil
	}
	if err != nil || page == nil {
		return err == nil, nil, err
	}

	return true, page, may.MustEdit(models.CollectionSubject, *page)
}

type pin struct {
	content.Ref
	RowID    int64
	Position int
}

// change runs alone in the organization: a pin depends on the others of the page.
func change(ctx context.Context, fn func(ctx context.Context) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return fn(ctx)
	})
}

func pinnedAs(ctx context.Context, ref content.Ref) *db.Query {
	return db.Table("pinned_items").WhereEq("organization_id", tenant.Organization(ctx).ID).
		WhereEq("subject_type", ref.Kind).WhereEq("subject_id", ref.ID)
}

func pinned(ctx context.Context, page *int64) ([]pin, error) {
	query := db.Table("pinned_items").WhereEq("organization_id", tenant.Organization(ctx).ID)
	if page == nil {
		query = query.WhereNull("collection_id")
	} else {
		query = query.WhereEq("collection_id", *page)
	}

	return query.OrderBy("position").OrderBy("pinned_items.id").
		Select("subject_type AS kind", "subject_id AS id", "id AS row_id", "position").Get[pin](ctx)
}

func arrange(ctx context.Context, page []pin) error {
	for i, p := range page {
		if p.Position == i {
			continue
		}
		if _, err := pinnedAs(ctx, p.Ref).Update(ctx, db.Values{"position": i, "updated_at": date.Now(ctx)}); err != nil {
			return err
		}
	}

	return nil
}

func refs(page []pin) []content.Ref {
	refs := make([]content.Ref, len(page))
	for i := range page {
		refs[i] = page[i].Ref
	}

	return refs
}

func pins(ctx context.Context, may *permissions.Permissions, page *int64) ([]content.Card, error) {
	here, err := pinned(ctx, page)
	if err != nil {
		return nil, err
	}

	return content.Cards(ctx, may, pinsShown, refs(here))
}

func starred(ctx context.Context) *db.Query {
	return db.Table("favorites").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", tenant.UserID(ctx))
}

func stars(ctx context.Context, may *permissions.Permissions, kind models.Kind, most int) ([]content.Card, error) {
	query := starred(ctx)
	if kind != "" {
		query = query.WhereEq("subject_type", kind)
	}
	refs, err := query.OrderByDesc("created_at").OrderByDesc("favorites.id").
		Select("subject_type AS kind", "subject_id AS id").Get[content.Ref](ctx)
	if err != nil {
		return nil, err
	}

	return content.Cards(ctx, may, most, refs)
}

func recents(ctx context.Context, may *permissions.Permissions, most int) ([]content.Card, error) {
	used, err := db.Table("usage_events").
		WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", tenant.UserID(ctx)).
		WhereEq("channel", models.StudioChannel).
		Where("occurred_at", ">=", date.Now(ctx).Add(-recentlyMeans)).
		GroupBy("subject_type", "subject_id").
		OrderByRaw("MAX(occurred_at) DESC").
		SelectRaw("subject_type AS kind, subject_id AS id, MAX(occurred_at) AS seen_at").
		Get[struct {
		content.Ref
		SeenAt time.Time
	}](ctx)
	if err != nil {
		return nil, err
	}
	refs := make([]content.Ref, len(used))
	for i := range used {
		refs[i] = used[i].Ref
	}
	cards, err := content.Cards(ctx, may, most, refs)
	if err != nil {
		return nil, err
	}
	for i := range cards {
		seen := used[slices.Index(refs, cards[i].Ref)].SeenAt
		cards[i].LastSeenAt = api.Time(&seen)
	}

	return cards, nil
}

func ShowVerification(r *web.Request) *web.Response {
	subject, may, err := verifiable(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := subject.Card(r, may)
	if err != nil {
		return web.Fail(err)
	}
	events, err := tenant.Query[models.VerificationEvent](r).
		WhereEq("subject_type", subject.Kind).WhereEq("subject_id", subject.ID).
		OrderByDesc("occurred_at").OrderByDesc("id").Limit(20).With("actor").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	history := make([]event, len(events))
	for i, e := range events {
		history[i] = event{Action: e.Action, Reason: e.Reason, Note: e.Note, OccurredAt: api.Time(&e.OccurredAt)}
		if e.Actor != nil {
			history[i].Actor = &e.Actor.Name
		}
	}

	return api.OK(struct {
		Verification *content.Badge `json:"verification"`
		Events       []event        `json:"events"`
	}{shown.Verification, history})
}

type event struct {
	Action     string  `json:"action"` // verified, unverified or expired
	Reason     *string `json:"reason"`
	Note       *string `json:"note"`
	Actor      *string `json:"actor"`
	OccurredAt *string `json:"occurredAt"`
}

func Verify(r *web.Request) *web.Response {
	subject, may, err := verifiable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("note", "sometimes|nullable|string|max:500"))
	if err != nil {
		return web.Fail(err)
	}
	if err := subject.Verify(r, data.StringOrNil("note")); err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

func Unverify(r *web.Request) *web.Response {
	subject, may, err := verifiable(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := subject.Unverify(r); err != nil {
		return web.Fail(err)
	}

	return card(r, may, subject)
}

func verifiable(r *web.Request) (*content.Subject, *permissions.Permissions, error) {
	if !models.Kind(r.PathValue("type")).Verifiable() {
		return nil, nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"This kind of content cannot be verified.", map[string]string{"reason": "not_verifiable"})
	}

	return resolve(r)
}

func resolve(r *web.Request) (*content.Subject, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	subject, err := content.Resolve(r, may, models.Kind(r.PathValue("type")), r.PathValue("ulid"))

	return subject, may, err
}

// card shows the subject as it is after the change.
func card(ctx context.Context, may *permissions.Permissions, subject *content.Subject) *web.Response {
	shown, err := subject.Card(ctx, may)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func cards(found []content.Card, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(found)
}

func read(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	data, err = data.Validate(r, fields...)
	if err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}

func pageOf(field string) input.Field { return input.F(field, "sometimes|nullable|string|max:26") }

// scope is a page of pins: the one of a collection, or nil for the first page of the
// studio.
func scope(ctx context.Context, may *permissions.Permissions, ulid string) (*int64, error) {
	if ulid == "" || ulid == "none" {
		return nil, nil
	}
	collection, err := content.Find[models.Collection](ctx, may, ulid)
	if err != nil {
		return nil, err
	}

	return &collection.ID, nil
}

func limit(data input.Data, otherwise int) int {
	if n := data.IntOrNil("limit"); n != nil {
		return int(*n)
	}

	return otherwise
}

func names(kinds []models.Kind) []string {
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = string(kind)
	}

	return names
}
