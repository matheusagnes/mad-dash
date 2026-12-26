// Package browse shows the tables of the customers and what is in them, for whoever has
// no model of them yet.
package browse

import (
	"context"

	"go.laravel.com/web"

	"app/api"
	"app/catalog"
	"app/content"
	"app/engine/meaning"
	engine "app/engine/model"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
)

type source struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Engine      string  `json:"engine"`
	Status      string  `json:"status"`
	TablesCount int     `json:"tablesCount"`
	SyncedAt    *string `json:"syncedAt"`
	Cold        bool    `json:"cold"` // nobody read its tables yet
}

func Sources(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := catalog.Sources(r, may).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := describe(r, found...)
	if err != nil {
		return web.Fail(err)
	}
	meta := struct {
		Total int `json:"total"`
		Cold  int `json:"cold"`
	}{Total: len(shown)}
	for _, one := range shown {
		if one.Cold {
			meta.Cold++
		}
	}

	return api.WithMeta(shown, meta)
}

func describe(ctx context.Context, found ...models.DataSource) ([]source, error) {
	known, err := catalog.Summaries(ctx, found...)
	if err != nil {
		return nil, err
	}
	shown := make([]source, len(found))
	for i, s := range found {
		tables := known[s.ID]
		shown[i] = source{s.ULID, s.Name, s.Engine, s.Status, tables.Tables, api.Time(tables.At), tables.At == nil}
	}

	return shown, nil
}

