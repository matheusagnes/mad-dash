// Package rowpolicies is where administrators decide which rows of a data source each
// member reads. Every change is reviewed first, and the review is only good for exactly
// what was reviewed. Nothing here turns the protection on.
package rowpolicies

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"regexp"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/audit"
	"app/customers"
	semantic "app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
)

const previewRows = 20

type savedRule struct {
	Name   string  `json:"name"`
	Schema *string `json:"schema"`
	Mode   string  `json:"mode"`
	Column *string `json:"column,omitzero"`
	// Attribute of each member whose values open rows too.
	Attribute *string       `json:"attribute,omitzero"`
	Grants    []savedGrant  `json:"grants,omitzero"`
	Hidden    []savedColumn `json:"hidden,omitzero"`
}

// savedColumn is hidden from the groups, or from everybody else.
type savedColumn struct {
	Column   string   `json:"column"`
	Everyone bool     `json:"everyone"`
	Groups   []string `json:"groups"`
}

type savedGrant struct {
	User   string `json:"user,omitzero"`
	Group  string `json:"group,omitzero"`
	Every  bool   `json:"every,omitzero"` // row, whatever its value
	Values []any  `json:"values"`
}

type table struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Eligible bool     `json:"eligible"` // whether a rule can name it
	Columns  []column `json:"columns"`
}

type column struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	InputKind string `json:"inputKind"`
}

type person struct {
	models.GroupMember
	Role   models.Role `json:"role"`
	Active bool        `json:"active"`
}

type name struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	// Part is team or people, in the groups of a customer.
	Part *string `json:"part,omitzero"`
}

// Show also works when the database of the customer does not answer: an administrator has
// to be able to take an access away then too.
func Show(r *web.Request) *web.Response {
	source, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	now, err := current(r, source)
	if err != nil {
		return web.Fail(err)
	}
	members, err := tenant.Query[models.Membership](r).With("user").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	groups, err := tenant.Query[models.AccessGroup](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	baseline, err := now.baseline(r)
	if err != nil {
		return web.Fail(err)
	}
	reviewed, err := rowaccess.Reviewed(source)
	if err != nil {
		return web.Fail(err)
	}

	people := make([]person, len(members))
	users, named := map[int64]string{}, map[int64]string{}
	for i, m := range members {
		users[m.UserID] = m.User.ULID
		people[i] = person{
			models.GroupMember{ULID: m.User.ULID, Name: m.User.Name, Email: m.User.Email}, m.Role,
			m.DeactivatedAt == nil && m.User.DeactivatedAt == nil,
		}
	}
	slices.SortStableFunc(people, func(a, b person) int { return cmp.Compare(a.Name, b.Name) })
	names := make([]name, len(groups))
	for i, group := range groups {
		names[i], named[group.ID] = name{group.ULID, group.Name, group.Part}, group.ULID
	}
	rules := now.saved(users, named)
	tables, schema, err := catalog(r, source)
	available := err == nil
	if !available {
		tables = []table{}
	}

	return api.OK(struct {
		Source             name        `json:"source"`
		Enabled            bool        `json:"enabled"`
		RoleAttribute      *string     `json:"roleAttribute"`
		ConnectionReviewed bool        `json:"connectionReviewed"`
		Baseline           string      `json:"baseline"`
		Rules              []savedRule `json:"rules"`
		InvalidStoredRules bool        `json:"invalidStoredRules"`
		DefaultSchema      *string     `json:"defaultSchema"`
		SchemaAvailable    bool        `json:"schemaAvailable"`
		Tables             []table     `json:"tables"`
		Members            []person    `json:"members"`
		Groups             []name      `json:"groups"`
	}{
		Source: name{ULID: source.ULID, Name: source.Name}, Enabled: source.RowSecurityEnabled, RoleAttribute: source.RoleAttribute, ConnectionReviewed: reviewed,
		Baseline: baseline, Rules: rules, DefaultSchema: schema, SchemaAvailable: available, Tables: tables,
		Members: people, Groups: names,
	})
}

func catalog(ctx context.Context, source *models.DataSource) ([]table, *string, error) {
	databases := services.From(ctx).Databases
	found, err := databases.Introspect(ctx, source, false)
	if err != nil {
		return nil, nil, err
	}
	schema, err := defaultSchema(ctx, source)
	if err != nil {
		return nil, nil, err
	}
	imported, err := rowaccess.Imported(ctx, source)
	if err != nil {
		return nil, nil, err
	}
	tables := make([]table, len(found.Tables))
	for i, t := range found.Tables {
		_, ok := imported[t.Name]
		tables[i] = table{t.Name, t.Type, semantic.IsIdentifier(t.Name) && (ok || imported == nil), []column{}}
		for _, c := range t.Columns {
			if semantic.IsIdentifier(c.Name) {
				tables[i].Columns = append(tables[i].Columns, column{c.Name, c.Type, rowaccess.InputKind(c.Type)})
			}
		}
	}

	return tables, schema, nil
}

func defaultSchema(ctx context.Context, source *models.DataSource) (*string, error) {
	schema, err := services.From(ctx).Databases.DefaultSchema(ctx, source)
	if err != nil || schema == "" {
		return nil, err
	}

	return &schema, nil
}

// Review checks a proposal, and returns the token to preview or save it.
func Review(r *web.Request) *web.Response {
	_, _, proposed, err := propose(r)
	if err != nil {
		return web.Fail(err)
	}
	reviewed, err := rowaccess.Reviewed(proposed.source)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		ReviewToken        string  `json:"reviewToken"`
		Rules              any     `json:"rules"`
		DefaultSchema      *string `json:"defaultSchema"`
		RulesCount         int     `json:"rulesCount"`
		Enabled            bool    `json:"enabled"`
		ConnectionReviewed bool    `json:"connectionReviewed"`
	}{proposed.token, proposed.sent, proposed.schema, len(proposed.rules), proposed.source.RowSecurityEnabled, reviewed})
}

