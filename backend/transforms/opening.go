package transforms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/content"
	"app/models"
	"app/tenant"
)

// rowsWithin names what the rows of a run are made of: the question, the columns, and the same of every
// generated table that it read. A decision about who sees the table is for these rows and no other.
func rowsWithin(ctx context.Context, found *models.TransformFound, tables []string) (string, error) {
	made, err := tenant.Query[models.Transform](ctx).WhereIn("name", tables).OrderBy("name").Get(ctx)
	if err != nil {
		return "", err
	}
	about := []any{found.MadeOf}
	for _, column := range found.Columns {
		about = append(about, column.Name)
	}
	for i := range made {
		about = append(about, made[i].Name, made[i].Within)
	}
	text, err := json.Marshal(about)
	sum := sha256.Sum256(text)

	return hex.EncodeToString(sum[:]), err
}

// Open shows the table to everybody who sees the lake, although they do not see all that it is made of.
// It is for what there is now: another query, another column or a new rule for the rows of an origin
// closes it again.
func Open(ctx context.Context, made *models.Transform) error {
	table, err := tableOf(ctx, made)
	if err != nil {
		return err
	}
	if table.PublishedAt == nil || table.Origins == nil || made.Within == "" {
		return api.Fail(http.StatusConflict, api.TransformInvalid, "Make the table first, to see what is going to be shown.", map[string]string{"field": "opening", "reason": "empty"})
	}
	sources, err := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", table.Origins.V).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	opening := models.LakeOpening{Within: made.Within, Origins: []models.LakeOpenedOrigin{}, By: tenant.Author(ctx), At: date.Now(ctx)}
	names := []string{}
	for i := range sources {
		opening.Origins = append(opening.Origins, models.LakeOpenedOrigin{ID: sources[i].ID, Rules: sources[i].RowSecurityEnabled})
		names = append(names, sources[i].Name)
	}

	return audit.Change(ctx, models.TransformOpened, audit.OfTransform(made), audit.Details{"table": made.Name, "origins": names}, func(ctx context.Context) error {
		return model.Update(ctx, table, db.Values{"opened": new(db.NewJSON(opening))})
	})
}

func Close(ctx context.Context, made *models.Transform) error {
	table, err := tableOf(ctx, made)
	if err != nil || table.Opened == nil {
		return err
	}

	return closeTable(ctx, made, table, audit.Details{"table": made.Name})
}

func closeTable(ctx context.Context, made *models.Transform, table *models.LakeTable, details audit.Details) error {
	return audit.Change(ctx, models.TransformClosed, audit.OfTransform(made), details, func(ctx context.Context) error {
		return model.Update(ctx, table, db.Values{"opened": nil})
	})
}

func tableOf(ctx context.Context, made *models.Transform) (*models.LakeTable, error) {
	table, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", made.LakeTableID).First(ctx)

	return &table, err
}

// stillOpen closes a table before other rows than the ones that somebody opened are in it.
func (j *job) stillOpen(within string) error {
	if j.table.Opened == nil || j.table.Opened.V.Within == within {
		return nil
	}

	return closeTable(j.ctx, j.made, j.table, audit.Details{"table": j.made.Name, "changed": true})
}

// Openings are the decisions about the tables of some transforms, by the id of each transform.
func Openings(ctx context.Context, all []models.Transform) (map[int64]*models.TransformOpening, error) {
	var ids []int64
	for i := range all {
		if all[i].LakeTableID != nil {
			ids = append(ids, *all[i].LakeTableID)
		}
	}
	tables, err := tenant.Query[models.LakeTable](ctx).WhereIn("id", ids).WhereNotNull("opened").Get(ctx)
	if err != nil || len(tables) == 0 {
		return nil, err
	}
	sources, err := tenant.WithTrash[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	var by []*int64
	for i := range tables {
		by = append(by, tables[i].Opened.V.By)
	}
	people, err := content.People(ctx, by...)
	if err != nil {
		return nil, err
	}
	openings := map[int64]*models.TransformOpening{}
	for i := range tables {
		table := &tables[i]
		shown := &models.TransformOpening{At: api.Time(&table.Opened.V.At), Whole: true}
		if id := table.Opened.V.By; id != nil && people[*id] != nil {
			shown.By = &people[*id].Name
		}
		for _, origin := range table.From() {
			at := slices.IndexFunc(sources, func(source models.DataSource) bool { return source.ID == origin })
			shown.Whole = shown.Whole && at >= 0 && table.OpenTo(&sources[at])
		}
		for j := range all {
			if all[j].LakeTableID != nil && *all[j].LakeTableID == table.ID {
				openings[all[j].ID] = shown
			}
		}
	}

	return openings, nil
}
