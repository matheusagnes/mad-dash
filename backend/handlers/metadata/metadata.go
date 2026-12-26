// Package metadata is where administrators say how the tables of a customer are shown.
package metadata

import (
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/catalog"
	"app/content"
	"app/engine/meaning"
	engine "app/engine/model"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

type columnOverride struct {
	DisplayName   *string               `json:"displayName"`
	Description   *string               `json:"description"`
	Hidden        bool                  `json:"hidden"`
	SemanticType  *string               `json:"semanticType"`
	FormatOptions *engine.FormatOptions `json:"formatOptions"`
	ReadAs        *engine.ReadAs        `json:"readAs,omitzero"`
	FKTable       *string               `json:"fkTable"`
	FKKeyColumn   *string               `json:"fkKeyColumn"`
	FKLabelColumn *string               `json:"fkLabelColumn"`
	OrphanedAt    *string               `json:"orphanedAt"`
}

// Show answers whoever may see the data source: the names are for everybody.
func Show(r *web.Request) *web.Response {
	source, _, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	known, err := of(r, source)
	if err != nil {
		return web.Fail(err)
	}

	tables, columns := map[string]models.TableMetadataSummary{}, map[string]map[string]columnOverride{}
	orphanedTables, orphanedColumns := 0, 0
	for name, t := range known.Tables {
		shown := t.Summary()
		shown.Table = ""
		tables[name] = shown
		if t.OrphanedAt != nil {
			orphanedTables++
		}
	}
	for table, all := range known.Columns {
		columns[table] = map[string]columnOverride{}
		for name, c := range all {
			columns[table][name] = columnOverride{
				c.DisplayName, c.Description, c.Hidden, c.SemanticType, c.Options(), c.ReadAs(),
				c.FKTable, c.FKKeyColumn, c.FKLabelColumn, api.Time(c.OrphanedAt),
			}
			if c.OrphanedAt != nil {
				orphanedColumns++
			}
		}
	}

	return api.WithMeta(struct {
		DataSource struct {
			ULID   string `json:"ulid"`
			Name   string `json:"name"`
			Engine string `json:"engine"`
		} `json:"dataSource"`
		Tables  map[string]models.TableMetadataSummary `json:"tables"`
		Columns map[string]map[string]columnOverride   `json:"columns"`
	}{
		DataSource: struct {
			ULID   string `json:"ulid"`
			Name   string `json:"name"`
			Engine string `json:"engine"`
		}{source.ULID, source.Name, source.Engine},
		Tables: tables, Columns: columns,
	}, struct {
		OrphanedTables  int    `json:"orphanedTables"`
		OrphanedColumns int    `json:"orphanedColumns"`
		Fingerprint     string `json:"fingerprint"`
	}{orphanedTables, orphanedColumns, known.Fingerprint})
}

type table struct {
	Name         string  `json:"name"`
	Type         string  `json:"type"`
	ColumnsCount int     `json:"columnsCount"`
	RowEstimate  *int64  `json:"rowEstimate"`
	DisplayName  *string `json:"displayName"`
	Description  *string `json:"description"`
	Hidden       bool    `json:"hidden"`
	Internal     bool    `json:"internal"`
	Library      bool    `json:"library"`
	Kind         *string `json:"kind"`
	LabelColumn  *string `json:"labelColumn"`
	// Owner is left out of a list.
	Owner *content.Person `json:"owner,omitzero"`
}

func describe(t *models.BrowseTable, known *catalog.Metadata) table {
	said := known.Table(t.TableTitle)

	return table{
		t.TableTitle, t.TableType, t.ColumnsCount, t.RowEstimate, said.DisplayName, said.Description,
		said.Hidden, said.Internal, said.InLibrary, said.Kind, said.LabelColumn, nil,
	}
}

const longestPage = 200

func Tables(r *web.Request) *web.Response {
	source, data, err := describing(r,
		input.F("q", "sometimes|nullable|string|max:120"),
		input.F("hidden", "sometimes|nullable|string", input.In("all", "hidden", "visible")),
		input.F("page", "sometimes|integer|min:1"),
		input.F("perPage", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	known, err := of(r, source)
	if err != nil {
		return web.Fail(err)
	}
	query := catalog.Tables(r, source).WhereContainsIf(data.String("q") != "", "table_name", data.String("q")).OrderBy("table_name")
	switch data.String("hidden") {
	case "hidden":
		query = query.WhereIn("table_name", known.HiddenTables())
	case "visible":
		query = query.WhereNotIn("table_name", known.HiddenTables())
	}
	size := 50
	if n := data.IntOrNil("perPage"); n != nil {
		size = int(min(*n, longestPage))
	}
	page, err := query.Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	type listed struct {
		table
		CustomizedColumns int `json:"customizedColumns"`
		HiddenColumns     int `json:"hiddenColumns"`
	}
	shown := make([]listed, len(page.Items()))
	for i := range page.Items() {
		t := &page.Items()[i]
		shown[i] = listed{describe(t, known), len(known.Columns[t.TableTitle]), known.HiddenColumns(t.TableTitle)}
	}

	return api.Page(page, shown)
}

func Columns(r *web.Request) *web.Response {
	source, data, err := describing(r, input.F("table", "required|string|max:191"))
	if err != nil {
		return web.Fail(err)
	}
	t, err := catalog.Tables(r, source).WhereEq("table_name", data.String("table")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	known, err := of(r, source)
	if err != nil {
		return web.Fail(err)
	}
	columns, err := t.Columns()
	if err != nil {
		return web.Fail(err)
	}
	owner := known.Table(t.TableTitle).OwnerID
	people, err := content.People(r, owner)
	if err != nil {
		return web.Fail(err)
	}
	described := describe(&t, known)
	if owner != nil {
		described.Owner = people[*owner]
	}
	type column struct {
		Name                string                `json:"name"`
		NativeType          string                `json:"nativeType"`
		Type                engine.FieldType      `json:"type"`
		IsPrimary           bool                  `json:"isPrimary"`
		IsForeign           bool                  `json:"isForeign"`
		SemanticTypeOptions []string              `json:"semanticTypeOptions"`
		DisplayName         *string               `json:"displayName"`
		Description         *string               `json:"description"`
		Hidden              bool                  `json:"hidden"`
		SemanticType        *string               `json:"semanticType"`
		FormatOptions       *engine.FormatOptions `json:"formatOptions"`
		ReadAs              *engine.ReadAs        `json:"readAs,omitzero"`
		Found               *engine.ReadAs        `json:"found,omitzero"` // what its values are, which readAs changes
		FK                  *models.ForeignKey    `json:"fk"`
		NotAdditive         bool                  `json:"notAdditive,omitzero"`
	}
	shown := make([]column, len(columns))
	for i, c := range columns {
		said, of := known.Column(t.TableTitle, c.Name), meaning.Type(c.Type)
		shown[i] = column{
			c.Name, c.Type, of, c.IsPrimary, c.IsForeign, engine.Meanings(of),
			said.DisplayName, said.Description, said.Hidden, said.SemanticType, said.Options(), said.ReadAs(), c.ReadAs, said.ForeignKey(), said.NotAdditive,
		}
	}

	return api.WithMeta(struct {
		Table   table    `json:"table"`
		Columns []column `json:"columns"`
	}{described, shown}, map[string]int{"total": len(shown)})
}

// Orphans are about tables and columns that the database does not have any more. They
// are kept, because a table that is made again comes and goes.
func Orphans(r *web.Request) *web.Response {
	source, _, err := describing(r)
	if err != nil {
		return web.Fail(err)
	}
	tables, err := tenant.Query[models.TableMetadata](r).WhereEq("data_source_id", source.ID).WhereNotNull("orphaned_at").
		OrderBy("table_name").Limit(longestPage).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	columns, err := tenant.Query[models.ColumnMetadata](r).WhereEq("data_source_id", source.ID).WhereNotNull("orphaned_at").
		OrderBy("table_name").OrderBy("column_name").Limit(longestPage).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := struct {
		Tables  []models.TableMetadataSummary  `json:"tables"`
		Columns []models.ColumnMetadataSummary `json:"columns"`
	}{[]models.TableMetadataSummary{}, []models.ColumnMetadataSummary{}}
	for i := range tables {
		shown.Tables = append(shown.Tables, tables[i].Summary())
	}
	for i := range columns {
		shown.Columns = append(shown.Columns, columns[i].Summary())
	}

	return api.WithMeta(shown, counted{int64(len(tables)), int64(len(columns))})
}

type counted struct {
	Tables  int64 `json:"tables"`
	Columns int64 `json:"columns"`
}

func Update(r *web.Request) *web.Response {
	name, note := "sometimes|nullable|string|max:191", "sometimes|nullable|string|max:1000"
	source, data, err := describing(r,
		input.F("table", "required|string|max:191"),
		input.F("attributes", "sometimes|nullable|array"),
		input.F("attributes.displayName", name),
		input.F("attributes.description", note),
		input.F("attributes.hidden", "sometimes|boolean"),
		input.F("attributes.internal", "sometimes|boolean"),
		input.F("attributes.library", "sometimes|boolean"),
		input.F("attributes.kind", "sometimes|nullable|string", input.In(models.TableKinds...)),
		input.F("attributes.ownerUlid", "sometimes|nullable|string|max:26"),
		input.F("attributes.labelColumn", name),
		input.F("columns", "sometimes|array|max:500"),
		input.F("columns.*.column", "required|string|max:191"),
		input.F("columns.*.displayName", name),
		input.F("columns.*.description", note),
		input.F("columns.*.hidden", "sometimes|boolean"),
		input.F("columns.*.notAdditive", "sometimes|boolean"),
		input.F("columns.*.semanticType", "sometimes|nullable|string|max:32"),
		input.F("columns.*.formatOptions", "sometimes|nullable|array"),
		input.F("columns.*.readAs", "sometimes|nullable|array"),
		input.F("columns.*.readAs.type", "sometimes|nullable|string|max:16"),
		input.F("columns.*.readAs.read", "sometimes|nullable|string|max:16"),
		input.F("columns.*.fk", "sometimes|nullable|array"),
		input.F("columns.*.fk.table", name),
		input.F("columns.*.fk.keyColumn", name),
		input.F("columns.*.fk.labelColumn", name),
	)
	if err != nil {
		return web.Fail(err)
	}
	attributes, _ := data.Get("attributes")
	patches, _ := data.Get("columns")
	var columns []any
	for _, patch := range ordered.Entries(patches) {
		columns = append(columns, patch)
	}
	edited, err := catalog.Edit(r, source, data.String("table"), attributes, columns)
	if err != nil {
		return web.Fail(err)
	}
	known, err := of(r, source)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(edited, map[string]string{"fingerprint": known.Fingerprint})
}

// Destroy goes back to how the database has a table, or one of its columns.
func Destroy(r *web.Request) *web.Response {
	source, data, err := describing(r, input.F("table", "required|string|max:191"), input.F("column", "sometimes|nullable|string|max:191"))
	if err != nil {
		return web.Fail(err)
	}
	if err := catalog.Reset(r, source, data.String("table"), data.String("column")); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func Prune(r *web.Request) *web.Response {
	source, _, err := describing(r)
	if err != nil {
		return web.Fail(err)
	}
	tables, columns, err := catalog.Prune(r, source)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(counted{tables, columns})
}

// read finds the source before it looks at the input: who may not see it learns nothing.
func read(r *web.Request, fields ...input.Field) (*models.DataSource, input.Data, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, input.Data{}, err
	}
	source, err := catalog.Sources(r, may).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return nil, input.Data{}, err
	}
	data, err := input.Read(r)
	if err != nil {
		return nil, data, err
	}
	data, err = data.Validate(r, fields...)

	return &source, data, err
}

// describing is read for whoever takes care of the source: administrators, analysts, and the
// people who decide who has access to it. Nobody describes tables that the rules about rows
// only show them a part of.
func describing(r *web.Request, fields ...input.Field) (*models.DataSource, input.Data, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, input.Data{}, err
	}
	source, data, err := read(r, fields...)
	if source != nil && !tenant.Can(r, models.DataAbility) && !may.Manage(models.DataSourceSubject, source.ID) {
		return nil, data, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.",
			map[string]string{"requiredRole": string(models.Admin), "requiredAbility": string(models.DataAbility)})
	}
	if source != nil {
		if refused := rowaccess.MustReadAll(r, source); refused != nil {
			return nil, data, refused
		}
	}

	return source, data, err
}

func of(r *web.Request, source *models.DataSource) (*catalog.Metadata, error) {
	known, err := catalog.Of(r, source.ID)
	if err != nil {
		return nil, err
	}
	shown, err := rowaccess.Known(r, *source)
	if err == nil {
		known[source.ID].Narrow(shown[source.ID])
		known[source.ID].ForReaders(r)
	}

	return known[source.ID], err
}