// Update replaces every rule of the source.
func Update(r *web.Request) *web.Response {
	data, _, proposed, err := propose(r, token, input.F(customers.ConfirmField, "sometimes|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	if !proposed.is(data.String("reviewToken")) {
		return web.Fail(stale("review_stale"))
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		// Two administrators saving at once, or one saving while people change.
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := proposed.unchanged(ctx); err != nil {
			return err
		}

		readers, err := customers.ReadersOf(ctx, proposed.source)
		if err != nil {
			return err
		}
		before := customers.Rows{Source: proposed.source, ByRules: proposed.source.RowSecurityEnabled && !proposed.source.ByRole(), Rules: proposed.state.Rules, PerCustomer: proposed.source.PerCustomer}
		after := before
		after.Rules = proposed.rules
		opened := after.Opened(&before, readers)
		if err := customers.MustConfirm(opened, data.Bool(customers.ConfirmField)); err != nil {
			return err
		}
		if err := proposed.save(ctx); err != nil {
			return err
		}
		details := audit.Details{"rules": len(proposed.rules)}
		if len(opened) > 0 {
			details["shared"] = len(opened)
		}

		return audit.Record(ctx, models.DataRulesChanged, audit.OfDataSource(proposed.source), details)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		RulesCount int  `json:"rulesCount"`
		Enabled    bool `json:"enabled"`
	}{len(proposed.rules), proposed.source.RowSecurityEnabled})
}

