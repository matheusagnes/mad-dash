package rowpolicies

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/db"

	"app/api"
	"app/attributes"
	semantic "app/engine/model"
	"app/engine/transport"
	"app/input"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

const (
	// of a policy, and for one member in a table
	mostValues, mostEffective = 50_000, 1000
	// that a number of JavaScript holds exactly
	mostExact = 1<<53 - 1
)

// state is everything that a review depends on in the product. When any of it changes the
// review is no longer good.
type state struct {
	Organization int64
	Source       int64
	Connection   string
	Enabled      bool
	Enforced     bool
	Role         *string // the attribute with the role of each member
	Review       *string
	Members      []member // the active ones
	Groups       []people
	Rules        []rowaccess.Rule
	// Attributes of the members, when a rule reads them.
	Attributes map[int64]attributes.Values
}

type member struct {
	ID   int64
	ULID string
	Role models.Role
}

type people struct {
	ID      int64
	ULID    string
	Members []int64
}

func current(ctx context.Context, source *models.DataSource) (*state, error) {
	organization := tenant.Organization(ctx).ID
	connection, err := rowaccess.Fingerprint(source)
	if err != nil {
		return nil, err
	}
	enforced, err := rowaccess.Enforced(ctx)
	if err != nil {
		return nil, err
	}
	now := &state{
		Organization: organization, Source: source.ID, Enforced: enforced, Connection: connection,
		Enabled: source.RowSecurityEnabled, Role: source.RoleAttribute, Review: source.RowSecurityConnectionHash,
	}
	now.Members, err = db.Select[member](ctx, `SELECT u.id, u.ulid, m.role FROM organization_user m JOIN users u ON u.id = m.user_id
		WHERE m.organization_id = ? AND m.deactivated_at IS NULL AND u.deactivated_at IS NULL ORDER BY u.id`, organization)
	if err != nil {
		return nil, err
	}

	inGroups, err := db.Select[struct {
		ID   int64
		ULID string
		User *int64
	}](ctx, `SELECT g.id, g.ulid, a.user_id AS "user" FROM access_groups g LEFT JOIN (
			SELECT m.access_group_id, m.user_id FROM access_group_members m
			JOIN organization_user o ON o.organization_id = m.organization_id AND o.user_id = m.user_id
			JOIN users u ON u.id = m.user_id
			WHERE m.organization_id = ? AND o.deactivated_at IS NULL AND u.deactivated_at IS NULL
		) a ON a.access_group_id = g.id
		WHERE g.organization_id = ? ORDER BY g.id, a.user_id`, organization, organization)
	if err != nil {
		return nil, err
	}
	for _, row := range inGroups {
		if last := len(now.Groups) - 1; last < 0 || now.Groups[last].ID != row.ID {
			now.Groups = append(now.Groups, people{row.ID, row.ULID, []int64{}})
		}
		if row.User != nil {
			group := &now.Groups[len(now.Groups)-1]
			group.Members = append(group.Members, *row.User)
		}
	}

	if now.Rules, err = rowaccess.Rules(ctx, source, nil); err != nil {
		return nil, err
	}
	now.Attributes, err = known(ctx)

	return now, err
}

// known has what the rules could read about each member.
func known(ctx context.Context) (map[int64]attributes.Values, error) {
	given, err := attributes.Given(ctx)
	winning := map[int64]attributes.Values{}
	for user, origins := range given {
		winning[user] = attributes.Winning(origins)
	}

	return winning, err
}

// reader is a member as the rules see them.
func (s *state) reader(user int64) *rowaccess.Reader {
	who := &rowaccess.Reader{User: user, Attributes: s.Attributes[user]}
	for _, group := range s.Groups {
		if slices.Contains(group.Members, user) {
			who.Groups = append(who.Groups, group.ID)
		}
	}

	return who
}

// saved writes the stored rules as a client sends them.
func (s *state) saved(users, groups map[int64]string) []savedRule {
	rules := make([]savedRule, len(s.Rules))
	for i, rule := range s.Rules {
		rules[i] = savedRule{Name: rule.Name, Schema: rule.Schema, Mode: rule.Mode}
		for _, hidden := range rule.Hidden {
			written := savedColumn{Column: hidden.Column, Everyone: hidden.Everyone, Groups: []string{}}
			for _, group := range hidden.Groups {
				written.Groups = append(written.Groups, groups[group])
			}
			rules[i].Hidden = append(rules[i].Hidden, written)
		}
		if rule.Mode == "all" {
			continue
		}
		rules[i].Column, rules[i].Attribute, rules[i].Grants = rule.Column, rule.Attribute, []savedGrant{}
		for _, grant := range rule.Grants {
			written := savedGrant{Every: grant.Every, Values: slices.Clone(grant.Values)}
			for j, value := range written.Values {
				if n, ok := value.(int64); ok && (n > mostExact || n < -mostExact) {
					written.Values[j] = strconv.FormatInt(n, 10)
				}
			}
			if grant.User != nil {
				written.User = users[*grant.User]
			} else {
				written.Group = groups[*grant.Group]
			}
			rules[i].Grants = append(rules[i].Grants, written)
		}
	}

	return rules
}

