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
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/versions"
)

// ErrUnreadable is what whoever asks about one model hears when it cannot be read. The
// reason is for the log.
var ErrUnreadable = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "What is stored of this model cannot be read.")

// Open reads a stored model.
func Open(dataset *models.Dataset) (*sqlgen.Model, error) {
	stored, err := ordered.Decode([]byte(dataset.Definition))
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
	written, err := ordered.Decode(definition)
	if err != nil {
		return err
	}
	dataset.Definition = string(definition)
	dataset.DefinitionHash, err = ordered.Hash(written)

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

// MayAsk refuses a definition that the grants of the connection do not let the member write. Before
// is the model that they change, or nil: the SQL that somebody else wrote in it may stay.
func MayAsk(ctx context.Context, dataset, before *models.Dataset) error {
	written, err := statement(dataset)
	if err != nil {
		return err
	}
	if before != nil {
		if had, err := statement(before); err == nil && had == written {
			written = ""
		}
	}

	return permissions.MayAsk(ctx, dataset.DataSourceID, written != "")
}

// statement is the SQL of a model, or empty for one made of tables.
func statement(dataset *models.Dataset) (string, error) {
	stored, err := ordered.Decode([]byte(dataset.Definition))
	if err != nil {
		return "", err
	}
	definition, err := enginemodel.Parse(stored)
	if err != nil || !definition.IsSQL() {
		return "", err
	}

	return definition.SQL, nil
}

func insert(ctx context.Context, dataset *models.Dataset) error {
	dataset.Version, dataset.CreatedBy, dataset.OwnerID = 1, tenant.Author(ctx), tenant.Author(ctx)
	if err := MayAsk(ctx, dataset, nil); err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Create(ctx, dataset); err != nil {
			return err
		}

		return versions.Add(ctx, versionOf(dataset), nil)
	})
}

func versionOf(dataset *models.Dataset) *models.ContentVersion {
	return &models.ContentVersion{
		SubjectType: models.DatasetKind, SubjectID: dataset.ID, Name: dataset.Name, Description: dataset.Description, Body: dataset.Definition,
	}
}

// compare says which parts of a model are not the same. What cannot be read has no parts.
func compare(ctx context.Context, before, after *models.Dataset) []modelcode.Change {
	var files [2]modelcode.File
	for i, dataset := range []*models.Dataset{before, after} {
		files[i] = modelcode.File{Name: dataset.Name}
		if dataset.Description != nil {
			files[i].Description = *dataset.Description
		}
		stored, err := ordered.Decode([]byte(dataset.Definition))
		if err == nil {
			files[i].Definition, err = enginemodel.Parse(stored)
		}
		if err != nil {
			tenant.Unreadable(ctx, "model", dataset.ID, err)
		}
	}

	return modelcode.Compare(&files[0], &files[1])
}

// Save writes what is different in edited. A new definition makes a new version, takes the
// badge of verified away, and forgets the copy of the rows, which has the old columns.
func Save(ctx context.Context, dataset, edited *models.Dataset) error {
	return save(ctx, dataset, edited, nil)
}

// Restore is Save for what a model was in a version.
func Restore(ctx context.Context, dataset, edited *models.Dataset, version int64) error {
	return save(ctx, dataset, edited, &version)
}

func save(ctx context.Context, dataset, edited *models.Dataset, restored *int64) error {
	changes := compare(ctx, dataset, edited)
	if edited.DefinitionHash != dataset.DefinitionHash {
		if err := MayAsk(ctx, edited, dataset); err != nil {
			return err
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		values := db.Values{
			"name": edited.Name, "description": edited.Description, "collection_id": edited.CollectionID,
			"owner_id": edited.OwnerID, "search_field": edited.SearchField, "status": edited.Status, "materialization": edited.Materialization, "definition": edited.Definition,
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
			if err := revokeMetrics(ctx, dataset); err != nil {
				return err
			}
		}

		unused = unused || dataset.Materialization != nil
		if err := model.Update(ctx, dataset, values); err != nil {
			return err
		}
		if changes != nil {
			version := versionOf(dataset)
			version.RestoredFrom = restored
			if err := versions.Add(ctx, version, changes); err != nil {
				return err
			}
		}
		if !unused {
			return nil
		}

		return sweepLater(ctx)
	})
}

// revokeMetrics takes the badges of the metrics away: any part of a model can change a number.
func revokeMetrics(ctx context.Context, dataset *models.Dataset) error {
	trusted, err := tenant.Query[models.MetricDetails](ctx).WhereEq("dataset_id", dataset.ID).
		WhereNotNull("verified_at").WhereNull("verification_revoked_at").Get(ctx)
	if err != nil {
		return err
	}
	for i := range trusted {
		badge, err := content.Revoke(ctx, models.MetricKind, trusted[i].ID, trusted[i].Verification, "model_changed")
		if err != nil {
			return err
		}
		if err := model.Update(ctx, &trusted[i], badge); err != nil {
			return err
		}
	}

	return nil
}

// Move makes a model read another connection. Its copies have the rows of the one before.
func Move(ctx context.Context, dataset *models.Dataset, source int64) error {
	forgotten, err := withoutCopy(dataset)
	if err != nil {
		tenant.Unreadable(ctx, "materialization", dataset.ID, err)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := forgetRollups(ctx, dataset); err != nil {
			return err
		}
		values, err := content.Revoke(ctx, models.DatasetKind, dataset.ID, dataset.Verification, "model_changed")
		if err != nil {
			return err
		}
		if values == nil {
			values = db.Values{}
		}
		values["data_source_id"], values["materialization"], values["version"] = source, forgotten, db.Raw("version + 1")
		if err := model.Update(ctx, dataset, values); err != nil {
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
