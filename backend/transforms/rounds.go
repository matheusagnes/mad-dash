package transforms

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/engine/transform"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/tenant"
)

const (
	mostTags      = 20
	mostSchedules = 50
)

// tags takes labels as somebody wrote them. The same word with other letters is the same label.
func tags(written []string) ([]string, error) {
	kept, seen := []string{}, map[string]bool{}
	for _, tag := range written {
		tag = strings.Join(strings.Fields(tag), " ")
		lower := strings.ToLower(tag)
		if tag == "" || seen[lower] {
			continue
		}
		if utf8.RuneCountInString(tag) > 40 || len(kept) == mostTags {
			return nil, refused("tags", "tags", "A table has at most 20 labels, of 40 letters each.")
		}
		seen[lower] = true
		kept = append(kept, lower)
	}

	return kept, nil
}

// Home is the lake of the organization, for who may make tables there.
func Home(ctx context.Context, may *permissions.Permissions) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("engine", models.LakeEngine).First(ctx)
	if err != nil {
		return nil, err
	}

	return &source, mayMake(ctx, may, &source)
}

// Schedules are all of them. They name tables, so they are for who may see those.
func Schedules(ctx context.Context) ([]models.TransformSchedule, error) {
	return tenant.Query[models.TransformSchedule](ctx).OrderBy("name").OrderBy("id").Get(ctx)
}

func Schedule(ctx context.Context, ulid string) (*models.TransformSchedule, error) {
	found, err := tenant.Query[models.TransformSchedule](ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// Keep stores a schedule, new or not.
func Keep(ctx context.Context, schedule *models.TransformSchedule, name string, labels []string, rhythm *lake.Rhythm) error {
	kept, err := tags(labels)
	if err != nil {
		return err
	}
	var following *time.Time
	var stored *db.JSON[lake.Rhythm]
	if rhythm != nil {
		next, err := rhythm.Next(date.Now(ctx))
		if err != nil {
			return err
		}
		following, stored = &next, new(db.NewJSON(*rhythm))
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if schedule.ID != 0 {
			if err := model.Update(ctx, schedule, db.Values{"name": name, "tags": db.NewJSON(kept), "rhythm": stored, "next_at": following}); err != nil {
				return err
			}

			return audit.Record(ctx, models.TimesChanged, ofSchedule(schedule), nil)
		}
		count, err := tenant.Query[models.TransformSchedule](ctx).Count(ctx)
		if err != nil {
			return err
		}
		if count >= mostSchedules {
			return refused("name", "schedules", "This organization has no room for more schedules.")
		}
		schedule.Name, schedule.Tags, schedule.Rhythm, schedule.NextAt, schedule.CreatedBy = name, db.NewJSON(kept), stored, following, tenant.Author(ctx)
		if err := tenant.Create(ctx, schedule); err != nil {
			return err
		}

		return audit.Record(ctx, models.TimesChanged, ofSchedule(schedule), audit.Details{"added": true})
	})
}

func ofSchedule(schedule *models.TransformSchedule) audit.Subject {
	return audit.Subject{Kind: audit.Transform, Ref: schedule.ULID, Name: schedule.Name}
}

func Forget(ctx context.Context, schedule *models.TransformSchedule) error {
	return audit.Change(ctx, models.TimesChanged, ofSchedule(schedule), audit.Details{"deleted": true}, func(ctx context.Context) error {
		_, err := tenant.Query[models.TransformSchedule](ctx).WhereEq("id", schedule.ID).Delete(ctx)

		return err
	})
}

// StartRound makes the tables of a schedule now, because somebody asked.
func StartRound(ctx context.Context, schedule *models.TransformSchedule, by *int64, byService bool) error {
	return startRound(ctx, schedule, by, func(made *models.Transform) error {
		if made.Code == nil {
			return nil
		}

		return mustBePerson(ctx, byService)
	})
}

func startRound(ctx context.Context, schedule *models.TransformSchedule, by *int64, may func(*models.Transform) error) error {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if schedule.Round != nil {
			open, err := tenant.Query[models.TransformRun](ctx).WhereEq("round", *schedule.Round).WhereIn("status", lakes.OpenRuns).Exists(ctx)
			if err != nil {
				return err
			}
			if open {
				return api.Fail(http.StatusConflict, api.TransformRunning, "The tables of this schedule are being made.")
			}
		}

		return round(ctx, schedule, by, may)
	})
	if err != nil {
		return err
	}

	return StartNext(ctx)
}

