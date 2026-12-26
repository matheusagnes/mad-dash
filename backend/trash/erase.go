package trash

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/content"
	"app/engine/failure"
	"app/models"
	"app/services"
	"app/tenant"
)

// Erase deletes the item for good, and what cannot live without it: the models and widgets
// of a data source, the versions of a dashboard, the alerts of a widget.
func Erase(ctx context.Context, item *Item) error {
	if err := erase(ctx, item); err != nil {
		return err
	}

	return content.Sweep(ctx)
}

func erase(ctx context.Context, item *Item) error {
	k, err := named(item.Kind)
	if err != nil {
		return err
	}
	var source *models.DataSource
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := k.hold(ctx, item); err != nil {
			return err
		}
		notes, err := describe(ctx, item.Kind, []Item{*item}, false)
		if err != nil {
			return err
		}
		if why := keeper(notes[item.ID]); why != nil {
			return api.Fail(http.StatusConflict, api.TrashPurgeBlocked, "This is still in use, and cannot be erased yet.",
				failure.Details("reason", why.Key, "count", why.Count))
		}
		if item.Kind == "datasource" {
			if source, err = widgetsOut(ctx, item.ID); err != nil {
				return err
			}
		}
		if item.Kind == "widget" {
			// Nothing else knows who could see the card, and so who may read them.
			if _, err := tenant.Query[models.Comment](ctx).WhereEq("about", item.ULID).Delete(ctx); err != nil {
				return err
			}
		}
		if _, err := k.row(ctx, item).Delete(ctx); err != nil {
			return err
		}

		return k.changed(ctx)
	})
	if err != nil {
		return err
	}
	// Only now, because a file does not come back when a transaction fails.
	services.From(ctx).Databases.Sweep(ctx)
	if source == nil {
		return nil
	}

	return services.From(ctx).Databases.RemoveUpload(ctx, source)
}

// widgetsOut takes the widgets that go with a data source out of the drafts, or nobody
// could publish them again.
func widgetsOut(ctx context.Context, id int64) (*models.DataSource, error) {
	source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}
	widgets, err := tenant.WithTrash[models.Widget](ctx).WhereEq("data_source_id", id).Pluck[string](ctx, "ulid")
	if err != nil {
		return nil, err
	}
	if _, err := tenant.Query[models.Comment](ctx).WhereIn("about", widgets).Delete(ctx); err != nil {
		return nil, err
	}
	for _, ulid := range widgets {
		if err := boards.TakeOut(ctx, ulid, nil); err != nil {
			return nil, err
		}
	}

	return &source, nil
}

// Prune erases what was deleted before a moment, in every organization, and counts it by
// kind. With dry it only counts.
func Prune(ctx context.Context, before time.Time, dry bool) (map[string]int, error) {
	organizations, err := model.Query[models.Organization]().OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	erased := map[string]int{}
	var failed error
	for i := range organizations {
		ctx := tenant.WithOrganization(ctx, &organizations[i])
		// One that fails does not keep the others.
		if err := prune(ctx, before, dry, erased); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the trash of the organization %d: %w", organizations[i].ID, err))
		}
	}

	return erased, failed
}

func prune(ctx context.Context, before time.Time, dry bool, erased map[string]int) error {
	var failed error
	total := 0
	for i := range kinds {
		k := &kinds[i]
		expired, err := k.items(ctx, nil).Where("t.deleted_at", "<", before).OrderBy("t.deleted_at").Get[Item](ctx)
		if err != nil {
			return err
		}
		if len(expired) == 0 {
			continue
		}
		notes, err := describe(ctx, k.name, expired, false)
		if err != nil {
			return err
		}
		for j := range expired {
			item := &expired[j]
			if Kept(notes[item.ID]) {
				continue
			}
			if !dry {
				if err := erase(ctx, item); err != nil && !db.IsNotFound(err) {
					failed = errors.Join(failed, fmt.Errorf("%s %s: %w", item.Kind, item.ULID, err))

					continue
				}
			}
			erased[k.name]++
			total++
		}
	}
	if total > 0 && !dry {
		failed = errors.Join(failed, content.Sweep(ctx))
	}

	return failed
}