func (p *proposal) save(ctx context.Context) error {
	if _, err := tenant.Query[models.DataSourceRowRule](ctx).WhereEq("data_source_id", p.source.ID).Delete(ctx); err != nil {
		return err
	}
	for _, rule := range p.rules {
		row := models.DataSourceRowRule{
			DataSourceID: p.source.ID, Table: rule.Name, Mode: rule.Mode, ColumnName: rule.Column, AttributeName: rule.Attribute,
		}
		if rule.Column != nil {
			row.ColumnType = &rule.Type
		}
		if len(rule.Hidden) > 0 {
			columns, err := json.Marshal(rule.Known)
			if err != nil {
				return err
			}
			row.KnownColumns = new(string(columns))
		}
		if rule.Schema != nil {
			row.SchemaName = *rule.Schema
		}
		if err := tenant.Create(ctx, &row); err != nil {
			return err
		}
		if err := hide(ctx, row.ID, rule.Hidden); err != nil {
			return err
		}
		if len(rule.Grants) == 0 {
			continue
		}
		grants := make([]models.DataSourceRowGrant, len(rule.Grants))
		for i, grant := range rule.Grants {
			values, err := json.Marshal(grant.Values)
			if err != nil {
				return err
			}
			grants[i] = models.DataSourceRowGrant{
				OrganizationID: row.OrganizationID, RowRuleID: row.ID,
				UserID: grant.User, AccessGroupID: grant.Group, AllowedValues: string(values), EveryRow: grant.Every,
			}
		}
		if err := model.InsertMany(ctx, grants); err != nil {
			return err
		}
	}

	return nil
}