func Sync(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := catalog.Sources(r, may).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	schema, err := services.From(r).Databases.Schema(r, &found, refresh(data))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := describe(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(shown[0], struct {
		TablesCount int     `json:"tablesCount"`
		SyncedAt    *string `json:"syncedAt"`
		Cached      bool    `json:"cached"`
	}{len(schema.Tables), api.Time(&schema.At), schema.Cached})
}

// refresh is written as 1 or true in an address.
func refresh(data input.Data) bool {
	return data.Bool("refresh") || data.String("refresh") == "true"
}

type table struct {
	DataSource struct {
		ULID   string `json:"ulid"`
		Name   string `json:"name"`
		Engine string `json:"engine"`
	} `json:"dataSource"`
	Schema        *string `json:"schema"`
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	RowEstimate   *int64  `json:"rowEstimate"`
	ColumnsCount  int     `json:"columnsCount"`
	SyncedAt      *string `json:"syncedAt"`
	DisplayName   *string `json:"displayName"`
	Description   *string `json:"description"`
	HiddenColumns int     `json:"hiddenColumns"`
	Kind          *string `json:"kind"`
	Internal      bool    `json:"internal"`
	Library       bool    `json:"library"`
}

func row(s *models.DataSource, t *models.BrowseTable, known *catalog.Metadata) table {
	said := known.Table(t.TableTitle)
	shown := table{
		Schema: t.SchemaName, Name: t.TableTitle, Type: t.TableType, RowEstimate: t.RowEstimate, ColumnsCount: t.ColumnsCount,
		SyncedAt: api.Time(t.SyncedAt), DisplayName: said.DisplayName, Description: said.Description, HiddenColumns: known.HiddenColumns(t.TableTitle),
		Kind: said.Kind, Internal: said.Internal, Library: said.InLibrary,
	}
	shown.DataSource.ULID, shown.DataSource.Name, shown.DataSource.Engine = s.ULID, s.Name, s.Engine

	return shown
}

func Tables(r *web.Request) *web.Response {
	const longestPage = 100
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("datasource", "sometimes|nullable|string|max:64"),
		input.F("q", "sometimes|nullable|string|max:120"),
		input.F("library", "sometimes|boolean"),
		input.F("page", "sometimes|integer|min:1"),
		input.F("perPage", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := catalog.Sources(r, may).WhereEqIf(data.String("datasource") != "", "ulid", data.String("datasource")).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(found) == 0 && data.String("datasource") != "" {
		return web.Fail(api.NotFound())
	}
	sources, ids := map[int64]*models.DataSource{}, []int64{}
	for i := range found {
		sources[found[i].ID], ids = &found[i], append(ids, found[i].ID)
	}

	size := services.From(r).Settings.BrowseRows
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(min(*n, longestPage))
	}
	scopes, err := rowaccess.Known(r, found...)
	if err != nil {
		return web.Fail(err)
	}
	search, err := catalog.Search(r, scopes, data.String("q"))
	if err != nil {
		return web.Fail(err)
	}
	if data.Bool("library") {
		search = catalog.InLibrary(r, search)
	}
	page, err := search.Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	known, err := catalog.Of(r, ids...)
	if err != nil {
		return web.Fail(err)
	}
	for id, scope := range scopes {
		known[id].Narrow(scope)
	}
	uncounted, err := rowaccess.Uncounted(r, found...)
	if err != nil {
		return web.Fail(err)
	}
	type matched struct {
		table
		MatchedColumns []string `json:"matchedColumns"`
	}
	shown := make([]matched, len(page.Items()))
	for i := range page.Items() {
		t := &page.Items()[i]
		if uncounted[t.DataSourceID] {
			t.RowEstimate = nil
		}
		if err := catalog.Narrow(t, scopes[t.DataSourceID]); err != nil {
			return web.Fail(err)
		}
		columns, err := known[t.DataSourceID].Matching(t, data.String("q"))
		if err != nil {
			return web.Fail(err)
		}
		shown[i] = matched{row(sources[t.DataSourceID], t, known[t.DataSourceID]), columns}
	}

	return api.Page(page, shown)
}

// Dictionary says what a table and each of its columns are, without asking the database.
func Dictionary(r *web.Request) *web.Response {
	prober, _, err := prober(r)
	if err != nil {
		return web.Fail(err)
	}
	columns, err := prober.Table.Columns()
	if err != nil {
		return web.Fail(err)
	}
	type column struct {
		Name         string             `json:"name"`
		Label        string             `json:"label"`
		Description  *string            `json:"description"`
		NativeType   string             `json:"nativeType"`
		Type         engine.FieldType   `json:"type"`
		SemanticType *string            `json:"semanticType"`
		IsPrimary    bool               `json:"isPrimary"`
		NotAdditive  bool               `json:"notAdditive"`
		FK           *models.ForeignKey `json:"fk"`
	}
	name := prober.Table.TableTitle
	shown := []column{}
	for _, c := range columns {
		if said := prober.Metadata.Column(name, c.Name); !said.Hidden {
			shown = append(shown, column{
				c.Name, said.Label(), said.Description, c.Type, meaning.Type(c.Type, c.Name), said.SemanticType, c.IsPrimary, said.NotAdditive, said.ForeignKey(),
			})
		}
	}
	owner := prober.Metadata.Table(name).OwnerID
	people, err := content.People(r, owner)
	if err != nil {
		return web.Fail(err)
	}
	answer := struct {
		Table   table           `json:"table"`
		Owner   *content.Person `json:"owner"`
		Columns []column        `json:"columns"`
	}{Table: row(prober.Source, prober.Table, prober.Metadata), Columns: shown}
	if owner != nil {
		answer.Owner = people[*owner]
	}

	return api.OK(answer)
}

func Preview(r *web.Request) *web.Response {
	prober, _, err := prober(r)
	if err != nil {
		return web.Fail(err)
	}
	preview, err := prober.Preview(r)
	if err != nil {
		return web.Fail(err)
	}
	type meta struct {
		RowCount        int    `json:"rowCount"`
		Limit           int    `json:"limit"`
		Truncated       bool   `json:"truncated"`
		TruncatedCells  bool   `json:"truncatedCells"`
		ExecMS          int64  `json:"execMs"`
		HiddenColumns   *int   `json:"hiddenColumns,omitzero"`
		RemappedColumns *int   `json:"remappedColumns,omitzero"`
		RowEstimate     *int64 `json:"rowEstimate"`
		Estimated       bool   `json:"estimated"`
	}
	about := meta{
		RowCount: len(preview.Rows), Limit: prober.Limits.Rows, Truncated: preview.Truncated, TruncatedCells: preview.Capped,
		ExecMS: preview.Took.Milliseconds(), RowEstimate: prober.Table.RowEstimate, Estimated: true,
	}
	if !prober.Metadata.Empty() {
		about.HiddenColumns, about.RemappedColumns = &preview.Hidden, &preview.Labeled
	}

	return api.WithMeta(struct {
		Table   table            `json:"table"`
		Columns []catalog.Column `json:"columns"`
		Rows    [][]any          `json:"rows"`
	}{row(prober.Source, prober.Table, prober.Metadata), preview.Columns, preview.Rows}, about)
}

func Profile(r *web.Request) *web.Response {
	prober, data, err := prober(r)
	if err != nil {
		return web.Fail(err)
	}
	profile, err := prober.Profile(r, refresh(data))
	if err != nil {
		return web.Fail(err)
	}
	type counted struct {
		Status  string                   `json:"status"`
		Columns []catalog.ProfiledColumn `json:"columns"`
	}
	switch profile.Status {
	case catalog.TooWide:
		return api.WithMeta(counted{profile.Status, []catalog.ProfiledColumn{}}, struct {
			ColumnsCount    int  `json:"columnsCount"`
			SkipOverColumns int  `json:"skipOverColumns"`
			Sampled         bool `json:"sampled"`
		}{prober.Table.ColumnsCount, prober.Limits.WidestTable, false})
	case catalog.Unavailable:
		return api.WithMeta(counted{profile.Status, []catalog.ProfiledColumn{}}, struct {
			Reason  string `json:"reason"`
			Sampled bool   `json:"sampled"`
		}{profile.Reason, false})
	}
	cached := "miss"
	if profile.Cached {
		cached = "hit"
	}

	return api.WithMeta(counted{profile.Status, profile.Columns}, struct {
		Sampled         bool   `json:"sampled"`
		SampleRows      int    `json:"sampleRows"`
		ProfiledColumns int    `json:"profiledColumns"`
		ColumnsCount    int    `json:"columnsCount"`
		ExecMS          int64  `json:"execMs"`
		ElapsedMS       int64  `json:"elapsedMs"`
		BudgetExceeded  bool   `json:"budgetExceeded"`
		Cache           string `json:"cache"`
	}{
		true, prober.Limits.SampleRows, len(profile.Columns), prober.Table.ColumnsCount,
		profile.Took.Milliseconds(), profile.Took.Milliseconds(), profile.Took > prober.Limits.Slow, cached,
	})
}

func prober(r *web.Request) (*catalog.Prober, input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, data, err
	}
	asked, err := data.Validate(r, input.F("datasource", "required|string|max:64"), input.F("table", "required|string|max:191"))
	if err != nil {
		return nil, data, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, data, err
	}
	s, t, known, err := catalog.Find(r, may, asked.String("datasource"), asked.String("table"))
	if err != nil {
		return nil, data, err
	}
	if err := may.MustAsk(s.ID, false); err != nil {
		return nil, data, err
	}
	own := services.From(r)

	return &catalog.Prober{Databases: own.Databases, Source: s, Table: t, Metadata: known, Limits: own.Settings.Probe}, data, nil
}
