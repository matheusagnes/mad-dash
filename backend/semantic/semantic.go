// Package semantic keeps the models of an organization: it writes them, checked, and opens
// them to answer questions.
package semantic

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/content"
	enginemodel "app/engine/model"
	"app/engine/phpjson"
	"app/engine/sqlgen"
	"app/models"
	"app/tenant"
)

// ErrUnreadable is what whoever asks about one model hears when it cannot be read. The
// reason is for the log.
var ErrUnreadable = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "What is stored of this model cannot be read.")

// Open reads a stored model.
func Open(dataset *models.Dataset) (*sqlgen.Model, error) {
	stored, err := phpjson.Decode([]byte(dataset.Definition))
	if err != nil {
		return nil, errors.Join(ErrUnreadable, fmt.Errorf("the model %d: %w", dataset.ID, err))
	}
	definition, err := enginemodel.Parse(stored)
	if err != nil {
		return nil, err
	}

	return sqlgen.Prepare(definition)
}

// Define puts in dataset a definition that somebody sent, after checking that every field
// and metric of it can be used in the database.
func Define(dataset *models.Dataset, value any, engine string) error {
	checked, err := sqlgen.Parse(value, engine)
	if err != nil {
		return err
	}

	return store(dataset, checked.Definition())
}

// Unsaved is a model that somebody only wants to try.
func Unsaved(source *models.DataSource, name string, definition enginemodel.Definition) (*models.Dataset, error) {
	dataset := &models.Dataset{Name: name, DataSourceID: source.ID, Version: 1}

	return dataset, store(dataset, definition)
}

// DefineFrom is Define for a definition that the application wrote.
func DefineFrom(dataset *models.Dataset, definition enginemodel.Definition, engine string) error {
	checked, err := sqlgen.Accept(definition, engine)
	if err != nil {
		return err
	}

	return store(dataset, checked.Definition())
}

// store takes a definition that was checked.
func store(dataset *models.Dataset, checked enginemodel.Definition) error {
	definition, err := json.Marshal(checked)
	if err != nil {
		return err
	}
	written, err := phpjson.Decode(definition)
	if err != nil {
		return err
	}
	dataset.Definition = string(definition)
	dataset.DefinitionHash, err = phpjson.Hash(written)

	return err
}

// Create stores a new model. Its address comes from the name and stays when the name
// changes. It is a draft when it does not say what it is.
func Create(ctx context.Context, dataset *models.Dataset) error {
	dataset.Status = cmp.Or(dataset.Status, "draft")

	return tenant.CreateWithSlug(ctx, "datasets", dataset.Name, "dataset", func(ctx context.Context, slug string) error {
		dataset.Slug = slug

		return insert(ctx, dataset)
	})
}

func insert(ctx context.Context, dataset *models.Dataset) error {
	dataset.Version, dataset.CreatedBy = 1, tenant.Author(ctx)

	return tenant.Create(ctx, dataset)
}

// Save writes what is different in edited. A new definition makes a new version, takes the
// badge of verified away, and forgets the copy of the rows, which has the old columns.
func Save(ctx context.Context, dataset, edited *models.Dataset) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		values := db.Values{
			"name": edited.Name, "description": edited.Description, "collection_id": edited.CollectionID,
			"status": edited.Status, "materialization": edited.Materialization, "definition": edited.Definition,
		}
		unused := false // a table of the model
		if edited.DefinitionHash != dataset.DefinitionHash {
			var err error
			if values["materialization"], err = withoutCopy(edited); err != nil {
				return err
			}
			if unused, err = forgetRollups(ctx, dataset); err != nil {
				return err
			}
			values["definition_hash"] = edited.DefinitionHash
			values["version"] = db.Raw("version + 1")

			badge, err := content.Revoke(ctx, models.DatasetKind, dataset.ID, dataset.Verification, "model_changed")
			if err != nil {
				return err
			}
			maps.Copy(values, badge)
		}

		unused = unused || dataset.Materialization != nil
		if err := model.Update(ctx, dataset, values); err != nil || !unused {
			return err
		}

		return sweepLater(ctx)
	})
}

// Delete moves a model to the trash. Its copy does not come back with it: the rows of a
// customer do not stay after somebody deleted them.
func Delete(ctx context.Context, dataset *models.Dataset) error {
	forgotten, err := withoutCopy(dataset)
	if err != nil {
		tenant.Unreadable(ctx, "materialization", dataset.ID, err)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := forgetRollups(ctx, dataset); err != nil {
			return err
		}
		if err := model.Update(ctx, dataset, db.Values{
			"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx), "materialization": forgotten,
		}); err != nil {
			return err
		}

		return sweepLater(ctx)
	})
}

func withoutCopy(dataset *models.Dataset) (*string, error) {
	if dataset.Materialization == nil {
		return nil, nil
	}
	copied, err := dataset.Copy()
	if err != nil {
		return nil, err
	}

	return copied.Forgotten().Stored()
}
