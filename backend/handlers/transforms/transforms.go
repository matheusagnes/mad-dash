// Package transforms manages the tables that are made of a query.
package transforms

import (
	"context"
	"fmt"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	"app/engine/lake"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/transforms"
)

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	all, places, err := transforms.All(r, may)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, all, places)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func summaries(r *web.Request, all []models.Transform, places map[int64]*models.DataSource) ([]models.TransformSummary, error) {
	shown := make([]models.TransformSummary, len(all))
	if len(all) == 0 {
		return shown, nil
	}
	var last, datasets []int64
	for i := range all {
		if all[i].LastRunID != nil {
			last = append(last, *all[i].LastRunID)
		}
		if all[i].DatasetID != nil {
			datasets = append(datasets, *all[i].DatasetID)
		}
		if all[i].ConvertsID != nil {
			datasets = append(datasets, *all[i].ConvertsID)
		}
	}
	runs, err := tenant.Query[models.TransformRun](r).WhereIn("id", last).Get(r)
	if err != nil {
		return nil, err
	}
	of, err := tenant.WithTrash[models.Dataset](r).WhereIn("id", datasets).Get(r)
	if err != nil {
		return nil, err
	}
	openings, err := transforms.Openings(r, all)
	if err != nil {
		return nil, err
	}
	ruled, err := transforms.Ruled(r, all)
	if err != nil {
		return nil, err
	}
	words := services.From(r).Databases.MayReadErrors(r)
	for i := range all {
		one := &all[i]
		var run *models.TransformRunSummary
		if at := slices.IndexFunc(runs, func(run models.TransformRun) bool { return run.TransformID == one.ID }); at >= 0 {
			run = new(runs[at].Summary(words))
		}
		var dataset *string
		if at := slices.IndexFunc(of, func(d models.Dataset) bool { return one.DatasetID != nil && d.ID == *one.DatasetID }); at >= 0 {
			dataset = &of[at].ULID
		}
		if shown[i], err = one.Summary(places[one.DataSourceID].ULID, dataset, run); err != nil {
			return nil, err
		}
		shown[i].Opening, shown[i].Ruled = openings[one.ID], ruled[one.ID]
		if at := slices.IndexFunc(of, func(d models.Dataset) bool {
			return one.ConvertsID != nil && d.ID == *one.ConvertsID && d.DeletedAt == nil
		}); at >= 0 {
			shown[i].Converts = &models.TransformFrom{ULID: of[at].ULID, Label: of[at].Name}
		}
		// Of the tables that it reads, only the ones that a transform makes have a page of theirs.
		shown[i].From = []models.TransformFrom{}
		for _, name := range one.Reads.V {
			if at := slices.IndexFunc(all, func(other models.Transform) bool {
				return other.Name == name && other.DataSourceID == one.DataSourceID
			}); at >= 0 {
				shown[i].From = append(shown[i].From, models.TransformFrom{ULID: all[at].ULID, Label: all[at].Label})
			}
		}
	}

	return shown, nil
}

func answer(r *web.Request, made *models.Transform, created bool) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	all, places, err := transforms.All(r, may)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, all, places)
	if err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(shown, func(one models.TransformSummary) bool { return one.ULID == made.ULID })
	if at < 0 {
		return web.Fail(api.NotFound())
	}
	if created {
		return api.Created(shown[at])
	}

	return api.OK(shown[at])
}

func Show(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

// Inspect tells whether a table came out right: what it was made of, what is in each column, and what
// the joins of its query found.
func Inspect(r *web.Request) *web.Response {
	made, source, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	seen, err := transforms.Inspect(r, source, made)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(seen)
}

func find(r *web.Request) (*models.Transform, *models.DataSource, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}

	return transforms.Find(r, may, r.PathValue("ulid"))
}

func Store(r *web.Request) *web.Response {
	data, wish, err := read(r, input.F("dataSourceUlid", "required|string|max:26"), input.F("name", "required|string|max:63"))
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := transforms.Source(r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}
	wish.Name = data.String("name")
	made, err := transforms.Create(r, source, wish)
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, made, true)
}

