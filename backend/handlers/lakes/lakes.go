// Package lakes manages the tables that are copied to the lake.
package lakes

import (
	"fmt"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/engine/lake"
	"app/input"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

type state struct {
	Enabled bool `json:"enabled"` // in this installation
	Working bool `json:"working"`
	// Bytes are the ones of the organization, and nil for who may not know.
	Bytes    *int64 `json:"bytes"`
	MaxBytes int64  `json:"maxBytes"`
	Shortest int    `json:"shortestMinutes"`
	// SourceULID is the data source that has the copies, and nil before the first one, or for who
	// does not see it.
	SourceULID *string `json:"dataSourceUlid"`
	// Temporary is for administrators: without room, a large query fails.
	Temporary *lake.Room `json:"temporary"`
	// Folder is whether this server may write where the engine reads. It is for them too.
	Folder *bool `json:"folder"`
}

// Show tells whether there is a lake, and how full it is.
func Show(r *web.Request) *web.Response {
	engine, settings := services.From(r).Lake, services.From(r).Settings.Lake
	now := state{Enabled: engine != nil, MaxBytes: settings.Space, Shortest: lake.Shortest}
	if engine == nil {
		return api.OK(now)
	}
	room, err := engine.Healthy(r)
	now.Working = err == nil
	home, err := lakes.Home(r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	if home != nil && may.See(models.DataSourceSubject, home.ID) {
		now.SourceULID = &home.ULID
	}
	if tenant.Role(r).Includes(models.Admin) {
		now.Temporary, now.Folder = room, new(engine.MayWrite())
		used, err := engine.Size(tenant.Organization(r).ULID)
		if err != nil {
			return web.Fail(err)
		}
		now.Bytes = &used
	}

	return api.OK(now)
}

// Look tells what can be copied of a table of a source.
func Look(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("table", "required|string|max:191")); err != nil {
		return web.Fail(err)
	}
	source, err := source(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	offer, err := lakes.Look(r, source, data.String("table"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(offer)
}

func source(r *web.Request, ulid string) (*models.DataSource, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}

	return lakes.Source(r, may, ulid)
}

type pace struct {
	RowsPerSecond int64        `json:"rowsPerSecond"`
	MaxBytes      int64        `json:"maxBytes"` // of a copy, where that is charged
	Hours         *lake.Window `json:"hours"`
}

func paceOf(limits *models.LakeSource) pace {
	made := pace{RowsPerSecond: limits.RowsPerSecond, MaxBytes: limits.MaxBytes}
	if limits.Hours != nil {
		made.Hours = &limits.Hours.V
	}

	return made
}

// ShowPace tells how a source may be read.
func ShowPace(r *web.Request) *web.Response {
	source, err := source(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	limits, err := lakes.Of(r, source.ID)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(paceOf(limits))
}

// UpdatePace changes how much the copies may ask of a source, and when.
func UpdatePace(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("rowsPerSecond", "required|integer|min:0|max:1000000"),
		input.F("maxBytes", "sometimes|integer|min:0"),
		input.F("hours", "sometimes|nullable|array"),
		input.F("hours.from", "sometimes|integer|between:0,23"),
		input.F("hours.to", "sometimes|integer|between:0,23"),
		input.F("hours.timezone", "sometimes|string|max:64"),
	)
	if err != nil {
		return web.Fail(err)
	}
	source, err := source(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	var hours *lake.Window
	if chosen, _ := data.Get("hours"); chosen != nil {
		hours = &lake.Window{From: number(data, "hours.from"), To: number(data, "hours.to"), Timezone: data.String("hours.timezone")}
		if err := hours.Check(); err != nil {
			return web.Fail(lakes.Invalid("hours", err))
		}
	}
	limits, err := lakes.SaveSource(r, source.ID, int64(number(data, "rowsPerSecond")), int64(max(0, number(data, "maxBytes"))), hours)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(paceOf(limits))
}

func number(data input.Data, path string) int {
	if value := data.IntOrNil(path); value != nil {
		return int(*value)
	}

	return -1
}

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	query, err := lakes.Tables(r, may)
	if err != nil {
		return web.Fail(err)
	}
	tables, err := query.OrderBy("label").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, tables)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func summaries(r *web.Request, tables []models.LakeTable) ([]models.LakeTableSummary, error) {
	last, sources, err := lakes.Around(r, tables)
	if err != nil {
		return nil, err
	}
	shown := make([]models.LakeTableSummary, len(tables))
	for i := range tables {
		shown[i] = tables[i].Summary(sources[tables[i].DataSourceID], last[tables[i].ID], date.Now(r))
	}

	return shown, nil
}

func answer(r *web.Request, table *models.LakeTable, created bool) *web.Response {
	shown, err := summaries(r, []models.LakeTable{*table})
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(shown[0])
	}

	return api.OK(shown[0])
}

func ShowTable(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, err := lakes.Find(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}

func Store(r *web.Request) *web.Response {
	data, wish, err := read(r, input.F("dataSourceUlid", "required|string"), input.F("sourceTable", "required|string|max:191"))
	if err != nil {
		return web.Fail(err)
	}
	source, err := source(r, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}
	table, err := lakes.Create(r, source, data.String("sourceTable"), wish)
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, table, true)
}

// Update takes the whole choice, as Store does.
func Update(r *web.Request) *web.Response {
	_, wish, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, source, err := change(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := lakes.Edit(r, source, table, wish); err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}

// Settle takes what a person decided about a column that changed in the source.
func Settle(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("column", "required|string|max:191"), input.F("decision", "required|string", input.In(lakes.Decisions...))); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, source, err := change(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := lakes.Settle(r, source, table, data.String("column"), data.String("decision")); err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}

// change gives a table that the member may change, and its source.
func change(r *web.Request, may *permissions.Permissions, ulid string) (*models.LakeTable, *models.DataSource, error) {
	table, err := lakes.Change(r, may, ulid)
	if err != nil {
		return nil, nil, err
	}
	from, err := tenant.Query[models.DataSource](r).WhereEq("id", table.DataSourceID).First(r)
	if err != nil {
		return nil, nil, err
	}
	source, err := lakes.Source(r, may, from.ULID)

	return table, source, err
}

func Destroy(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, err := lakes.Change(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := lakes.Delete(r, table); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// fields are how a table is to be copied. Need is for the ones that somebody has to say.
func fields(need string) []input.Field {
	return []input.Field{
		input.F("label", need+"|string|max:120"),
		input.F("columns", need+"|list|max:500"),
		input.F("columns.*.name", "required|string|max:191"),
		input.F("columns.*.treatment", "required|string", input.In("keep", string(lake.LeaveOut), string(lake.Mask), string(lake.Code))),
		input.F("columns.*.personal", "sometimes|nullable|string", input.In(personal()...)),
		input.F("mode", need+"|string", input.In(models.LakeWhole, models.LakeChanged)),
		input.F("changedColumn", "sometimes|nullable|string|max:191"),
		input.F("key", "sometimes|nullable|list|max:10"),
		input.F("key.*", "required|string|max:191"),
		input.F("checks", "sometimes|nullable|list|max:20"),
		input.F("checks.*.kind", "required|string", input.In("unique", "filled", "rows", "drop")),
		input.F("checks.*.columns", "sometimes|list|max:20"),
		input.F("checks.*.columns.*", "required|string|max:191"),
		input.F("checks.*.limit", "sometimes|integer|min:0"),
		input.F("checks.*.holds", "sometimes|boolean"),
		input.F("schedule", "sometimes|nullable|array"),
	}
}

func read(r *web.Request, more ...input.Field) (input.Data, *lakes.Wish, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	if data, err = data.Validate(r, slices.Concat(more, fields("required"))...); err != nil {
		return data, nil, err
	}
	wish := &lakes.Wish{Checks: checks(data)}

	return data, wish, fill(wish, data)
}

// fill changes in a wish what was sent. Columns that were not stay as they were in it.
func fill(wish *lakes.Wish, data input.Data) error {
	if label := data.String("label"); label != "" {
		wish.Label = label
	}
	if mode := data.String("mode"); mode != "" {
		wish.Mode = mode
	}
	if data.Has("changedColumn") {
		wish.ChangedColumn = data.String("changedColumn")
	}
	if chosen, _ := data.Get("key"); chosen != nil {
		wish.Key = append([]string{}, data.Strings("key")...)
	}
	if data.Has("columns") && wish.Treatments == nil {
		wish.Treatments, wish.Personal = map[string]lake.Treatment{}, map[string]lake.Personal{}
	}
	for i := range length(data, "columns") {
		at := fmt.Sprintf("columns.%d.", i)
		name, treatment := data.String(at+"name"), data.String(at+"treatment")
		if treatment == "keep" {
			treatment = string(lake.Keep)
		}
		wish.Treatments[name] = lake.Treatment(treatment)
		if said, ok := data.Get(at + "personal"); ok {
			text, _ := said.(string)
			wish.Personal[name] = lake.Personal(text)
		}
	}
	chosen, sent := data.Get("schedule")
	if sent {
		wish.Rhythm = nil
	}
	if chosen != nil {
		rhythm, err := lake.ParseRhythm(chosen)
		if err != nil {
			return lakes.Invalid("schedule", err)
		}
		wish.Rhythm = &rhythm
	}

	return nil
}

// checks are nil when nobody chose any.
func checks(data input.Data) []lake.Check {
	if chosen, _ := data.Get("checks"); chosen == nil {
		return nil
	}
	checks := []lake.Check{}
	for i := range length(data, "checks") {
		at := fmt.Sprintf("checks.%d.", i)
		check := lake.Check{Kind: data.String(at + "kind"), Columns: data.Strings(at + "columns"), Holds: data.Bool(at + "holds")}
		if limit := data.IntOrNil(at + "limit"); limit != nil {
			check.Limit = *limit
		}
		checks = append(checks, check)
	}

	return checks
}

func length(data input.Data, path string) int {
	value, _ := data.Get(path)
	list, _ := value.([]any)

	return len(list)
}

func personal() []string {
	names := []string{""}
	for _, one := range []lake.Personal{lake.Document, lake.Card, lake.Email, lake.Phone, lake.Address, lake.Birth, lake.Health, lake.Secret} {
		names = append(names, string(one))
	}

	return names
}
