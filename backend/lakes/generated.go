package lakes

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/engine/transform"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/tenant"
)

// Generate makes the row of a table that is not copied from anywhere: a transform fills it. It
// belongs in a transaction with the lock of the organization.
func Generate(ctx context.Context, home *models.DataSource, name, label string) (*models.LakeTable, error) {
	taken, err := tenant.Query[models.LakeTable](ctx).Pluck[string](ctx, "name")
	if err != nil {
		return nil, err
	}
	if slices.Contains(taken, name) {
		return nil, notGenerated("taken", "The lake already has a table with this name.")
	}
	if len(taken) >= mostTables {
		return nil, notGenerated("room", "The lake of this organization has no room for more tables.")
	}
	table := &models.LakeTable{
		DataSourceID: home.ID, SourceTable: name, Name: name, Label: label, Mode: models.LakeWhole, Generated: true, CreatedBy: tenant.Author(ctx),
		Columns: db.NewJSON([]lake.Column{}), Key: db.NewJSON([]string{}), Checks: db.NewJSON([]lake.Check{}),
	}

	return table, tenant.Create(ctx, table)
}

func notGenerated(reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.TransformInvalid, message, map[string]string{"field": "name", "reason": reason})
}

// Arrival is what a transform found, on its way to its table.
type Arrival struct {
	engine *lake.Client
	home   string
	run    string
	hide   *lake.Hider
	table  *models.LakeTable
	name   string
	sample [][]any

	file   *lake.File
	Fields []lake.Field
}

// Problem is why nothing arrived, for a person.
type Problem string

func (p Problem) Error() string { return string(p) }

const sampleOfGenerated = 200

// Expect prepares the place of a run. Another run may use the same name after a server stopped.
func Expect(ctx context.Context, home *models.DataSource, table *models.LakeTable, run string) (*Arrival, error) {
	engine, err := Must(ctx)
	if err != nil {
		return nil, err
	}
	organization := tenant.Organization(ctx).ULID
	used, err := engine.Size(organization)
	if err != nil {
		return nil, err
	}
	if used >= services.From(ctx).Settings.Lake.Space {
		return nil, noSpace
	}
	hide, err := hiderOf(ctx, home, table)
	if err != nil {
		return nil, err
	}

	return &Arrival{engine: engine, home: organization, run: run, hide: hide, table: table}, os.MkdirAll(engine.Arrivals(organization, run), 0o700)
}

// Columns decides how each column is kept. It comes once, before the rows.
func (a *Arrival) Columns(found []transport.Column) error {
	columns := make([]lake.Column, len(found))
	for i, one := range found {
		kind, ok := lake.TypeOf(transport.Lake, one.Type)
		if !ok {
			return Problem(api.TransformColumnType)
		}
		columns[i] = lake.Column{Name: one.Name, Native: one.Type, Type: kind}
		a.Fields = append(a.Fields, lake.Field{Name: one.Name, Type: kind})
	}
	a.sample = make([][]any, len(found))
	// Another name each time: a server that was thought dead may still be writing the last one.
	a.name = strings.ToLower(rand.Text()) + ".json.gz"
	var err error
	a.file, err = lake.Create(filepath.Join(a.engine.Arrivals(a.home, a.run), a.name), columns, a.hide)

	return err
}

func (a *Arrival) Add(row []any) error {
	if len(a.sample) > 0 && len(a.sample[0]) < sampleOfGenerated {
		for i := range row {
			a.sample[i] = append(a.sample[i], row[i])
		}
	}

	return a.file.Add(row)
}

// Done gives the files, and says of each column what it tells about a person. Personal are the
// columns of the tables that the rows came from which do, and Touches is for a query that used one
// of them: what it called something else is still what it was.
func (a *Arrival) Done(personal map[string]lake.Personal, touches lake.Personal) ([]string, error) {
	for i := range a.Fields {
		field := &a.Fields[i]
		field.Open = lake.Detect(field.Name, a.sample[i])
		if field.Open == "" {
			field.Open = personal[strings.ToLower(field.Name)]
		}
		if field.Open == "" && field.Type == lake.Text {
			field.Open = touches
		}
	}
	if a.file.Rows == 0 {
		return []string{}, nil
	}

	return []string{a.name}, a.file.Done()
}

