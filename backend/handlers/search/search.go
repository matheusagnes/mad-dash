// Package search finds content by its name, for who wants to go to it.
package search

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/engine/ordered"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

type hit struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Extra       any     `json:"extra"`
	// UpdatedAt is only for who asked with filters.
	UpdatedAt *string `json:"updatedAt,omitzero"`
}

type results struct {
	Dashboards  []hit `json:"dashboards"`
	Widgets     []hit `json:"widgets"`
	Datasets    []hit `json:"datasets"`
	DataSources []hit `json:"datasources"`
	Collections []hit `json:"collections"`
}

// asked is what somebody looks for. Without filters it is what they typed to go somewhere.
type asked struct {
	term     string
	inSQL    bool // the term is in the SQL, and not in the name
	types    []string
	author   *int64
	from, to *time.Time
	verified bool
	filtered bool
	most     int // of each kind
}

var (
	types = []string{"dashboards", "widgets", "datasets", "datasources", "collections"}
	// unverified are the ones that nobody answers for.
	unverified = []string{"datasources", "collections"}
	// written are the ones with SQL.
	written = []string{"widgets", "datasets"}
)

func read(r *web.Request) (*asked, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	a := &asked{most: 8}
	term := "required|string|min:2|max:120"
	for _, name := range []string{"types", "author", "from", "to", "verified", "limit"} {
		a.filtered = a.filtered || data.Has(name)
	}
	if a.filtered {
		term = "sometimes|nullable|string|max:120"
	}
	data, err = data.Validate(r, input.F("q", term),
		input.F("in", "sometimes", input.In("name", "sql")),
		input.F("types", "sometimes|nullable|string|max:60"),
		input.F("author", "sometimes|nullable|string|max:26"),
		input.F("from", "sometimes|nullable|string", input.Matching(isDay)), input.F("to", "sometimes|nullable|string", input.Matching(isDay)),
		input.F("verified", "sometimes|boolean"),
		input.F("limit", "sometimes|integer|between:1,100"),
	)
	if err != nil {
		return nil, err
	}
	a.term, a.inSQL, a.verified = strings.TrimSpace(data.String("q")), data.String("in") == "sql", data.Bool("verified")
	if limit := data.IntOrNil("limit"); limit != nil {
		a.most = int(*limit)
	}
	for one := range strings.SplitSeq(data.String("types"), ",") {
		if one = strings.TrimSpace(one); one == "" {
			continue
		}
		if !slices.Contains(types, one) {
			failures := &ordered.Map{}
			failures.Set("types", []string{"in:" + strings.Join(types, ",")})

			return nil, api.Invalid(failures)
		}
		a.types = append(a.types, one)
	}
	if ulid := data.String("author"); ulid != "" {
		// Somebody who is not of the organization wrote nothing here.
		a.author = new(int64)
		found, err := tenant.People(r).WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id")).Pluck[int64](r, "user_id")
		if err != nil {
			return nil, err
		}
		if len(found) > 0 {
			a.author = &found[0]
		}
	}
	zone := time.UTC
	if name := tenant.Organization(r).Timezone; name != nil {
		if known, err := time.LoadLocation(*name); err == nil {
			zone = known
		}
	}
	for name, at := range map[string]**time.Time{"from": &a.from, "to": &a.to} {
		if day, err := time.ParseInLocation(time.DateOnly, data.String(name), zone); err == nil {
			*at = &day
		}
	}
	if a.to != nil {
		*a.to = a.to.AddDate(0, 0, 1)
	}

	return a, nil
}

func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)

	return err == nil
}

func (a *asked) wants(kind string) bool {
	if a.types != nil && !slices.Contains(a.types, kind) {
		return false
	}
	if a.verified && slices.Contains(unverified, kind) {
		return false
	}

	return !a.inSQL || slices.Contains(written, kind)
}

// Index looks in what the member may know of. Nothing in an answer tells that there is more.
func Index(r *web.Request) *web.Response {
	a, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	if a.inSQL && !tenant.Role(r).Includes(models.Editor) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "Only editors read SQL."))
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	if a.author != nil && may.External() {
		a.author = new(int64) // who made something is not told to the people of a customer
	}
	found := results{[]hit{}, []hit{}, []hit{}, []hit{}, []hit{}}
	for i, look := range []func(context.Context, *permissions.Permissions, *asked) error{
		found.dashboards, found.widgets, found.datasets, found.dataSources, found.collections,
	} {
		if !a.wants(types[i]) {
			continue
		}
		if err := look(r, may, a); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(found)
}

// matching is the content with the text in one of the columns, in alphabetical order. The
// verified comes before: of four dashboards called Sales, it is the one to open.
func matching[M any](ctx context.Context, may *permissions.Permissions, a *asked, vouched bool, columns ...string) ([]M, error) {
	query := content.Library(content.Query[M](ctx, may))
	if a.term != "" && !a.inSQL {
		query = query.WhereGroup(func(q *model.Builder[M]) *model.Builder[M] {
			for _, column := range columns {
				q = q.OrWhereGroup(func(q *model.Builder[M]) *model.Builder[M] { return q.WhereContains(column, a.term) })
			}

			return q
		})
	}
	if a.author != nil {
		query = query.WhereEq("created_by", *a.author)
	}
	if a.from != nil {
		query = query.Where("updated_at", ">=", *a.from)
	}
	if a.to != nil {
		query = query.Where("updated_at", "<", *a.to)
	}
	switch {
	case a.verified && vouched:
		query = content.Verified(query)
	case a.verified: // a widget has the badge of its model
		query = content.OfVerified(ctx, query)
	}
	if vouched {
		query = query.OrderByRaw("CASE WHEN verified_at IS NOT NULL AND verification_revoked_at IS NULL THEN 0 ELSE 1 END")
	}
	query = query.OrderBy("name").OrderBy("id")
	if !a.inSQL {
		return query.Limit(a.most).Get(ctx)
	}

	return readable(ctx, query, a)
}

