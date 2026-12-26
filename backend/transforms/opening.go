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
// It is for the rows that made was read with: when others came since, or are coming, whoever asked has
// to look again. Another query, another column or a new rule for the rows of an origin closes it.
func Open(ctx context.Context, made *models.Transform) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		now, err := tenant.Query[models.Transform](ctx).WhereEq("id", made.ID).First(ctx)
		if err != nil {
			return err
		}
		table, err := tableOf(ctx, &now)
		if err != nil {
			return err
		}
		if now.Within != made.Within {
			return cannotOpen("changed", "The table changed a moment ago. Look at it again before you open it.")
		}
		if table.PublishedAt == nil || table.Origins == nil || now.Within == "" {
			return cannotOpen("empty", "Make the table first, to see what is going to be shown.")
		}
		sources, err := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", table.Origins.V).OrderBy("id").Get(ctx)
		if err != nil {
			return err
		}
		opening := models.LakeOpening{Within: now.Within, Origins: []models.LakeOpenedOrigin{}, By: tenant.Author(ctx), At: date.Now(ctx)}
		names := []string{}
		for i := range sources {
			opening.Origins = append(opening.Origins, models.LakeOpenedOrigin{ID: sources[i].ID, Rules: sources[i].RowSecurityEnabled})
			names = append(names, sources[i].Name)
		}

		return audit.Change(ctx, models.TransformOpened, audit.OfTransform(&now), audit.Details{"table": now.Name, "origins": names}, func(ctx context.Context) error {
			return model.Update(ctx, table, db.Values{"opened": new(db.NewJSON(opening))})
		})
	})
}

func cannotOpen(reason, message string) error {
	return api.Fail(http.StatusConflict, api.TransformInvalid, message, map[string]string{"field": "opening", "reason": reason})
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

// change is before other rows are in the table. It closes one that was opened for the rows of before,
// and until the new ones are there nobody knows what it has, so nobody opens it. It gives what the
// table had, for when the new rows do not get in.
func (j *job) change(within string) (before string, err error) {
	before = j.made.Within
	if before == within {
		return before, nil
	}

	return before, db.Transaction(j.ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Somebody may have opened it since the run began.
		table, err := tableOf(ctx, j.made)
		if err != nil {
			return err
		}
		if table.Opened != nil && table.Opened.V.Within != within {
			if err := closeTable(ctx, j.made, table, audit.Details{"table": j.made.Name, "changed": true}); err != nil {
				return err
			}
		}

		return j.has(ctx, "")
	})
}

// has says which rows are in the table, or that nobody knows.
func (j *job) has(ctx context.Context, within string) error {
	return model.Update(ctx, j.made, db.Values{"within": within, "updated_at": tenant.SameMoment})
}

// Ruled are the transforms whose tables have rows of a data source with rules for them, by their ids.
func Ruled(ctx context.Context, all []models.Transform) (map[int64]bool, error) {
	sources, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("row_security_enabled", true).Pluck[int64](ctx, "id")
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	tables, err := tenant.Query[models.LakeTable](ctx).WhereEq("generated", true).Get(ctx)
	if err != nil {
		return nil, err
	}
	ruled := map[int64]bool{}
	for i := range tables {
		for j := range all {
			if all[j].LakeTableID != nil && *all[j].LakeTableID == tables[i].ID {
				ruled[all[j].ID] = slices.ContainsFunc(tables[i].From(), func(origin int64) bool { return slices.Contains(sources, origin) })
			}
		}
	}

	return ruled, nil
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