// round leaves in the queue the tables of a schedule, and the generated ones that they are made of,
// each one after the ones that it reads. One that is in the queue already is not asked for twice.
func round(ctx context.Context, schedule *models.TransformSchedule, by *int64, may func(*models.Transform) error) error {
	all, err := tenant.Query[models.Transform](ctx).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	byName, reads := map[string]*models.Transform{}, map[string][]string{}
	for i := range all {
		byName[all[i].Name] = &all[i]
	}
	var take func(made *models.Transform)
	take = func(made *models.Transform) {
		if made == nil || reads[made.Name] != nil {
			return
		}
		reads[made.Name] = append([]string{}, made.Reads.V...)
		for _, name := range made.Reads.V {
			take(byName[name])
		}
	}
	for i := range all {
		if schedule.Takes(&all[i]) {
			take(&all[i])
		}
	}
	order, err := transform.Order(reads)
	if err != nil {
		return err
	}
	now := models.NewULID(ctx)
	for _, name := range order {
		made := byName[name]
		if err := may(made); err != nil {
			return err
		}
		open, err := tenant.Query[models.TransformRun](ctx).WhereEq("open_transform_id", made.ID).Exists(ctx)
		if err != nil {
			return err
		}
		if open {
			continue
		}
		kind := models.TransformWhole
		if made.Mode == models.TransformChanged {
			kind = models.TransformChanged
		}
		if err := lakes.Queue(ctx, made, by, kind, &now); err != nil {
			return err
		}
	}

	return model.Update(ctx, schedule, db.Values{"round": now, "round_at": date.Now(ctx), "updated_at": tenant.SameMoment})
}

// tick begins the rounds whose time has come. A time that was missed many times is caught up once, and
// a round does not begin while the last one is not over.
func tick(ctx context.Context) error {
	now := date.Now(ctx)
	due, err := tenant.Unscoped[models.TransformSchedule]("the times are of the whole installation, and each one is done in its organization").
		Where("next_at", "<=", now).OrderBy("next_at").Limit(1000).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range due {
		if err := tickOne(ctx, &due[i], now); ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func tickOne(ctx context.Context, schedule *models.TransformSchedule, now time.Time) error {
	ctx, err := within(ctx, schedule.OrganizationID)
	if err != nil {
		return err
	}
	var following *time.Time
	if schedule.Rhythm != nil {
		next, err := schedule.Rhythm.V.Next(now)
		if err != nil {
			tenant.Unreadable(ctx, "rhythm", schedule.ID, err)
		} else {
			following = &next
		}
	}
	// Whoever changes it first is who begins.
	count, err := tenant.Query[models.TransformSchedule](ctx).WhereEq("id", schedule.ID).WhereEq("next_at", schedule.NextAt).Update(ctx, db.Values{"next_at": following})
	if err != nil || count == 0 {
		return err
	}
	schedule.NextAt = following
	err = startRound(ctx, schedule, nil, func(*models.Transform) error { return nil })
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.TransformRunning {
		slog.InfoContext(ctx, "A round of generated tables did not begin, because the last one is not over.", "schedule", schedule.ULID)

		return nil
	}

	return err
}

// withoutOrigin tells whether a run would make a table of rows from before, because one that it reads
// was not made in the same round.
func withoutOrigin(ctx context.Context, run *models.TransformRun) (bool, error) {
	if run.Round == nil {
		return false, nil
	}
	made, err := tenant.Query[models.Transform](ctx).WhereEq("id", run.TransformID).First(ctx)
	if err != nil || len(made.Reads.V) == 0 {
		return false, err
	}
	origins, err := tenant.Query[models.Transform](ctx).WhereEq("data_source_id", made.DataSourceID).WhereIn("name", made.Reads.V).Pluck[int64](ctx, "id")
	if err != nil || len(origins) == 0 {
		return false, err
	}

	return tenant.Query[models.TransformRun](ctx).WhereEq("round", *run.Round).WhereIn("transform_id", origins).
		WhereIn("status", []string{models.TransformFailed, models.TransformCancelled}).Exists(ctx)
}

// Lasts tells how the last round of each schedule went.
func Lasts(ctx context.Context, schedules []models.TransformSchedule) (map[int64]*models.TransformRound, error) {
	var rounds []string
	for i := range schedules {
		if schedules[i].Round != nil {
			rounds = append(rounds, *schedules[i].Round)
		}
	}
	runs, err := tenant.Query[models.TransformRun](ctx).WhereIn("round", rounds).Get(ctx)
	if err != nil {
		return nil, err
	}
	lasts := map[int64]*models.TransformRound{}
	for i := range schedules {
		if schedules[i].Round == nil {
			continue
		}
		last := &models.TransformRound{At: api.Time(schedules[i].RoundAt)}
		for j := range runs {
			switch run := &runs[j]; {
			case *run.Round != *schedules[i].Round:
			case run.Status == models.TransformPublished:
				last.Made++
			case slices.Contains(lakes.OpenRuns, run.Status):
				last.Open++
			default:
				last.Failed++
			}
		}
		lasts[schedules[i].ID] = last
	}

	return lasts, nil
}