// Update takes the whole choice, as Store does. The table keeps its name.
func Update(r *web.Request) *web.Response {
	_, wish, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	made, source, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.Edit(r, source, made, wish); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

func read(r *web.Request, more ...input.Field) (input.Data, *transforms.Wish, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	sql := "required_without:datasetUlid|"
	if data.StringOrNil("code") != nil {
		sql = "sometimes|"
	}
	data, err = data.Validate(r, slices.Concat(more, fields(), []input.Field{
		input.F("label", "required|string|max:120"),
		input.F("mode", "required|string", input.In(models.TransformWhole, models.TransformChanged)),
		input.F("sql", sql+"nullable|string|max:65535"),
		input.F("code", "sometimes|nullable|string|max:100000"),
		input.F("reads", "sometimes|list|max:20"),
		input.F("reads.*", "required|string|max:63"),
		input.F("datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("question", "required_with:datasetUlid|nullable|array"),
	})...)
	if err != nil {
		return data, nil, err
	}
	wish := &transforms.Wish{Label: data.String("label"), Mode: data.String("mode"), Description: data.StringOrNil("description"), ChangedColumn: data.StringOrNil("changedColumn"), Key: data.Strings("key"), Tags: data.Strings("tags")}
	if overlap := data.IntOrNil("overlap"); overlap != nil {
		wish.Overlap = *overlap
	}
	wish.Checks = checks(data)
	if code := data.StringOrNil("code"); code != nil {
		wish.Code, wish.Reads, wish.ByService = code, data.Strings("reads"), r.User[models.User]().Service

		return data, wish, nil
	}
	ulid := data.String("datasetUlid")
	if ulid == "" {
		wish.SQL = data.StringOrNil("sql")

		return data, wish, nil
	}
	may, err := permissions.Of(r)
	if err != nil {
		return data, nil, err
	}
	if wish.Dataset, err = content.Find[models.Dataset](r, may, ulid); err != nil {
		return data, nil, err
	}
	wish.Question, _ = data.Get("question")

	return data, wish, nil
}

// fields are what somebody may say of how a table is made.
func fields() []input.Field {
	return []input.Field{
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("changedColumn", "sometimes|nullable|string|max:191"),
		input.F("overlap", "sometimes|integer|min:0|max:1000000000"),
		input.F("key", "sometimes|list|max:20"),
		input.F("key.*", "required|string|max:191"),
		input.F("tags", "sometimes|list|max:20"),
		input.F("tags.*", "required|string|max:40"),
		input.F("checks", "sometimes|list|max:20"),
		input.F("checks.*.kind", "required|string", input.In("unique", "filled", "rows", "drop")),
		input.F("checks.*.columns", "sometimes|list|max:20"),
		input.F("checks.*.columns.*", "required|string|max:191"),
		input.F("checks.*.limit", "sometimes|integer|min:0"),
		input.F("checks.*.holds", "sometimes|boolean"),
	}
}

func checks(data input.Data) []lake.Check {
	var all []lake.Check
	chosen, _ := data.Get("checks")
	list, _ := chosen.([]any)
	for i := range list {
		at := fmt.Sprintf("checks.%d.", i)
		check := lake.Check{Kind: data.String(at + "kind"), Columns: data.Strings(at + "columns"), Holds: data.Bool(at + "holds")}
		if limit := data.IntOrNil(at + "limit"); limit != nil {
			check.Limit = *limit
		}
		all = append(all, check)
	}

	return all
}

func Destroy(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.Delete(r, made); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Runs are the times that a table was made, the last first.
func Runs(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := tenant.Query[models.TransformRun](r).WhereEq("transform_id", made.ID).OrderByDesc("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	words := services.From(r).Databases.MayReadErrors(r)
	shown := make([]models.TransformRunSummary, len(page.Items()))
	for i := range page.Items() {
		shown[i] = page.Items()[i].Summary(words)
	}

	return api.Page(page, shown)
}

// Start makes a table now. With whole, all of it again, and with anyway, whatever its checks find.
func Start(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("whole", "sometimes|boolean"), input.F("anyway", "sometimes|boolean")); err != nil {
		return web.Fail(err)
	}
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.MayStart(r, made, r.User[models.User]().Service); err != nil {
		return web.Fail(err)
	}
	if err := transforms.Ask(r, made, tenant.Author(r), data.Bool("whole"), data.Bool("anyway")); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

func Cancel(r *web.Request) *web.Response {
	made, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	run, err := tenant.Query[models.TransformRun](r).WhereEq("transform_id", made.ID).WhereEq("ulid", r.PathValue("run")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.Cancel(r, &run); err != nil {
		return web.Fail(err)
	}

	return answer(r, made, false)
}

type limits struct {
	Rows    int64  `json:"rows"`    // of one time
	Seconds int    `json:"seconds"` // that the query may take
	Python  python `json:"python"`
}

// Limits tells how much one time may bring.
func Limits(r *web.Request) *web.Response {
	from := services.From(r)

	return api.OK(limits{from.Settings.Lake.Rows, int(from.Databases.Longest().Seconds()), pythonOf(r)})
}

// python is whether code may make tables here.
type python struct {
	Installed bool `json:"installed"`
	Enabled   bool `json:"enabled"`
}

func pythonOf(ctx context.Context) python {
	installed, on := transforms.MayRunPython(ctx)

	return python{installed, on}
}

func ShowPython(r *web.Request) *web.Response { return api.OK(pythonOf(r)) }

// UpdatePython turns it on or off for the whole organization. Turned off, no code runs again.
func UpdatePython(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("enabled", "required|boolean")); err != nil {
		return web.Fail(err)
	}
	enabled := data.Bool("enabled")
	err = audit.Change(r, models.PythonChanged, audit.OfOrganization(r), audit.Details{"on": enabled}, func(ctx context.Context) error {
		return model.Update(ctx, tenant.Organization(r), db.Values{"python": enabled})
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(pythonOf(r))
}

// Try runs a code over the first rows of its tables, and keeps nothing.
func Try(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("dataSourceUlid", "required|string|max:26"),
		input.F("code", "required|string|max:100000"),
		input.F("reads", "required|list|max:20"),
		input.F("reads.*", "required|string|max:63"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := transforms.Source(r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}
	trial, err := transforms.Try(r, source, data.String("code"), data.Strings("reads"), r.User[models.User]().Service)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(trial)
}