func hide(ctx context.Context, rule int64, columns []rowaccess.Hidden) error {
	for _, hidden := range columns {
		column := models.DataSourceHiddenColumn{RowRuleID: rule, ColumnName: hidden.Column, Everyone: hidden.Everyone}
		if err := tenant.Create(ctx, &column); err != nil {
			return err
		}
		for _, group := range hidden.Groups {
			err := db.Table("data_source_hidden_column_groups").
				Insert(ctx, db.Values{"organization_id": column.OrganizationID, "hidden_column_id": column.ID, "access_group_id": group})
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// Preview shows the administrator the first rows that a member would read of a table with
// the proposed rules. It saves nothing.
func Preview(r *web.Request) *web.Response {
	data, databases, proposed, err := propose(r, token,
		input.F("person", "required|string|size:26"),
		input.F("tableIndex", "required|integer|min:0|max:255"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if !proposed.is(data.String("reviewToken")) {
		return web.Fail(stale("review_stale"))
	}
	ulid, index := data.String("person"), int(*data.IntOrNil("tableIndex"))
	at := slices.IndexFunc(proposed.state.Members, func(m member) bool { return m.ULID == ulid })
	if at < 0 {
		return web.Fail(invalid("person", "subject_not_active"))
	}
	if index >= len(proposed.rules) {
		return web.Fail(invalid("tableIndex", "table_not_in_schema"))
	}
	who, rule := proposed.state.Members[at], proposed.rules[index]
	sees := func() (bool, error) {
		may, err := permissions.For(r, who.ID, who.Role)

		return err == nil && may.See(models.DataSourceSubject, proposed.source.ID), err
	}
	allowed, err := sees()
	if err != nil {
		return web.Fail(err)
	}

	mode, rows := proposed.rowsOf(who, rule)
	shown := &sources.Answer{Columns: []sources.Column{}, Rows: [][]any{}}
	switch {
	case !allowed:
		mode = "no_resource_access"
	case mode == "no_column" || mode == "no_table":
	default:
		scope, err := sqlgen.NewRowScope([]sqlgen.TableRows{rows})
		if err != nil {
			return web.Fail(err)
		}
		name := rule.Name
		if rule.Schema != nil {
			name = *rule.Schema + "." + name
		}
		shown, err = databases.Read(r, proposed.source, sources.Origin{Name: "policy_preview"}, sources.Keep{},
			func(*sqlgen.RowScope) (*sqlgen.Query, error) {
				return sqlgen.Preview(scope, name, proposed.source.Engine, previewRows)
			})
		if err != nil {
			return web.Fail(err)
		}
	}
	// Something may have changed while the database of the customer answered.
	if err := proposed.unchanged(r); err != nil {
		return web.Fail(err)
	}
	if still, err := sees(); err != nil || still != allowed {
		return web.Fail(cmp.Or(err, stale("review_stale")))
	}

	type meta struct {
		Limit          int  `json:"limit"`
		RowCount       int  `json:"rowCount"`
		Truncated      bool `json:"truncated"`
		TruncatedCells bool `json:"truncatedCells"`
	}

	return api.OK(struct {
		Person     string           `json:"person"`
		TableIndex int              `json:"tableIndex"`
		Mode       string           `json:"mode"`
		Columns    []sources.Column `json:"columns"`
		Rows       [][]any          `json:"rows"`
		Meta       meta             `json:"meta"`
	}{ulid, index, mode, shown.Columns, shown.Rows, meta{previewRows, len(shown.Rows), shown.Truncated, shown.Capped}})
}

// rowsOf is what a member reads of the table of a rule, and why.
func (p *proposal) rowsOf(who member, rule rowaccess.Rule) (string, sqlgen.TableRows) {
	if who.Role.Includes(models.Admin) {
		every := sqlgen.TableRows{Name: rule.Name, All: true}
		if rule.Schema != nil {
			every.Schema = *rule.Schema
		}

		return "administrator", every
	}
	rows, any := rule.For(p.state.reader(who.ID), p.source.Engine)
	switch {
	case !any && rule.Mode == "chosen" && (rows.Columns == nil || len(rows.Columns) > 0):
		return "no_table", rows
	case !any:
		return "no_column", rows
	case rows.All:
		return "all", rows
	case len(rows.Values) == 0:
		return "no_assignment", rows
	}

	return "filtered", rows
}

func find(r *web.Request) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", r.PathValue("ulid")).First(r)

	return &source, err
}

var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

var token = input.F("reviewToken", "required|string", input.Matching(digest.MatchString))

// propose reads the proposal of a request, and checks it against the source as it is now.
func propose(r *web.Request, more ...input.Field) (input.Data, *sources.Databases, *proposal, error) {
	databases := services.From(r).Databases
	// Trimming a value here would open other rows than the ones that somebody reviewed.
	data, err := input.ReadExact(r)
	if err != nil {
		return data, nil, nil, err
	}
	identifier := input.Matching(semantic.IsIdentifier)
	valid, err := data.Validate(r, append([]input.Field{
		input.F("rules", "present|array|list|max:256"),
		input.F("baseline", "required|string", input.Matching(digest.MatchString)),
		input.F("rules.*", "required|array:name,schema,mode,column,attribute,grants,hidden"),
		input.F("rules.*.name", "required|string", identifier),
		input.F("rules.*.schema", "nullable|string", identifier),
		input.F("rules.*.mode", "required", input.In("all", "chosen", "filter")),
		input.F("rules.*.column", "nullable|string", identifier),
		input.F("rules.*.attribute", "nullable|string", input.Matching(attributes.IsName)),
		input.F("rules.*.hidden", "sometimes|array|list|max:200"),
		input.F("rules.*.hidden.*", "required|array:column,everyone,groups"),
		input.F("rules.*.hidden.*.column", "required|string", identifier),
		input.F("rules.*.hidden.*.everyone", "required|boolean"),
		input.F("rules.*.hidden.*.groups", "present|array|list|max:100"),
		input.F("rules.*.hidden.*.groups.*", "required|string|size:26"),
		input.F("rules.*.grants", "sometimes|array|list|max:1000"),
		input.F("rules.*.grants.*", "required|array:user,group,every,values"),
		input.F("rules.*.grants.*.every", "sometimes|boolean"),
		input.F("rules.*.grants.*.user", "sometimes|string|size:26"),
		input.F("rules.*.grants.*.group", "sometimes|string|size:26"),
		input.F("rules.*.grants.*.values", "present|array|list|max:1000"),
	}, more...)...)
	if err != nil {
		return data, nil, nil, err
	}
	source, err := find(r)
	if err != nil {
		return data, nil, nil, err
	}
	sent, _ := data.Get("rules")
	proposed, err := newProposal(r, source, valid.String("baseline"), sent.([]any))

	return valid, databases, proposed, err
}

// raw decodes what the client sent for a rule, already validated.
func raw(value any) input.Data { return input.NewData(value) }

func values(of input.Data) []any {
	list, _ := of.Get("values")
	found, _ := list.([]any)

	return found
}

func list(of any) []any {
	found, _ := ordered.Simplify(of).([]any)

	return found
}
