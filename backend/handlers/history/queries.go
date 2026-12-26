// Package history shows what was asked of the databases of the customers, and what people
// looked at.
package history

import (
	"context"
	"math"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

type subject struct {
	ULID    string `json:"ulid"`
	Name    string `json:"name"`
	Engine  string `json:"engine,omitzero"`
	Deleted bool   `json:"deleted"`
}

type person struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type run struct {
	ID     int64  `json:"id"`
	Source string `json:"source"`
	Status string `json:"status"`
	// DetailsRestricted is for a run whose rows the member might not be allowed to read
	// today: only that it happened is told.
	DetailsRestricted bool     `json:"detailsRestricted"`
	RowCount          *int     `json:"rowCount"`
	ExecMS            *int64   `json:"execMs"`
	CacheHit          bool     `json:"cacheHit"`
	BindingsCount     *int     `json:"bindingsCount"`
	CreatedAt         *string  `json:"createdAt"`
	ErrorCode         *string  `json:"errorCode"`
	ErrorHint         *string  `json:"errorHint"`
	DataSource        *subject `json:"dataSource"`
	User              *person  `json:"user"`
	Widget            *subject `json:"widget"`
}

type runDetails struct {
	run
	Statement   *string `json:"statement"`
	Error       *string `json:"error"`
	DashboardID *int64  `json:"dashboardId"`
	DatasetID   *int64  `json:"datasetId"`
	Embedded    bool    `json:"embedded"`
}

// listed are the columns of a list, which has neither the SQL nor the words of the
// database, as those often repeat the SQL.
var listed = []string{
	"id", "organization_id", "data_source_id", "widget_id", "dashboard_id", "dataset_id", "source", "source_fingerprint",
	"user_id", "bindings_count", "status", "row_count", "exec_ms", "cache_hit", "error_code", "error_hint", "created_at",
}

func IndexQueries(r *web.Request) *web.Response {
	data, err := read(r,
		input.F("dataSource", "sometimes|string|max:26"),
		input.F("user", "sometimes|string|max:26"),
		input.F("status", "sometimes", input.In("ok", "error")),
		input.F("source", "sometimes|string|max:16"),
		input.F("search", "sometimes|string|max:255"),
		input.F("minMs", "sometimes|integer|min:0"),
		input.F("maxMs", "sometimes|integer|min:0"),
		input.F("from", "sometimes|string"),
		input.F("to", "sometimes|string"),
		input.F("sort", "sometimes", input.In("recent", "oldest", "slowest", "fastest")),
		input.F("perPage", "sometimes|integer|between:1,100"),
	)
	if err != nil {
		return web.Fail(err)
	}
	v, err := newViewer(r)
	if err != nil {
		return web.Fail(err)
	}
	query, err := v.filter(r, v.runs(r), data)
	if err != nil {
		return web.Fail(err)
	}
	// Of two that took the same, the newest comes first, so that pages do not repeat any.
	switch data.String("sort") {
	case "slowest":
		query = query.WhereNotNull("exec_ms").OrderByDesc("exec_ms").OrderByDesc("id")
	case "fastest":
		query = query.WhereNotNull("exec_ms").OrderBy("exec_ms").OrderByDesc("id")
	case "oldest":
		query = query.OrderBy("id")
	default:
		query = query.OrderByDesc("id")
	}
	size := 25
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(*n)
	}
	page, err := query.Select(listed...).Paginate[models.QueryRun](r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := v.describe(r, page.Items())
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, shown)
}

