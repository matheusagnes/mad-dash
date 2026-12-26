// Package content is what dashboards, widgets and models have in common: a collection to
// be filed in, a data source, stars, pins and the badge of verified content.
package content

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Query reads the content that the member may know of. For the people of a customer that is what
// was published to them, and not what it is made of.
func Query[M any](ctx context.Context, may *permissions.Permissions) *model.Builder[M] {
	query := tenant.Query[M](ctx)
	var row M
	switch any(row).(type) {
	case models.Collection:
		return permissions.Except(query, may, models.CollectionSubject, "id")
	case models.Dashboard: // each of its widgets has a data source, checked when it is read
		if may.External() {
			query = query.WhereNotNull("published_version_id")
		}
	default:
		if may.External() {
			return query.WhereIn("id", []int64{})
		}
		if _, isSource := any(row).(models.DataSource); isSource {
			return permissions.Except(query, may, models.DataSourceSubject, "id")
		}
		query = permissions.Except(query, may, models.DataSourceSubject, "data_source_id")
	}

	return permissions.Except(query, may, models.CollectionSubject, "collection_id")
}

// Library leaves out the widgets that are only for one dashboard.
func Library[M any](query *model.Builder[M]) *model.Builder[M] {
	var row M
	if _, ok := any(row).(models.Widget); ok {
		return query.WhereNull("dashboard_id")
	}

	return query
}

// Find reads one by its ULID, of the ones the member may know of.
func Find[M any](ctx context.Context, may *permissions.Permissions, ulid string) (*M, error) {
	found, err := Query[M](ctx, may).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// LastChanged is the order of most lists.
func LastChanged[M any](_ input.Data, query *model.Builder[M]) *model.Builder[M] {
	return query.OrderByDesc("updated_at").OrderByDesc("id")
}

// List is a page of the content, narrowed as the query string asks. Arrange gives the
// order, and may narrow it more by the fields that only this kind has.
func List[M any](r *web.Request, may *permissions.Permissions, kind models.Kind,
	arrange func(input.Data, *model.Builder[M]) *model.Builder[M], more ...input.Field,
) (*pagination.Paginator[M], error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	data, err = data.Validate(r, append(more,
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("perPage", "sometimes|integer|between:1,100"),
		input.F("collection", "sometimes|nullable|string|max:26"),
		input.F("favorite", "sometimes|boolean"),
		input.F("verified", "sometimes|boolean"),
	)...)
	if err != nil {
		return nil, err
	}

	query := Query[M](r, may).WhereContainsIf(data.String("search") != "", "name", data.String("search"))
	switch collection := data.String("collection"); collection {
	case "":
	case "none":
		query = query.WhereNull("collection_id")
	default:
		found, err := Find[models.Collection](r, may, collection)
		if err != nil {
			return nil, err
		}
		query = query.WhereEq("collection_id", found.ID)
	}
	if data.Bool("favorite") {
		query = query.WhereIn("id", starred(r, kind).Select("subject_id"))
	}
	if kind.Verifiable() && data.Bool("verified") {
		query = Verified(query)
	}
	if kind == models.WidgetKind && data.Bool("verified") { // it has the badge of its model
		query = OfVerified(r, query)
	}
	size := 25
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(*n)
	}

	return arrange(data, query).Paginate(r, r.Page(size))
}

// Verified are the ones that an administrator answers for.
func Verified[M any](query *model.Builder[M]) *model.Builder[M] {
	return query.WhereNotNull("verified_at").WhereNull("verification_revoked_at")
}

// OfVerified are the widgets of a model that is verified.
func OfVerified[M any](ctx context.Context, query *model.Builder[M]) *model.Builder[M] {
	return query.WhereIn("dataset_id", Verified(tenant.Query[models.Dataset](ctx)).Select("id"))
}

