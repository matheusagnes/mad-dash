package appearance

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// unusedLasts is how long a file that nothing uses stays: somebody may still have the form open.
const unusedLasts = 24 * time.Hour

// placed finds the pictures in the JSON of a layout, also the ones of PostgreSQL, with spaces.
var placed = regexp.MustCompile(`"picture":\s*"([0-9a-z]{26})"`)

// PrunePictures deletes the pictures of the organization that nothing uses any more, not even in
// the trash.
func PrunePictures(ctx context.Context) (int64, error) {
	logos, err := unused(ctx, models.ForLetterhead).
		WhereNotIn("id", tenant.WithTrash[models.Letterhead](ctx).WhereNotNull("logo_id").Select("logo_id")).Delete(ctx)
	if err != nil {
		return 0, err
	}
	cards, err := pruneCards(ctx)

	return logos + cards, err
}

// unused are the files of a purpose that are old enough to go, if nothing has them.
func unused(ctx context.Context, purpose string) *model.Builder[models.Attachment] {
	return tenant.Query[models.Attachment](ctx).WhereEq("purpose", purpose).
		Where("updated_at", "<", date.Now(ctx).Add(-unusedLasts))
}

// pruneCards looks for the pictures in the draft of each dashboard, and in everything that was
// published some day.
func pruneCards(ctx context.Context) (int64, error) {
	old := func() *model.Builder[models.Attachment] { return unused(ctx, models.ForCard) }
	ulids, err := old().Pluck[string](ctx, "ulid")
	if err != nil {
		return 0, err
	}
	left := map[string]bool{}
	for _, ulid := range ulids {
		left[ulid] = true
	}
	keep := func(layout string) {
		for _, found := range placed.FindAllStringSubmatch(layout, -1) {
			delete(left, found[1])
		}
	}
	if len(left) == 0 {
		return 0, nil
	}
	for boards, err := range tenant.WithTrash[models.Dashboard](ctx).ChunkByID(ctx, 50) {
		if err != nil {
			return 0, err
		}
		ids := make([]int64, len(boards))
		for i, board := range boards {
			keep(board.Layout)
			ids[i] = board.ID
		}
		for versions, err := range model.Query[models.DashboardVersion]().WhereIn("dashboard_id", ids).ChunkByID(ctx, 50) {
			if err != nil {
				return 0, err
			}
			for _, version := range versions {
				keep(version.Snapshot)
			}
		}
	}
	if len(left) == 0 {
		return 0, nil
	}

	return old().WhereIn("ulid", slices.Collect(maps.Keys(left))).Delete(ctx)
}

// PruneAll does it in every organization.
func PruneAll(ctx context.Context) (total int64, err error) {
	for organization, err := range model.Query[models.Organization]().LazyByID(ctx, 100) {
		if err != nil {
			return total, err
		}
		gone, err := PrunePictures(tenant.WithOrganization(ctx, &organization))
		if total += gone; err != nil {
			return total, err
		}
	}

	return total, nil
}