// baseline names the state for one administrator. A client sends it back with a proposal,
// so nobody overwrites what they did not see.
func (s *state) baseline(ctx context.Context) (string, error) {
	return sign(ctx, tenant.UserID(ctx), s)
}

// sign gives the same name to the same values, and only this installation can.
func sign(ctx context.Context, values ...any) (string, error) {
	written, err := json.Marshal(values, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	signature := hmac.New(sha256.New, []byte(services.From(ctx).Settings.Key))
	signature.Write(written)

	return hex.EncodeToString(signature.Sum(nil)), nil
}

// proposal is a policy that can be saved.
type proposal struct {
	source *models.DataSource
	state  *state
	sent   []any
	rules  []rowaccess.Rule
	schema *string
	token  string
}

func newProposal(ctx context.Context, source *models.DataSource, baseline string, sent []any) (*proposal, error) {
	now, err := current(ctx, source)
	if err != nil {
		return nil, err
	}
	expected, err := now.baseline(ctx)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(expected), []byte(baseline)) {
		return nil, stale("baseline_stale")
	}
	p := &proposal{source: source, state: now, sent: sent, rules: []rowaccess.Rule{}}

	// Taking every access away has to work when the database does not answer.
	var tables []transport.Table
	var imported map[string]int64
	if len(sent) > 0 {
		found, err := services.From(ctx).Databases.Introspect(ctx, source, false)
		if err != nil {
			return nil, err
		}
		tables = found.Tables
		if p.schema, err = defaultSchema(ctx, source); err != nil {
			return nil, err
		}
	}
	if imported, err = rowaccess.Imported(ctx, source); err != nil {
		return nil, err
	}

	total := 0
	for i, entry := range sent {
		rule, count, err := p.check(entry, "rules."+strconv.Itoa(i), tables, imported)
		if err != nil {
			return nil, err
		}
		if total += count; total > mostValues {
			return nil, invalid("rules", "too_many_values")
		}
		p.rules = append(p.rules, rule)
	}

	// The tables are part of the review: one can be replaced by another with the same name.
	p.token, err = sign(ctx, tenant.UserID(ctx), now, p.rules, p.schema, tables, imported)

	return p, err
}

// check reads one rule, and counts its values.
func (p *proposal) check(entry any, field string, tables []transport.Table, imported map[string]int64) (rowaccess.Rule, int, error) {
	data := raw(entry)
	rule := rowaccess.Rule{Name: data.String("name"), Schema: data.StringOrNil("schema"), Mode: data.String("mode")}
	refuse := func(at, reason string) (rowaccess.Rule, int, error) { return rule, 0, invalid(field+at, reason) }

	at := slices.IndexFunc(tables, func(t transport.Table) bool { return t.Name == rule.Name })
	if at < 0 || rule.Schema != nil && (p.schema == nil || *rule.Schema != *p.schema) {
		return refuse(".name", "table_not_in_schema")
	}
	if _, ok := imported[rule.Name]; !ok && imported != nil {
		return refuse(".name", "table_not_imported")
	}
	// One rule for the table with its schema and another without it would be two answers
	// about the same rows.
	if slices.ContainsFunc(p.rules, func(other rowaccess.Rule) bool { return other.Name == rule.Name }) {
		return refuse(".name", "duplicate_table")
	}
	if reason := p.hide(&rule, data, tables[at]); reason != "" {
		return refuse(".hidden", reason)
	}
	if rule.Mode == "all" {
		if data.Has("column") || data.Has("grants") || data.Has("attribute") {
			return refuse("", "all_has_assignments")
		}

		return rule, 0, nil
	}

	if rule.Mode == "chosen" {
		if data.Has("column") || data.Has("attribute") {
			return refuse("", "chosen_has_column")
		}
		reason := p.choose(&rule, data)
		if reason != "" {
			return refuse(".grants", reason)
		}

		return rule, 0, nil
	}

	if tables[at].Type != "table" {
		return refuse(".name", "filtered_view_unsupported")
	}
	rule.Column = data.StringOrNil("column")
	c := slices.IndexFunc(tables[at].Columns, func(c transport.Field) bool { return rule.Column != nil && c.Name == *rule.Column })
	if c < 0 || !data.Has("grants") {
		return refuse(".column", "column_or_assignments_missing")
	}
	native := tables[at].Columns[c].Type
	if _, err := rowaccess.Values(nil, native, p.source.Engine, field+".column"); err != nil {
		return rule, 0, err
	}

	rule.Type, rule.Attribute = native, data.StringOrNil("attribute")

	rule.Grants = []rowaccess.Grant{}
	total := 0
	effective := map[int64][]any{}
	if rule.Attribute != nil {
		for user, has := range p.state.Attributes {
			effective[user] = rowaccess.Typed(has[*rule.Attribute], native, p.source.Engine)
		}
	}
	granted, _ := data.Get("grants")
	for i, entry := range list(granted) {
		at := ".grants." + strconv.Itoa(i)
		grant, readers, reason := p.reader(raw(entry).StringOrNil("user"), raw(entry).StringOrNil("group"))
		if reason != "" {
			return refuse(at, reason)
		}
		if slices.ContainsFunc(rule.Grants, func(g rowaccess.Grant) bool { return same(g.User, grant.User) && same(g.Group, grant.Group) }) {
			return refuse(at, "duplicate_assignment")
		}
		var err error
		if grant.Values, err = rowaccess.Values(values(raw(entry)), native, p.source.Engine, field+at+".values"); err != nil {
			return rule, 0, err
		}
		grant.Every = raw(entry).Bool("every")
		if grant.Every && len(grant.Values) > 0 {
			return refuse(at, "every_has_values")
		}
		total += len(grant.Values)
		rule.Grants = append(rule.Grants, grant)
		for _, id := range readers {
			effective[id] = rowaccess.Union(effective[id], grant.Values)
			if len(effective[id]) > mostEffective {
				return refuse(at+".values", "effective_values_exceeded")
			}
		}
	}

	return rule, total, nil
}

