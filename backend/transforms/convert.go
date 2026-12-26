package transforms

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
)

// Convert makes a table with the rows of a model, one column for each of its fields. The model still
// reads what it read, until ReadBy.
func Convert(ctx context.Context, source *models.DataSource, dataset *models.Dataset, name, label string, labels []string) (*models.Transform, error) {
	opened, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	sql, err := sqlgen.Flat(opened, source.Engine)
	switch {
	case errors.Is(err, sqlgen.ErrFlatParams):
		return nil, refused("datasetUlid", "model_params", "This model asks for values, and a table has none.")
	case errors.Is(err, sqlgen.ErrFlatRepeats), errors.Is(err, sqlgen.ErrFlatChooses):
		return nil, refused("datasetUlid", "model_joins", "A join of this model repeats rows or takes some away, and the numbers of one table would be others.")
	case errors.Is(err, sqlgen.ErrFlatEmpty):
		return nil, refused("datasetUlid", "model_empty", "This model reads no column.")
	case err != nil:
		return nil, err
	}

	return Create(ctx, source, &Wish{Name: name, Label: label, Description: dataset.Description, SQL: &sql, Mode: models.TransformWhole, Tags: labels, Converts: dataset})
}

// ReadBy makes the model that a table was written from read the table. Its fields and metrics keep their
// names, so what uses them goes on, and the version from before can be restored.
func ReadBy(ctx context.Context, may *permissions.Permissions, source *models.DataSource, made *models.Transform) (*models.Dataset, error) {
	refuse := func(reason, message string) (*models.Dataset, error) {
		return nil, api.Fail(http.StatusConflict, api.TransformInvalid, message, map[string]string{"field": "converts", "reason": reason})
	}
	if made.ConvertsID == nil {
		return refuse("model_gone", "This table was not written from a model that is still there.")
	}
	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *made.ConvertsID).First(ctx)
	if db.IsNotFound(err) {
		return refuse("model_gone", "This table was not written from a model that is still there.")
	}
	if err != nil {
		return nil, err
	}
	if err := may.MustEditContent(permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}); err != nil {
		return nil, err
	}
	table, err := tableOf(ctx, made)
	if err != nil {
		return nil, err
	}
	if table.PublishedAt == nil || table.Fields == nil {
		return refuse("empty", "Wait for the table to have its rows.")
	}
	if made.ConvertsHash == nil || dataset.DefinitionHash != *made.ConvertsHash {
		return refuse("model_changed", "The model changed after this table was written from it.")
	}
	opened, err := semantic.Open(&dataset)
	if err != nil {
		return nil, err
	}
	definition := opened.Definition()
	for _, field := range definition.Fields {
		if field.Expression == "" && !slices.ContainsFunc(table.Fields.V, func(there lake.Field) bool { return there.Name == field.Name }) {
			return refuse("model_changed", "The table has no column with the name of a field of the model.")
		}
	}
	edited := dataset
	if err := semantic.DefineFrom(&edited, sqlgen.Reading(definition, made.Name), source.Engine); err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := semantic.Save(ctx, &dataset, &edited); err != nil {
			return err
		}

		return model.Update(ctx, made, db.Values{"converts_id": nil, "converts_hash": nil})
	})

	return &dataset, err
}
