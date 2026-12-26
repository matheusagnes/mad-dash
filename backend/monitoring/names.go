package monitoring

import (
	"context"
	"slices"

	"go.laravel.com/model"

	"app/models"
	"app/permissions"
	"app/tenant"
	"app/timelines"
)

// Subject is something of the organization.
type Subject struct {
	Kind    models.Kind `json:"kind"`
	ULID    string      `json:"ulid"`
	Name    string      `json:"name"`
	Deleted bool        `json:"deleted"`
}

// Names finds what many rows point to, asking once for each kind.
type Names map[models.Kind]map[int64]*Subject

func (n Names) Want(kind models.Kind, id int64) {
	if n[kind] == nil {
		n[kind] = map[int64]*Subject{}
	}
	n[kind][id] = nil
}

func (n Names) Of(kind models.Kind, id int64) *Subject { return n[kind][id] }

// Find looks in the trash too: what was done with it happened all the same. What the member
// may not know that exists stays without a name, like what was erased.
func (n Names) Find(ctx context.Context) error {
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	for kind, wanted := range n {
		ids := make([]int64, 0, len(wanted))
		for id := range wanted {
			ids = append(ids, id)
		}
		switch kind {
		case models.DashboardKind:
			found, failed := inPlace(tenant.WithTrash[models.Dashboard](ctx), may, false).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.WidgetKind:
			found, failed := inPlace(tenant.WithTrash[models.Widget](ctx), may, true).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.DatasetKind:
			found, failed := inPlace(tenant.WithTrash[models.Dataset](ctx), may, true).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.TimelineKind: // one in the trash opens nothing
			found, failed := timelines.Query(ctx, may).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, false}
			}
			err = failed
		case models.SourceKind:
			found, failed := permissions.Except(tenant.WithTrash[models.DataSource](ctx), may, models.DataSourceSubject, "id").WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// inPlace leaves out what is filed or read where the member may not look.
func inPlace[M any](query *model.Builder[M], may *permissions.Permissions, reads bool) *model.Builder[M] {
	query = permissions.Except(query, may, models.CollectionSubject, "collection_id")
	if reads {
		query = permissions.Except(query, may, models.DataSourceSubject, "data_source_id")
	}

	return query
}

// Seen leaves out of a list what the member may not know that exists. Administrators see all.
func Seen[T any](ctx context.Context, all []T, of func(*T) *Subject) ([]T, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return all, nil
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	wanted, seen := map[models.Kind][]string{}, map[string]bool{}
	for i := range all {
		if one := of(&all[i]); one != nil {
			wanted[one.Kind] = append(wanted[one.Kind], one.ULID)
		}
	}
	for kind, ulids := range wanted {
		var found []string
		switch kind {
		case models.DashboardKind:
			found, err = ulidsOf(ctx, inPlace(tenant.WithTrash[models.Dashboard](ctx), may, false), ulids, func(d *models.Dashboard) string { return d.ULID })
		case models.WidgetKind:
			found, err = ulidsOf(ctx, inPlace(tenant.WithTrash[models.Widget](ctx), may, true), ulids, func(w *models.Widget) string { return w.ULID })
		case models.DatasetKind:
			found, err = ulidsOf(ctx, inPlace(tenant.WithTrash[models.Dataset](ctx), may, true), ulids, func(d *models.Dataset) string { return d.ULID })
		case models.SourceKind:
			found, err = ulidsOf(ctx, permissions.Except(tenant.WithTrash[models.DataSource](ctx), may, models.DataSourceSubject, "id"), ulids, func(s *models.DataSource) string { return s.ULID })
		}
		if err != nil {
			return nil, err
		}
		for _, ulid := range found {
			seen[ulid] = true
		}
	}

	return slices.DeleteFunc(all, func(one T) bool {
		subject := of(&one)

		return subject == nil || !seen[subject.ULID]
	}), nil
}

func ulidsOf[M any](ctx context.Context, query *model.Builder[M], ulids []string, of func(*M) string) ([]string, error) {
	found, err := query.WhereIn("ulid", ulids).Get(ctx)
	names := make([]string, len(found))
	for i := range found {
		names[i] = of(&found[i])
	}

	return names, err
}