// ShowQuery is the only answer of the API with SQL that nobody has open in an editor.
func ShowQuery(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("queryRun"), 10, 64)
	if err != nil {
		return web.Fail(api.NotFound())
	}
	v, err := newViewer(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := v.runs(r).WhereEq("id", id).First(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := v.describe(r, []models.QueryRun{found})
	if err != nil {
		return web.Fail(err)
	}
	details := runDetails{run: shown[0], Embedded: found.EmbedJTI != nil}
	if !details.DetailsRestricted {
		details.DashboardID, details.DatasetID = found.DashboardID, found.DatasetID
		if v.readsSQL {
			details.Statement = &found.SQL
		}
		if services.From(r).Databases.MayReadErrors(r) {
			details.Error = found.Error
		}
	}

	return api.OK(details)
}

// viewer is what the member may know of the history. Administrators see it all, and the
// others what they ran themselves.
type viewer struct {
	may *permissions.Permissions
	all bool
	// readsSQL is false for who only reads dashboards: their runs have the SQL that
	// somebody else wrote.
	readsSQL bool
	// open are the sources that every row of may be read, with how they connect now. It is
	// nil when no rows are protected, or for who may read them all.
	open map[int64]string
	lake *models.DataSource // when it has tables that are not for the member
}

func newViewer(ctx context.Context) (*viewer, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	v := &viewer{may: may, all: tenant.Role(ctx).Includes(models.Admin), readsSQL: tenant.Role(ctx).Includes(models.Editor)}
	if v.all {
		return v, nil
	}
	ruled, err := rowaccess.Ruled(ctx)
	if err != nil {
		return nil, err
	}
	if !ruled {
		v.lake, err = rowaccess.LakeOfOthers(ctx)

		return v, err
	}
	// Nobody knows which rows were read then by who may only read some of them now.
	v.open = map[int64]string{}
	sources, err := tenant.Query[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := rowaccess.Uncounted(ctx, sources...)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		if closed[sources[i].ID] {
			continue
		}
		if v.open[sources[i].ID], err = rowaccess.Fingerprint(&sources[i]); err != nil {
			return nil, err
		}
	}

	return v, nil
}

func (v *viewer) runs(ctx context.Context) *model.Builder[models.QueryRun] {
	query := tenant.Query[models.QueryRun](ctx)
	if v.all {
		return query
	}

	return permissions.Except(query.WhereEq("user_id", tenant.UserID(ctx)), v.may, models.DataSourceSubject, "data_source_id")
}

func (v *viewer) restricted(run *models.QueryRun) bool {
	if v.open == nil {
		return v.lake != nil && v.lake.ID == run.DataSourceID
	}
	now, ok := v.open[run.DataSourceID]

	return !ok || run.SourceFingerprint == nil || *run.SourceFingerprint != now
}

func (v *viewer) filter(ctx context.Context, query *model.Builder[models.QueryRun], data input.Data) (*model.Builder[models.QueryRun], error) {
	if ulid := data.String("dataSource"); ulid != "" {
		// The history of a source outlives it.
		source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("ulid", ulid).First(ctx)
		if err == nil && !v.may.See(models.DataSourceSubject, source.ID) {
			err = api.NotFound()
		}
		if err != nil {
			return nil, err
		}
		query = query.WhereEq("data_source_id", source.ID)
	}
	if ulid := data.String("user"); ulid != "" {
		query = query.WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id"))
	}
	for _, column := range []string{"status", "source"} {
		if value := data.String(column); value != "" {
			query = query.WhereEq(column, value)
		}
	}
	if least := data.IntOrNil("minMs"); least != nil {
		query = query.Where("exec_ms", ">=", *least)
	}
	if most := data.IntOrNil("maxMs"); most != nil {
		query = query.Where("exec_ms", "<=", *most)
	}
	for field, operator := range map[string]string{"from": ">=", "to": "<"} {
		if !data.Has(field) {
			continue
		}
		day, err := time.Parse(time.DateOnly, data.String(field))
		if err != nil {
			failures := &ordered.Map{}
			failures.Set(field, []string{"date_format:Y-m-d"})

			return nil, api.Invalid(failures)
		}
		if field == "to" {
			day = day.AddDate(0, 0, 1)
		}
		query = query.Where("created_at", operator, day)
	}
	if text := data.String("search"); text != "" {
		type runs = model.Builder[models.QueryRun]
		query = query.WhereGroup(func(either *runs) *runs {
			either = either.WhereIn("data_source_id", tenant.WithTrash[models.DataSource](ctx).WhereContains("name", text).Select("id"))
			if !v.readsSQL {
				return either
			}
			if v.open == nil {
				return either.OrWhereGroup(func(this *runs) *runs { return this.WhereContains("sql", text) })
			}
			// That a run is found would tell what is in its SQL.
			for source, now := range v.open {
				either = either.OrWhereGroup(func(this *runs) *runs {
					return this.WhereEq("data_source_id", source).WhereEq("source_fingerprint", now).WhereContains("sql", text)
				})
			}

			return either
		})
	}

	return query, nil
}

// describe asks once for all that the runs point to.
func (v *viewer) describe(ctx context.Context, runs []models.QueryRun) ([]run, error) {
	var ofSources, ofUsers, ofWidgets []int64
	for i := range runs {
		ofSources = append(ofSources, runs[i].DataSourceID)
		if id := runs[i].UserID; id != nil {
			ofUsers = append(ofUsers, *id)
		}
		if id := runs[i].WidgetID; id != nil {
			ofWidgets = append(ofWidgets, *id)
		}
	}
	sources, err := byID(ctx, tenant.WithTrash[models.DataSource](ctx), ofSources, func(s *models.DataSource) int64 { return s.ID })
	if err != nil {
		return nil, err
	}
	users, err := byID(ctx, model.Query[models.User](), ofUsers, func(u *models.User) int64 { return u.ID })
	if err != nil {
		return nil, err
	}
	widgets, err := byID(ctx, tenant.WithTrash[models.Widget](ctx), ofWidgets, func(w *models.Widget) int64 { return w.ID })
	if err != nil {
		return nil, err
	}

	shown := make([]run, len(runs))
	for i := range runs {
		one := &runs[i]
		shown[i] = run{
			ID: one.ID, Source: one.Source, Status: one.Status, DetailsRestricted: v.restricted(one),
			ExecMS: one.ExecMS, CacheHit: one.CacheHit, CreatedAt: api.Time(&one.CreatedAt),
		}
		if source := sources[one.DataSourceID]; source != nil && v.may.See(models.DataSourceSubject, source.ID) {
			shown[i].DataSource = &subject{source.ULID, source.Name, source.Engine, source.DeletedAt != nil}
		}
		if one.UserID != nil && users[*one.UserID] != nil {
			shown[i].User = &person{users[*one.UserID].ULID, users[*one.UserID].Name}
		}
		if shown[i].DetailsRestricted {
			continue
		}
		shown[i].RowCount, shown[i].BindingsCount = one.RowCount, &one.BindingsCount
		if one.Status == "error" {
			shown[i].ErrorCode, shown[i].ErrorHint = one.ErrorCode, one.ErrorHint
			if one.ErrorCode == nil {
				shown[i].ErrorCode = new(api.QueryFailed)
			}
		}
		if one.WidgetID == nil {
			continue
		}
		if w := widgets[*one.WidgetID]; w != nil && v.may.SeeContent(permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}) {
			shown[i].Widget = &subject{ULID: w.ULID, Name: w.Name, Deleted: w.DeletedAt != nil}
		}
	}

	return shown, nil
}

