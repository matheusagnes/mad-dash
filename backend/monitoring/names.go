package monitoring

import (
	"context"

	"app/models"
	"app/tenant"
)

// Subject is something of the organization, for who sees all of it: administrators.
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

// Find looks in the trash too: what was done with it happened all the same.
func (n Names) Find(ctx context.Context) error {
	for kind, wanted := range n {
		ids := make([]int64, 0, len(wanted))
		for id := range wanted {
			ids = append(ids, id)
		}
		var err error
		switch kind {
		case models.DashboardKind:
			found, failed := tenant.WithTrash[models.Dashboard](ctx).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.WidgetKind:
			found, failed := tenant.WithTrash[models.Widget](ctx).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.DatasetKind:
			found, failed := tenant.WithTrash[models.Dataset](ctx).WhereIn("id", ids).Get(ctx)
			for i := range found {
				wanted[found[i].ID] = &Subject{kind, found[i].ULID, found[i].Name, found[i].DeletedAt != nil}
			}
			err = failed
		case models.SourceKind:
			found, failed := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", ids).Get(ctx)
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