// choose reads who a whole table is for. It returns why they cannot be.
func (p *proposal) choose(rule *rowaccess.Rule, data input.Data) string {
	sent, _ := data.Get("grants")
	rule.Grants = []rowaccess.Grant{}
	for _, entry := range list(sent) {
		grant, _, reason := p.reader(raw(entry).StringOrNil("user"), raw(entry).StringOrNil("group"))
		switch {
		case reason != "":
			return reason
		case len(values(raw(entry))) > 0:
			return "every_has_values"
		case slices.ContainsFunc(rule.Grants, func(g rowaccess.Grant) bool { return same(g.User, grant.User) && same(g.Group, grant.Group) }):
			return "duplicate_assignment"
		}
		grant.Every, grant.Values = true, []any{}
		rule.Grants = append(rule.Grants, grant)
	}

	return ""
}

// hide reads the columns that a rule hides. It returns why they cannot be.
func (p *proposal) hide(rule *rowaccess.Rule, data input.Data, table transport.Table) string {
	sent, _ := data.Get("hidden")
	for _, entry := range list(sent) {
		column := raw(entry)
		hidden := rowaccess.Hidden{Column: column.String("column"), Everyone: column.Bool("everyone"), Groups: []int64{}}
		if !slices.ContainsFunc(table.Columns, func(c transport.Field) bool { return c.Name == hidden.Column }) {
			return "hidden_column_missing"
		}
		if slices.ContainsFunc(rule.Hidden, func(other rowaccess.Hidden) bool { return other.Column == hidden.Column }) {
			return "hidden_column_twice"
		}
		for _, ulid := range column.Strings("groups") {
			at := slices.IndexFunc(p.state.Groups, func(g people) bool { return g.ULID == ulid })
			if at < 0 {
				return "subject_not_active"
			}
			if !slices.Contains(hidden.Groups, p.state.Groups[at].ID) {
				hidden.Groups = append(hidden.Groups, p.state.Groups[at].ID)
			}
		}
		if !hidden.Everyone && len(hidden.Groups) == 0 {
			return "hidden_from_nobody"
		}
		slices.Sort(hidden.Groups)
		rule.Hidden = append(rule.Hidden, hidden)
	}
	if len(rule.Hidden) > 0 {
		for _, column := range table.Columns {
			if semantic.IsIdentifier(column.Name) {
				rule.Known = append(rule.Known, column.Name)
			}
		}
	}

	return ""
}

// reader finds who a grant is for, and the members it reaches.
func (p *proposal) reader(user, group *string) (rowaccess.Grant, []int64, string) {
	if (user == nil) == (group == nil) {
		return rowaccess.Grant{}, nil, "assignment_subject_required"
	}
	if user != nil {
		for _, m := range p.state.Members {
			if m.ULID == *user {
				return rowaccess.Grant{User: &m.ID}, []int64{m.ID}, ""
			}
		}
	} else {
		for _, g := range p.state.Groups {
			if g.ULID == *group {
				return rowaccess.Grant{Group: &g.ID}, g.Members, ""
			}
		}
	}

	return rowaccess.Grant{}, nil, "subject_not_active"
}

func same(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func (p *proposal) is(token string) bool { return hmac.Equal([]byte(p.token), []byte(token)) }

// unchanged fails when something that the review depends on is no longer the same.
func (p *proposal) unchanged(ctx context.Context) error {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", p.source.ID).First(ctx)
	if err != nil {
		return err
	}
	now, err := current(ctx, &source)
	if err != nil {
		return err
	}
	before, err := p.state.baseline(ctx)
	if err != nil {
		return err
	}
	after, err := now.baseline(ctx)
	if err == nil && before != after {
		err = stale("review_stale")
	}

	return err
}

func invalid(field, reason string) error { return fail(http.StatusUnprocessableEntity, field, reason) }

func stale(reason string) error { return fail(http.StatusConflict, "rules", reason) }

func fail(status int, field, reason string) error {
	return api.Fail(status, api.ValidationFailed, "Review a valid row policy before saving it.",
		struct {
			Field  string `json:"field"`
			Reason string `json:"reason"`
		}{field, "row_policy_" + reason})
}
