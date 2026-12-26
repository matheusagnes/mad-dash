package transforms

import (
	"context"
	"log/slog"
	"slices"

	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/lakes"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// over tells by email which tables were not made, once for each round and when all of it is over. What
// somebody asked for on the screen is seen there, and a table that failed the last time too was already
// told about.
func over(ctx context.Context, run *models.TransformRun) {
	if run.RequestedBy != nil {
		return
	}
	if err := tellFailed(ctx, run); err != nil {
		slog.ErrorContext(ctx, "Nobody was told of the generated tables that failed.", "run", run.ULID, "error", err)
	}
}

func tellFailed(ctx context.Context, run *models.TransformRun) error {
	of := tenant.Query[models.TransformRun](ctx)
	if run.Round == nil {
		of = of.WhereEq("id", run.ID)
	} else {
		of = of.WhereEq("round", *run.Round)
	}
	runs, err := of.OrderBy("id").Get(ctx)
	if err != nil || slices.ContainsFunc(runs, func(one models.TransformRun) bool { return slices.Contains(lakes.OpenRuns, one.Status) }) {
		return err
	}
	var broken []int64
	for i := range runs {
		one := &runs[i]
		if one.Status != models.TransformFailed || one.Error != nil && *one.Error == api.TransformOriginFailed {
			continue
		}
		before, err := tenant.Query[models.TransformRun](ctx).WhereEq("transform_id", one.TransformID).Where("id", "<", one.ID).
			WhereIn("status", []string{models.TransformPublished, models.TransformFailed}).OrderByDesc("id").First(ctx)
		if ignoreMissing(err) != nil {
			return err
		}
		if err != nil || before.Status != models.TransformFailed {
			broken = append(broken, one.TransformID)
		}
	}
	if len(broken) == 0 {
		return nil
	}
	tables, err := tenant.Query[models.Transform](ctx).WhereIn("id", broken).OrderBy("label").Get(ctx)
	if err != nil || len(tables) == 0 {
		return err
	}

	return write(ctx, tables)
}

// write goes to the administrators, and to who made each table while they still may.
func write(ctx context.Context, tables []models.Transform) error {
	members, err := tenant.People(ctx).Get(ctx)
	if err != nil {
		return err
	}
	of := map[int64][]string{}
	var people []int64
	for _, member := range members {
		for i := range tables {
			made := tables[i].CreatedBy != nil && *tables[i].CreatedBy == member.UserID && member.Role.Includes(models.Editor)
			if made || member.Role.Includes(models.Admin) {
				of[member.UserID] = append(of[member.UserID], tables[i].Label)
			}
		}
		if of[member.UserID] != nil {
			people = append(people, member.UserID)
		}
	}
	if len(people) == 0 {
		return nil
	}
	users, err := model.Query[models.User]().WhereIn("id", people).Get(ctx)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	for i := range users {
		if err := mails.TablesNotMade(ctx, brand, &users[i], tenant.Organization(ctx).Name, of[users[i].ID], services.From(ctx).Settings.StudioURL); err != nil {
			return err
		}
	}

	return nil
}