func starred(ctx context.Context, kind models.Kind) *db.Query {
	return db.Table("favorites").
		WhereEq("organization_id", tenant.Organization(ctx).ID).
		WhereEq("user_id", tenant.UserID(ctx)).
		WhereEq("subject_type", kind)
}

// Item is a piece of content to be shown.
type Item struct {
	ID int64
	permissions.Place
	models.Verification
	Owner *int64
}

// Details are shown with content. Each kind embeds the parts it has.
type Details struct {
	Marks
	Permissions  models.Abilities
	DataSource   *Source // nil when it was deleted
	Collection   *Collection
	Verification *Badge
	Owner        *Person // nil when nobody answers for it, or who did has left
}

type Person struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type Marks struct {
	Favorite bool `json:"favorite"` // of who asks
	Pinned   bool `json:"pinned"`
}

type Source struct {
	ULID   string `json:"ulid"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
}

type Collection struct {
	ULID        string           `json:"ulid"`
	Permissions models.Abilities `json:"permissions"`
	Name        string           `json:"name"`
	Color       *string          `json:"color"`
	Official    bool             `json:"official,omitzero"`
}

type Badge struct {
	State      string  `json:"state"` // verified, or stale after the content changed
	VerifiedAt *string `json:"verifiedAt"`
	VerifiedBy *string `json:"verifiedBy"`
	Note       *string `json:"note"`
	StaleSince *string `json:"staleSince"`
	Reason     *string `json:"reason"`
}

// Describe finds the details of the items, in the same order, with the same few queries
// for one item or for a page of them.
func Describe(ctx context.Context, may *permissions.Permissions, kind models.Kind, items ...Item) ([]Details, error) {
	if len(items) == 0 {
		return nil, nil
	}
	var ids, collectionIDs, sourceIDs, verifierIDs, ownerIDs []int64
	for _, item := range items {
		ids = append(ids, item.ID)
		for id, to := range map[*int64]*[]int64{item.Collection: &collectionIDs, item.Source: &sourceIDs, item.VerifiedBy: &verifierIDs, item.Owner: &ownerIDs} {
			if id != nil {
				*to = append(*to, *id)
			}
		}
	}

	collections, err := byID(ctx, tenant.Query[models.Collection](ctx), collectionIDs, func(c *models.Collection) int64 { return c.ID })
	if err != nil {
		return nil, err
	}
	dataSources, err := byID(ctx, tenant.Query[models.DataSource](ctx), sourceIDs, func(s *models.DataSource) int64 { return s.ID })
	if err != nil {
		return nil, err
	}
	verifiers, err := byID(ctx, model.Query[models.User](), verifierIDs, func(u *models.User) int64 { return u.ID })
	if err != nil {
		return nil, err
	}
	owners, err := people(ctx, ownerIDs)
	if err != nil {
		return nil, err
	}
	favorites, err := marked(ctx, starred(ctx, kind), ids)
	if err != nil {
		return nil, err
	}
	pins, err := marked(ctx, db.Table("pinned_items").
		WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("subject_type", kind), ids)
	if err != nil {
		return nil, err
	}

	described := make([]Details, len(items))
	for i, item := range items {
		described[i] = Details{
			Permissions: models.Abilities{Edit: may.EditContent(item.Place)},
			Marks:       Marks{favorites[item.ID], pins[item.ID]},
		}
		if source := find(dataSources, item.Source); source != nil {
			described[i].DataSource = &Source{source.ULID, source.Name, source.Engine}
		}
		if collection := find(collections, item.Collection); collection != nil {
			described[i].Collection = &Collection{
				collection.ULID, may.Abilities(models.CollectionSubject, collection.ID), collection.Name, collection.Color,
				collection.Official,
			}
		}
		if owner := find(owners, item.Owner); owner != nil {
			described[i].Owner = &Person{owner.User.ULID, owner.User.Name}
		}
		if may.External() {
			// Who works for the organization, and the names it gives to its databases, are its own.
			described[i].DataSource, described[i].Owner = nil, nil
			if item.VerifiedAt != nil && item.Stands() {
				described[i].Verification = &Badge{State: "verified", VerifiedAt: api.Time(item.VerifiedAt)}
			}

			continue
		}
		if item.VerifiedAt == nil {
			continue
		}
		badge := &Badge{
			State: "verified", VerifiedAt: api.Time(item.VerifiedAt), Note: item.VerificationNote,
			StaleSince: api.Time(item.VerificationRevokedAt), Reason: item.VerificationRevokedReason,
		}
		if !item.Stands() {
			badge.State = "stale"
		}
		if verifier := find(verifiers, item.VerifiedBy); verifier != nil {
			badge.VerifiedBy = &verifier.Name
		}
		described[i].Verification = badge
	}

	return described, nil
}

// People are the ones, of some users, who are still in the organization. For the people of a
// customer there is nobody.
func People(ctx context.Context, users ...*int64) (map[int64]*Person, error) {
	var ids []int64
	for _, id := range users {
		if id != nil && !tenant.External(ctx) {
			ids = append(ids, *id)
		}
	}
	found, err := people(ctx, ids)
	shown := make(map[int64]*Person, len(found))
	for id, member := range found {
		shown[id] = &Person{member.User.ULID, member.User.Name}
	}

	return shown, err
}

// people finds the members who are still in the organization, by their user.
func people(ctx context.Context, users []int64) (map[int64]*models.Membership, error) {
	if len(users) == 0 {
		return nil, nil
	}
	rows, err := tenant.People(ctx).WhereIn("user_id", users).WhereNull("deactivated_at").With("user").Get(ctx)
	found := make(map[int64]*models.Membership, len(rows))
	for i := range rows {
		if rows[i].User != nil {
			found[rows[i].UserID] = &rows[i]
		}
	}

	return found, err
}

func byID[M any](ctx context.Context, query *model.Builder[M], ids []int64, id func(*M) int64) (map[int64]*M, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := query.WhereIn("id", ids).Get(ctx)
	found := make(map[int64]*M, len(rows))
	for i := range rows {
		found[id(&rows[i])] = &rows[i]
	}

	return found, err
}

func find[M any](rows map[int64]*M, id *int64) *M {
	if id == nil {
		return nil
	}

	return rows[*id]
}

func marked(ctx context.Context, marks *db.Query, ids []int64) (map[int64]bool, error) {
	found, err := marks.WhereIn("subject_id", ids).Pluck[int64](ctx, "subject_id")
	set := map[int64]bool{}
	for _, id := range found {
		set[id] = true
	}

	return set, err
}

// Revoke writes in the history that the badge fell because what it was given to changed,
// and returns the columns to write with the change. There are none without a badge.
func Revoke(ctx context.Context, kind models.Kind, id int64, badge models.Verification, reason string) (db.Values, error) {
	if !badge.Stands() {
		return nil, nil
	}
	now := date.Now(ctx)
	err := tenant.Create(ctx, &models.VerificationEvent{
		SubjectType: kind, SubjectID: id, Action: "expired", Reason: &reason, OccurredAt: now,
	})

	return db.Values{"verification_revoked_at": now, "verification_revoked_reason": reason}, err
}

// Owned is who answers for something: the member who was sent, or nobody for null, or the one
// of before when nothing was sent.
func Owned(ctx context.Context, data input.Data, from *int64) (*int64, error) {
	if !data.Has("ownerUlid") {
		return from, nil
	}
	if tenant.InPage(ctx) {
		return nil, onlyInStudio()
	}
	ulid := data.String("ownerUlid")
	if ulid == "" {
		return nil, nil
	}
	member, err := tenant.People(ctx).WhereNull("deactivated_at").WhereEq("external", false).
		WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id")).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The owner has to be a member of the organization.",
			map[string]string{"field": "ownerUlid"})
	}

	return &member.UserID, err
}
