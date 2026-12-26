package content

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"app/api"
	"app/audit"
	"app/customers"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Move is where something goes, and who gets to see or change it there who could not.
type Move struct {
	To    *int64 // nil for no folder
	Opens *Opening
}

// Opening is who gets access, and what the people of customers would read whole with it.
type Opening struct {
	permissions.Opening
	Shared []customers.Whole `json:"shared,omitzero"`
}

// MoveFields are the ones that Moved reads.
var MoveFields = []input.Field{
	input.F("collectionUlid", "sometimes|nullable|string|max:26"),
	input.F("confirmAccess", "sometimes|boolean"),
}

// Placed reads the folder for something new, which nobody had access to before.
func Placed(ctx context.Context, may *permissions.Permissions, data input.Data) (*int64, error) {
	return folderOf(ctx, may, data.String("collectionUlid"))
}

func folderOf(ctx context.Context, may *permissions.Permissions, ulid string) (*int64, error) {
	if ulid == "" {
		return nil, nil
	}
	folder, err := may.Collection(ctx, ulid)
	if err != nil {
		return nil, err
	}

	return &folder.ID, nil
}

// Moved reads the folder to file something in: the one sent, or none for null, or the one it is
// in when nothing was sent. When that shows it to more people, somebody has to have said that
// they know it.
func Moved(ctx context.Context, may *permissions.Permissions, data input.Data, kind models.Kind, id int64, from *int64) (Move, error) {
	if !data.Has("collectionUlid") {
		return Move{To: from}, nil
	}
	if tenant.InPage(ctx) {
		return Move{}, onlyInStudio()
	}
	move, err := Into(ctx, may, data.String("collectionUlid"), kind, id, from)
	if err != nil {
		return Move{}, err
	}

	return move, MustConfirm(move.Opens, data.Bool("confirmAccess"))
}

// onlyInStudio is for what shows something to others, or says whose it is.
func onlyInStudio() error {
	return api.Fail(http.StatusForbidden, api.AuthForbidden, "This is only changed in the studio.")
}

// Into checks that the member may put things in a folder, by its ULID or empty for none, and
// tells what opens there.
func Into(ctx context.Context, may *permissions.Permissions, ulid string, kind models.Kind, id int64, from *int64) (Move, error) {
	to, err := folderOf(ctx, may, ulid)
	if err != nil {
		return Move{}, err
	}

	return Between(ctx, may, kind, id, from, to)
}

// Between is Into for a folder that the member is known to be allowed to change.
func Between(ctx context.Context, may *permissions.Permissions, kind models.Kind, id int64, from, to *int64) (Move, error) {
	var opens *permissions.Opening
	var err error
	if kind == models.CollectionKind {
		opens, err = permissions.OpensFolder(ctx, id, to)
	} else {
		opens, err = permissions.Opens(ctx, from, to)
	}
	if err != nil || opens == nil {
		return Move{To: to}, err
	}
	move := Move{to, &Opening{Opening: *opens}}
	var ids []*int64
	var groups []int64
	for i := range opens.Customers {
		ids, groups = append(ids, &opens.Customers[i].ID), append(groups, opens.Customers[i].Group)
	}
	if ids == nil {
		return move, nil
	}
	if move.Opens.Shared, err = customers.Shown(ctx, kind, id, groups); err != nil {
		return Move{}, err
	}

	return move, move.Opens.name(ctx, may, ids)
}

// name says only the names that the member may know of. The other customers are together.
func (o *Opening) name(ctx context.Context, may *permissions.Permissions, ids []*int64) error {
	names, err := customers.Names(ctx, ids)
	if err != nil {
		return err
	}
	var connections []string
	for _, whole := range o.Shared {
		connections = append(connections, whole.DataSource.ULID)
	}
	if connections != nil {
		if connections, err = Query[models.DataSource](ctx, may).WhereIn("ulid", connections).Pluck[string](ctx, "ulid"); err != nil {
			return err
		}
	}
	var known []permissions.Audience
	others := permissions.Audience{}
	heard := map[string]bool{}
	for _, audience := range o.Customers {
		if name := names[audience.ID]; name != nil {
			audience.Name = name.Name
			known, heard[name.ULID] = append(known, audience), true
		} else {
			others.People += audience.People
		}
	}
	if others.People > 0 {
		known = append(known, others)
	}
	o.Customers = known
	for i := range o.Shared {
		if !heard[o.Shared[i].Customer.ULID] {
			o.Shared[i].Customer = customers.Name{}
		}
		if !slices.Contains(connections, o.Shared[i].DataSource.ULID) {
			o.Shared[i].DataSource, o.Shared[i].Tables = customers.Name{}, nil
		}
	}

	return nil
}

// And joins what several moves open, to ask once.
func (o *Opening) And(more *Opening) *Opening {
	if o == nil || more == nil {
		return cmp.Or(o, more)
	}
	joined := &Opening{Shared: append(slices.Clone(o.Shared), more.Shared...)}
	joined.Everybody, joined.People = o.Everybody || more.Everybody, max(o.People, more.People)
	joined.Customers = slices.Clone(o.Customers)
	for _, audience := range more.Customers {
		at := slices.IndexFunc(joined.Customers, func(a permissions.Audience) bool { return a.ID == audience.ID })
		if at < 0 {
			joined.Customers = append(joined.Customers, audience)
		} else {
			joined.Customers[at].People = max(joined.Customers[at].People, audience.People)
		}
	}
	slices.SortFunc(joined.Shared, func(a, b customers.Whole) int {
		return cmp.Or(cmp.Compare(a.DataSource.ULID, b.DataSource.ULID), cmp.Compare(a.Customer.ULID, b.Customer.ULID))
	})
	joined.Shared = slices.CompactFunc(joined.Shared, func(a, b customers.Whole) bool {
		return a.DataSource == b.DataSource && a.Customer == b.Customer
	})

	return joined
}

// MustConfirm asks for a yes to what a move opens.
func MustConfirm(opens *Opening, confirmed bool) error {
	if opens == nil || confirmed {
		return nil
	}

	return api.Fail(http.StatusConflict, api.AccessOpens, "More people will have access to this there. Send confirmAccess to go on.", opens)
}

// Write makes the change that moves something. When it opens, the audit trail has it.
func (m Move) Write(ctx context.Context, subject audit.Subject, change func(ctx context.Context) error) error {
	if m.Opens == nil {
		return change(ctx)
	}
	details := audit.Details{"moved": true, "members": m.Opens.People, "everybody": m.Opens.Everybody}
	outside := 0
	for _, audience := range m.Opens.Customers {
		outside += audience.People
	}
	if outside > 0 {
		details["customerPeople"] = outside
	}
	if len(m.Opens.Shared) > 0 {
		details["shared"] = len(m.Opens.Shared)
	}

	return audit.Change(ctx, models.AccessChanged, subject, details, change)
}