// Discard is for a file that nobody will use. After Done it does nothing.
func (a *Arrival) Discard() {
	if a.file != nil {
		a.file.Discard()
	}
}

const noSpace = Problem(api.TransformNoSpace)

// PersonalOf is what the published columns of some tables say about people, by their names in small
// letters.
func PersonalOf(ctx context.Context, tables []string) (map[string]lake.Personal, error) {
	found, err := published(ctx)
	if err != nil {
		return nil, err
	}
	personal := map[string]lake.Personal{}
	for i := range found {
		if !slices.Contains(tables, found[i].Name) {
			continue
		}
		for _, field := range found[i].Fields.V {
			open := field.Open
			if column := columnOf(&found[i], field.Name); open == "" && column != nil && column.Treatment == lake.Keep {
				open = column.Personal
			}
			if open != "" {
				personal[strings.ToLower(field.Name)] = open
			}
		}
	}

	return personal, nil
}

// Put publishes the rows of a run in a generated table. Who may see it is decided before anybody
// can: a table that is only updated keeps the origins that it had.
func Put(ctx context.Context, table *models.LakeTable, delivery *lake.Delivery, origins []int64) (*lake.Receipt, error) {
	engine, err := Must(ctx)
	if err != nil {
		return nil, err
	}
	all, before := slices.Clone(origins), table.Origins
	if table.Origins != nil {
		all = append(all, table.Origins.V...)
		slices.Sort(all)
		all = slices.Compact(all)
	}
	if err := model.Update(ctx, table, db.Values{"origins": new(db.NewJSON(all))}); err != nil {
		return nil, err
	}
	delivery.Table = table.Name
	home := tenant.Organization(ctx).ULID
	receipt, err := engine.Deliver(ctx, home, delivery)
	if err != nil {
		return nil, err
	}
	if !receipt.Published { // a check holds it, and the table has the rows from before
		return receipt, model.Update(ctx, table, db.Values{"origins": before})
	}
	j := &job{ctx: ctx, table: table}
	values := db.Values{
		"rows": receipt.Rows, "bytes": receipt.Bytes, "published_at": date.Now(ctx), "fields": new(db.NewJSON(j.fields(delivery))),
		"key": db.NewJSON(delivery.Key),
	}
	if delivery.Mode == lake.ModeReplace {
		values["origins"] = new(db.NewJSON(origins))
	}
	if err := model.Update(ctx, table, values); err != nil {
		return nil, err
	}
	tell(ctx)

	return receipt, nil
}

// Scrap forgets the files of a run.
func Scrap(ctx context.Context, run string) error {
	if engine := services.From(ctx).Lake; engine != nil {
		return engine.Discard(tenant.Organization(ctx).ULID, run)
	}

	return nil
}

// Remove takes a generated table out of the lake, after its row.
func Remove(ctx context.Context, table *models.LakeTable) {
	if table.PublishedAt == nil {
		return
	}
	tell(ctx)
	engine, err := Must(ctx)
	if err == nil {
		err = engine.Drop(ctx, tenant.Organization(ctx).ULID, table.Name)
	}
	if err != nil {
		slog.WarnContext(ctx, "A table was not taken out of the lake. The next tidying does it.", "table", table.ULID, "error", err)
	}
}