func byID[M any](ctx context.Context, query *model.Builder[M], ids []int64, id func(*M) int64) (map[int64]*M, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	found, err := query.WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	all := make(map[int64]*M, len(found))
	for i := range found {
		all[id(&found[i])] = &found[i]
	}

	return all, nil
}

const most = 10 // of a list with the ones that stand out

type total struct {
	Runs   int64    `json:"-"`
	Failed int64    `json:"-"`
	Mean   *float64 `json:"-"`
	Worst  *int64   `json:"-"`
}

func (t *total) mean() *int64 {
	if t.Mean == nil {
		return nil
	}

	return new(int64(math.Round(*t.Mean)))
}

func (t *total) failureRate() float64 { return share(t.Failed, t.Runs) }

func share(part, whole int64) float64 {
	if whole == 0 {
		return 0
	}

	return math.Round(float64(part)/float64(whole)*1e4) / 1e4
}

// ShowPerformance tells administrators how the queries of the last days went. The days are
// the ones of UTC.
func ShowPerformance(r *web.Request) *web.Response {
	longest := services.From(r).Settings.HistoryDays
	data, err := read(r, input.F("days", "sometimes|integer|between:1,"+strconv.Itoa(longest)))
	if err != nil {
		return web.Fail(err)
	}
	days, from := window(r, data, 7)
	runs := func() *db.Query {
		return db.Table("query_runs").WhereEq("organization_id", tenant.Organization(r).ID).
			Where("created_at", ">=", from)
	}
	totals := func(query *db.Query) *db.Query {
		return query.SelectRaw("COUNT(*) AS runs").SelectRaw("COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0) AS failed").
			SelectRaw("CAST(AVG(exec_ms) AS double precision) AS mean").SelectRaw("MAX(exec_ms) AS worst")
	}

	all, err := totals(runs()).First[total](r)
	if err != nil {
		return web.Fail(err)
	}
	type ofDay struct {
		Day string
		total
	}
	perDay, err := totals(runs().SelectRaw(day(r, "created_at") + " AS day")).GroupBy("day").Get[ofDay](r)
	if err != nil {
		return web.Fail(err)
	}
	type ofSource struct {
		DataSourceID int64
		total
	}
	perSource, err := totals(runs().Select("data_source_id")).GroupBy("data_source_id").
		OrderByDesc("runs").OrderBy("data_source_id").Limit(most).Get[ofSource](r)
	if err != nil {
		return web.Fail(err)
	}
	slowest, err := tenant.Query[models.QueryRun](r).Where("created_at", ">=", from).WhereNotNull("exec_ms").
		Select(listed...).OrderByDesc("exec_ms").OrderByDesc("id").Limit(most).Get[models.QueryRun](r)
	if err != nil {
		return web.Fail(err)
	}
	v, err := newViewer(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := v.describe(r, slowest)
	if err != nil {
		return web.Fail(err)
	}

	type dayShown struct {
		Date   string `json:"date"`
		Runs   int64  `json:"runs"`
		Failed int64  `json:"failed"`
		AvgMS  *int64 `json:"avgMs"`
	}
	found := map[string]*total{}
	for i := range perDay {
		found[perDay[i].Day] = &perDay[i].total
	}
	byDay := make([]dayShown, days)
	for i := range byDay {
		byDay[i].Date = from.AddDate(0, 0, i).Format(time.DateOnly)
		if t := found[byDay[i].Date]; t != nil {
			byDay[i].Runs, byDay[i].Failed, byDay[i].AvgMS = t.Runs, t.Failed, t.mean()
		}
	}

	type sourceShown struct {
		ULID    *string `json:"ulid"`
		Name    *string `json:"name"`
		Engine  *string `json:"engine"`
		Deleted bool    `json:"deleted"`
		Runs    int64   `json:"runs"`
		Failed  int64   `json:"failed"`
		AvgMS   *int64  `json:"avgMs"`
		MaxMS   *int64  `json:"maxMs"`
	}
	ids := make([]int64, len(perSource))
	for i := range perSource {
		ids[i] = perSource[i].DataSourceID
	}
	sources, err := byID(r, tenant.WithTrash[models.DataSource](r), ids, func(s *models.DataSource) int64 { return s.ID })
	if err != nil {
		return web.Fail(err)
	}
	bySource := make([]sourceShown, len(perSource))
	for i := range perSource {
		t := &perSource[i]
		bySource[i] = sourceShown{Deleted: true, Runs: t.Runs, Failed: t.Failed, AvgMS: t.mean(), MaxMS: t.Worst}
		if s := sources[t.DataSourceID]; s != nil {
			bySource[i].Deleted = s.DeletedAt != nil
			if v.may.See(models.DataSourceSubject, s.ID) {
				bySource[i].ULID, bySource[i].Name, bySource[i].Engine = &s.ULID, &s.Name, &s.Engine
			}
		}
	}

	type totalsShown struct {
		Runs        int64   `json:"runs"`
		Failed      int64   `json:"failed"`
		FailureRate float64 `json:"failureRate"`
		AvgMS       *int64  `json:"avgMs"`
		MaxMS       *int64  `json:"maxMs"`
	}

	return api.OK(struct {
		Totals       totalsShown   `json:"totals"`
		ByDay        []dayShown    `json:"byDay"`
		ByDataSource []sourceShown `json:"byDataSource"`
		Slowest      []run         `json:"slowest"`
		Days         int           `json:"days"`
	}{totalsShown{all.Runs, all.Failed, all.failureRate(), all.mean(), all.Worst}, byDay, bySource, shown, days})
}

// window gives how many days were asked for, and when the first one starts. Today is the
// last.
func window(ctx context.Context, data input.Data, otherwise int) (int, time.Time) {
	days := otherwise
	if n := data.IntOrNil("days"); n != nil {
		days = int(*n)
	}

	return days, date.Now(ctx).UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days)
}

// day writes a moment as its day.
func day(ctx context.Context, column string) string {
	if db.From(ctx).Dialect() == db.Postgres {
		return "to_char(" + column + ", 'YYYY-MM-DD')"
	}

	return "strftime('%Y-%m-%d', " + column + ")"
}

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}
