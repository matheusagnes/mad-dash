package lakes

import (
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/keepers"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// stopped tells by email that the copies of a table wait for a person, because the source is not what
// it was. Each change is told once: the schedule goes on trying.
func (j *job) stopped(reason string) error {
	var now, names []string
	switch reason {
	case api.LakeTableGone:
		now = []string{reason}
	case api.LakeSourceChanged, api.LakeTypesChanged:
		for _, change := range j.table.Changed() {
			if change.Kind != models.LakeColumnNew {
				now, names = append(now, change.Kind+" "+change.Name+" "+change.Native), append(names, change.Name)
			}
		}
	}
	told := func(change string) bool { return j.table.Told != nil && slices.Contains(j.table.Told.V, change) }
	if !slices.ContainsFunc(now, func(change string) bool { return !told(change) }) {
		return nil
	}
	people, err := keepers.Of(j.ctx, []*int64{j.table.CreatedBy})
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(j.ctx, tenant.Organization(j.ctx), nil)
	if err != nil {
		return err
	}
	page := services.From(j.ctx).Settings.StudioURL + "/lake/" + j.table.ULID
	for i := range people {
		if err := mails.CopyStopped(j.ctx, brand, &people[i].User, tenant.Organization(j.ctx).Name, j.table.Label, names, page); err != nil {
			return err
		}
	}

	return model.Update(j.ctx, j.table, db.Values{"told": db.NewJSON(now)})
}
