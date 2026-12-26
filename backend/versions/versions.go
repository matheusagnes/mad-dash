// Package versions keeps each model and each widget as it was every time somebody saved it.
package versions

import (
	"context"
	"encoding/json/v2"

	"go.laravel.com/model"

	"app/engine/modelcode"
	"app/models"
	"app/tenant"
)

// Of reads the versions of a model or of a widget.
func Of(ctx context.Context, kind models.Kind, id int64) *model.Builder[models.ContentVersion] {
	return tenant.Query[models.ContentVersion](ctx).WhereEq("subject_type", kind).WhereEq("subject_id", id)
}

// Add stores the next version. It goes after the change itself, in its transaction: the row
// that changed makes the ones who save it at the same time wait for each other.
func Add(ctx context.Context, version *models.ContentVersion, changes []modelcode.Change) error {
	if changes == nil {
		changes = []modelcode.Change{}
	}
	written, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	last, err := Of(ctx, version.SubjectType, version.SubjectID).Max[*int64](ctx, "version")
	if err != nil {
		return err
	}
	version.Version, version.Changes, version.CreatedBy = 1, string(written), tenant.Author(ctx)
	if last != nil {
		version.Version = *last + 1
	}

	return tenant.Create(ctx, version)
}