// Queue leaves a run of a transform for when its turn comes. It belongs in a transaction with the
// lock of the organization. Round is of the ones that are asked for together, or nil.
func Queue(ctx context.Context, made *models.Transform, by *int64, kind string, round *string) error {
	open, err := tenant.Query[models.TransformRun](ctx).WhereEq("open_transform_id", made.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if open {
		return api.Fail(http.StatusConflict, api.TransformRunning, "This table is already being made.")
	}
	run := &models.TransformRun{TransformID: made.ID, Kind: kind, RequestedBy: by, Round: round, Status: models.TransformWaiting, OpenTransformID: &made.ID}
	if err := tenant.Create(ctx, run); err != nil {
		return err
	}

	return model.Update(ctx, made, db.Values{"last_run_id": run.ID, "updated_at": tenant.SameMoment})
}

// OpenRuns are the ones of transforms that are not over.
var OpenRuns = []string{models.TransformWaiting, models.TransformReading, models.TransformPublishing}

// stopTransforms ends every run, because any of them may have read what must go away, and gives their
// tables.
func stopTransforms(ctx context.Context) ([]int64, error) {
	runs, err := tenant.Query[models.TransformRun](ctx).WhereIn("status", OpenRuns).Get(ctx)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	of := make([]int64, len(runs))
	for i := range runs {
		if runs[i].Status == models.TransformPublishing {
			return nil, errPublishing
		}
		of[i] = runs[i].TransformID
	}
	for i := range runs {
		if err := StopRun(ctx, &runs[i]); err != nil {
			return nil, err
		}
	}

	return tenant.Query[models.Transform](ctx).WhereIn("id", of).WhereNotNull("lake_table_id").Pluck[int64](ctx, "lake_table_id")
}

// StopRun cancels a run that did not begin to publish.
func StopRun(ctx context.Context, run *models.TransformRun) error {
	count, err := tenant.Query[models.TransformRun](ctx).WhereEq("id", run.ID).
		WhereIn("status", []string{models.TransformWaiting, models.TransformReading}).Update(ctx, db.Values{
		"status": models.TransformCancelled, "finished_at": date.Now(ctx), "open_transform_id": nil, "working_organization": nil,
	})
	if err != nil {
		return err
	}
	if count == 0 {
		return api.Fail(http.StatusConflict, api.TransformRunning, "This run is over, or its table is being changed now.")
	}

	return Scrap(ctx, run.ULID)
}

// retire empties the generated tables that have rows of some data sources, because no column of
// them says whose each row is. It gives their transforms, for remake. The ones in but stay.
func retire(ctx context.Context, engine *lake.Client, origins []int64, but []string) ([]int64, error) {
	made, err := stopTransforms(ctx)
	if err != nil {
		return nil, err
	}
	// What a code printed may have the rows that have to go.
	if _, err := tenant.Query[models.TransformRun](ctx).WhereNotNull("output").Update(ctx, db.Values{"output": nil}); err != nil {
		return nil, err
	}
	tables, err := tenant.Query[models.LakeTable](ctx).WhereEq("generated", true).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range tables {
		table := &tables[i]
		if !slices.ContainsFunc(table.From(), func(origin int64) bool { return slices.Contains(origins, origin) }) {
			continue
		}
		if !slices.Contains(made, table.ID) {
			made = append(made, table.ID)
		}
		if slices.Contains(but, table.Name) {
			continue
		}
		if err := engine.Drop(ctx, tenant.Organization(ctx).ULID, table.Name); err != nil {
			return nil, err
		}
		if err := model.Update(ctx, table, db.Values{"published_at": nil, "rows": nil, "bytes": nil, "fields": nil}); err != nil {
			return nil, err
		}
	}
	if len(made) == 0 {
		return nil, nil
	}
	tell(ctx)
	_, err = tenant.Query[models.Transform](ctx).WhereIn("lake_table_id", made).Update(ctx, db.Values{"mark": nil, "published_at": nil, "rows": nil})

	return made, err
}

// remake leaves the tables that retire gave in the queue, each one after the ones that it reads.
func remake(ctx context.Context, tables []int64) error {
	if len(tables) == 0 {
		return nil
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		all, err := tenant.Query[models.Transform](ctx).WhereIn("lake_table_id", tables).Get(ctx)
		if err != nil {
			return err
		}
		byName, reads := map[string]*models.Transform{}, map[string][]string{}
		for i := range all {
			byName[all[i].Name], reads[all[i].Name] = &all[i], all[i].Reads.V
		}
		order, err := transform.Order(reads)
		if err != nil {
			return err
		}
		together := models.NewULID(ctx)
		for _, name := range order {
			open, err := tenant.Query[models.TransformRun](ctx).WhereEq("open_transform_id", byName[name].ID).Exists(ctx)
			if err != nil {
				return err
			}
			if open {
				continue // from another try of this
			}
			if err := Queue(ctx, byName[name], nil, models.TransformWhole, &together); err != nil {
				return err
			}
		}

		return nil
	})
}

// Erasing tells whether somebody is being erased. A table that began to be made now could have them.
func Erasing(ctx context.Context) (bool, error) {
	return tenant.Query[models.LakeErasure](ctx).WhereEq("status", models.LakeErasing).Exists(ctx)
}
