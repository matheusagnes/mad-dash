package semantic

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/str"

	"app/api"
	"app/engine/modelcode"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Code is the models of an organization as files, as far as one member may see them.
type Code struct {
	compared modelcode.Organization
	sources  map[string]int64 // by the slug they have in the files
	stored   map[string]*models.Dataset
	// Unreadable are the slugs of the models that cannot be written to a file.
	Unreadable []string
}

func ReadCode(ctx context.Context, may *permissions.Permissions) (*Code, error) {
	code := &Code{
		compared: modelcode.Organization{Models: map[string]*modelcode.File{}},
		sources:  map[string]int64{},
		stored:   map[string]*models.Dataset{},
	}

	// A connection has no slug of its own. The one it gets here does not depend on who asks.
	connections, err := tenant.WithTrash[models.DataSource](ctx).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	slugs := map[int64]string{}
	for _, source := range connections {
		base := str.Slug(str.ASCII(source.Name))
		if base == "" {
			base = "connection"
		}
		slug := base
		for i := 2; code.sources[slug] != 0; i++ {
			slug = fmt.Sprintf("%s-%d", base, i)
		}
		slugs[source.ID], code.sources[slug] = slug, source.ID
		if may.See(models.DataSourceSubject, source.ID) {
			code.compared.Sources = append(code.compared.Sources, modelcode.Source{
				Slug: slug, Name: source.Name, Engine: source.Engine, Trashed: source.DeletedAt != nil,
			})
		}
	}
	folders, err := tenant.WithTrash[models.Collection](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	folderSlugs := map[int64]string{}
	for _, folder := range folders {
		folderSlugs[folder.ID] = folder.Slug
		if folder.DeletedAt != nil {
			code.compared.TrashedFolders = append(code.compared.TrashedFolders, folder.Slug)
		}
	}

	lake, err := rowaccess.LakeOfOthers(ctx)
	if err != nil {
		return nil, err
	}
	var rows map[int64]*sqlgen.RowScope
	if lake != nil {
		if rows, err = rowaccess.Known(ctx, *lake); err != nil {
			return nil, err
		}
	}
	forOthers := func(dataset *models.Dataset) bool {
		known := rows[dataset.DataSourceID]
		if known == nil {
			return false
		}
		closed, _ := conceals(known, dataset) // so is one that cannot be read

		return closed
	}

	datasets, err := tenant.WithTrash[models.Dataset](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range datasets {
		dataset := &datasets[i]
		switch {
		case !may.SeeContent(permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}), forOthers(dataset):
			code.compared.Hidden = append(code.compared.Hidden, dataset.Slug)
		case dataset.DeletedAt != nil:
			code.compared.Trashed = append(code.compared.Trashed, dataset.Slug)
		default:
			file, err := fileOf(dataset)
			if err != nil {
				tenant.Unreadable(ctx, "model", dataset.ID, err)
				code.Unreadable = append(code.Unreadable, dataset.Slug)

				continue
			}
			file.Source = slugs[dataset.DataSourceID]
			if dataset.CollectionID != nil {
				file.Collection = folderSlugs[*dataset.CollectionID]
			}
			code.compared.Models[dataset.Slug], code.stored[dataset.Slug] = file, dataset
		}
	}

	slices.Sort(code.Unreadable)
	code.compared.Unreadable = code.Unreadable

	return code, nil
}

func fileOf(dataset *models.Dataset) (*modelcode.File, error) {
	opened, err := Open(dataset)
	if err != nil {
		return nil, err
	}
	file := &modelcode.File{Model: dataset.Slug, Name: dataset.Name, Status: dataset.Status, Definition: opened.Definition()}
	if dataset.Description != nil {
		file.Description = *dataset.Description
	}
	file.Materialization, err = copying(dataset)

	return file, err
}

// copying is what somebody chose about the copy of a model, or nil for none.
func copying(dataset *models.Dataset) (*modelcode.Materialization, error) {
	copied, err := dataset.Copy()
	if err != nil || copied.Mode != "table" || copied.Schedule == nil {
		return nil, err
	}

	return &modelcode.Materialization{Mode: copied.Mode, Schedule: *copied.Schedule}, nil
}

// Files writes the models, or only some of them. What a team wrote at the top of the files
// in existing is kept.
func (c *Code) Files(only []string, existing modelcode.Files) (modelcode.Files, error) {
	if len(only) == 0 {
		return modelcode.Write(slices.Collect(maps.Values(c.compared.Models)), existing)
	}
	var chosen []*modelcode.File
	for _, slug := range slices.Compact(slices.Sorted(slices.Values(only))) {
		file := c.compared.Models[slug]
		if file == nil {
			return nil, fmt.Errorf("there is no model %q", slug)
		}
		chosen = append(chosen, file)
	}

	return modelcode.Write(chosen, existing)
}

// Plan tells what applying the files would do.
func (c *Code) Plan(files modelcode.Files, prune bool) (*modelcode.Plan, error) {
	return modelcode.NewPlan(files, c.compared, prune)
}

// Apply does what a plan of this code says, all of it or nothing.
func (c *Code) Apply(ctx context.Context, plan *modelcode.Plan) error {
	if err := plan.Refusal(); err != nil {
		return err
	}

	err := db.Transaction(ctx, func(ctx context.Context) error {
		for _, entry := range plan.Entries {
			var err error
			switch entry.Status {
			case modelcode.Created, modelcode.Updated:
				err = c.save(ctx, entry.File)
			case modelcode.Removed:
				err = Delete(ctx, c.stored[entry.Model])
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
	if db.IsUniqueViolation(err) {
		return api.Fail(http.StatusConflict, api.VersionConflict, "Somebody else created one of these models or collections in the meantime. Try again.")
	}

	return err
}

func (c *Code) save(ctx context.Context, file *modelcode.File) error {
	stored := c.stored[file.Model]
	edited := models.Dataset{Slug: file.Model, DataSourceID: c.sources[file.Source]}
	if stored != nil {
		edited = *stored
	}
	edited.Name, edited.Status = file.Name, file.Status
	edited.Description, edited.CollectionID = nil, nil
	if file.Description != "" {
		edited.Description = &file.Description
	}
	if file.Collection != "" {
		folder, err := folder(ctx, file.Collection)
		if err != nil {
			return err
		}
		edited.CollectionID = &folder.ID
	}
	if err := store(&edited, file.Definition); err != nil {
		return err
	}
	if err := choose(&edited, file.Materialization); err != nil {
		return err
	}
	if stored == nil {
		return insert(ctx, &edited)
	}

	return Save(ctx, stored, &edited)
}

// choose changes how a model is copied. What is known of the copy it has stays, unless it
// is not to have one.
func choose(dataset *models.Dataset, chosen *modelcode.Materialization) error {
	now, err := copying(dataset)
	if err != nil || reflect.DeepEqual(now, chosen) {
		return err
	}
	copied, err := dataset.Copy()
	if err != nil {
		return err
	}
	if now == nil || chosen == nil {
		copied = copied.Forgotten()
	}
	copied.Mode, copied.Schedule = "off", nil
	if chosen != nil {
		copied.Mode, copied.Schedule = chosen.Mode, &chosen.Schedule
	}
	dataset.Materialization, err = copied.Stored()

	return err
}

// folder finds a collection by its slug, or creates it: a file may name one that only
// exists where it was written.
func folder(ctx context.Context, slug string) (*models.Collection, error) {
	collection, err := tenant.WithTrash[models.Collection](ctx).WhereEq("slug", slug).First(ctx)
	if db.IsNotFound(err) {
		collection = models.Collection{Name: str.Headline(slug), Slug: slug, CreatedBy: tenant.Author(ctx)}
		err = tenant.Create(ctx, &collection)
	}

	return &collection, err
}