// readable are the ones with the term in their SQL, of the connections whose rows the member
// may all read: the SQL of the others has what their rules hide, and finding one would tell it.
func readable[M any](ctx context.Context, query *model.Builder[M], a *asked) ([]M, error) {
	sources, err := tenant.Query[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := rowaccess.Uncounted(ctx, sources...)
	if err != nil {
		return nil, err
	}
	var hidden []int64
	for id, is := range closed {
		if is {
			hidden = append(hidden, id)
		}
	}
	rows, err := query.WhereNotIn("data_source_id", hidden).Get(ctx)
	if err != nil {
		return nil, err
	}
	term, found := strings.ToLower(a.term), []M{}
	for i := range rows {
		if len(found) < a.most && strings.Contains(strings.ToLower(sqlOf(&rows[i])), term) {
			found = append(found, rows[i])
		}
	}

	return found, nil
}

// sqlOf is what somebody wrote in SQL, or "" for what is made of tables and fields.
func sqlOf(row any) string {
	switch row := row.(type) {
	case *models.Dataset:
		if m, err := semantic.Open(row); err == nil {
			return m.Definition().SQL
		}
	case *models.Widget:
		var spec struct {
			SQL string `json:"sql"`
		}
		if row.Kind == string(widget.SQL) && json.Unmarshal([]byte(row.Spec), &spec) == nil {
			return spec.SQL
		}
	}

	return ""
}

func (a *asked) at(updated *time.Time) *string {
	if !a.filtered {
		return nil
	}

	return api.Time(updated)
}

func (f *results) dashboards(ctx context.Context, may *permissions.Permissions, a *asked) error {
	rows, err := matching[models.Dashboard](ctx, may, a, true, "name", "description")
	for _, row := range rows {
		f.Dashboards = append(f.Dashboards, hit{row.ULID, row.Name, row.Description,
			map[string]any{"slug": row.Slug, "published": row.PublishedAt != nil, "verified": row.Stands()}, a.at(&row.UpdatedAt)})
	}

	return err
}

func (f *results) widgets(ctx context.Context, may *permissions.Permissions, a *asked) error {
	rows, err := matching[models.Widget](ctx, may, a, false, "name", "description")
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, row := range rows {
		if row.DatasetID != nil {
			ids = append(ids, *row.DatasetID)
		}
	}
	// Somebody may see a widget and not the collection that its model is in.
	datasets, err := content.Query[models.Dataset](ctx, may).WhereIn("id", ids).Get(ctx)
	names := map[int64]*string{}
	for i := range datasets {
		names[datasets[i].ID] = &datasets[i].Name
	}
	for _, row := range rows {
		var dataset *string
		if row.DatasetID != nil {
			dataset = names[*row.DatasetID]
		}
		f.Widgets = append(f.Widgets, hit{row.ULID, row.Name, row.Description, map[string]any{"kind": row.Kind, "dataset": dataset}, a.at(&row.UpdatedAt)})
	}

	return err
}

func (f *results) datasets(ctx context.Context, may *permissions.Permissions, a *asked) error {
	rows, err := matching[models.Dataset](ctx, may, a, true, "name", "description")
	if err != nil {
		return err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].DataSourceID
	}
	sources, err := content.Query[models.DataSource](ctx, may).WhereIn("id", ids).Get(ctx)
	names := map[int64]*string{}
	for i := range sources {
		names[sources[i].ID] = &sources[i].Name
	}
	for _, row := range rows {
		f.Datasets = append(f.Datasets, hit{row.ULID, row.Name, row.Description,
			map[string]any{"dataSource": names[row.DataSourceID], "verified": row.Stands()}, a.at(&row.UpdatedAt)})
	}

	return err
}

// dataSources looks only at names: the address of a database is not for searching.
func (f *results) dataSources(ctx context.Context, may *permissions.Permissions, a *asked) error {
	rows, err := matching[models.DataSource](ctx, may, a, false, "name")
	for _, row := range rows {
		f.DataSources = append(f.DataSources, hit{row.ULID, row.Name, nil, map[string]any{"engine": row.Engine, "status": row.Status}, a.at(&row.UpdatedAt)})
	}

	return err
}

func (f *results) collections(ctx context.Context, may *permissions.Permissions, a *asked) error {
	rows, err := matching[models.Collection](ctx, may, a, false, "name", "description")
	for _, row := range rows {
		f.Collections = append(f.Collections, hit{row.ULID, row.Name, row.Description, map[string]any{"color": row.Color}, a.at(&row.UpdatedAt)})
	}

	return err
}
