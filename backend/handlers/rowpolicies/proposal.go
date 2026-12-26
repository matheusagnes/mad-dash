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
	"app/engine/ordered"
	"app/engine/transport"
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
	Review       *string
	Members      []member // the active ones
	Groups       []people
	Rules        []stored
	Grants       []given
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

type stored struct {
	ID                  int64
	Schema, Table, Mode string
	Column              *string
}

type given struct {
	ID, Rule    int64
	User, Group *int64
	Values      string // a list in JSON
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
		Enabled: source.RowSecurityEnabled, Review: source.RowSecurityConnectionHash,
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

	rules, err := tenant.Query[models.DataSourceRowRule](ctx).WhereEq("data_source_id", source.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
		now.Rules = append(now.Rules, stored{r.ID, r.SchemaName, r.Table, r.Mode, r.ColumnName})
	}
	if len(ids) == 0 {
		return now, nil
	}
	grants, err := tenant.Query[models.DataSourceRowGrant](ctx).WhereIn("row_rule_id", ids).OrderBy("id").Get(ctx)
	for _, g := range grants {
		now.Grants = append(now.Grants, given{g.ID, g.RowRuleID, g.UserID, g.AccessGroupID, g.AllowedValues})
	}

	return now, err
}

func (s *state) inGroup(group, user int64) bool {
	return slices.ContainsFunc(s.Groups, func(g people) bool { return g.ID == group && slices.Contains(g.Members, user) })
}

// saved writes the stored rules as a client sends them.
func (s *state) saved(users, groups map[int64]string) ([]savedRule, error) {
	rules := make([]savedRule, len(s.Rules))
	for i, rule := range s.Rules {
		rules[i] = savedRule{Name: rule.Table, Mode: rule.Mode}
		if rule.Schema != "" {
			rules[i].Schema = &rule.Schema
		}
		if rule.Mode == "all" {
			continue
		}
		rules[i].Column, rules[i].Grants = rule.Column, []savedGrant{}
		for _, grant := range s.Grants {
			if grant.Rule != rule.ID {
				continue
			}
			decoded, err := ordered.Decode([]byte(grant.Values))
			if err != nil {
				return nil, err
			}
			written := savedGrant{Values: list(decoded)}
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

	return rules, nil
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

type proposedRule struct {
	Name   string
	Schema *string
	Mode   string
	Column *string
	Grants []proposedGrant
}

type proposedGrant struct {
	User, Group *int64
	Values      []any
}

// proposal is a policy that can be saved.
type proposal struct {
	source *models.DataSource
	state  *state
	sent   []any
	rules  []proposedRule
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
	p := &proposal{source: source, state: now, sent: sent, rules: []proposedRule{}}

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
func (p *proposal) check(entry any, field string, tables []transport.Table, imported map[string]int64) (proposedRule, int, error) {
	data := raw(entry)
	rule := proposedRule{Name: data.String("name"), Schema: data.StringOrNil("schema"), Mode: data.String("mode")}
	refuse := func(at, reason string) (proposedRule, int, error) { return rule, 0, invalid(field+at, reason) }

	at := slices.IndexFunc(tables, func(t transport.Table) bool { return t.Name == rule.Name })
	if at < 0 || rule.Schema != nil && (p.schema == nil || *rule.Schema != *p.schema) {
		return refuse(".name", "table_not_in_schema")
	}
	if _, ok := imported[rule.Name]; !ok && imported != nil {
		return refuse(".name", "table_not_imported")
	}
	// One rule for the table with its schema and another without it would be two answers
	// about the same rows.
	if slices.ContainsFunc(p.rules, func(other proposedRule) bool { return other.Name == rule.Name }) {
		return refuse(".name", "duplicate_table")
	}
	if rule.Mode == "all" {
		if data.Has("column") || data.Has("grants") {
			return refuse("", "all_has_assignments")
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

	rule.Grants = []proposedGrant{}
	total := 0
	effective := map[int64][]any{}
	granted, _ := data.Get("grants")
	for i, entry := range list(granted) {
		at := ".grants." + strconv.Itoa(i)
		grant, readers, reason := p.reader(raw(entry).StringOrNil("user"), raw(entry).StringOrNil("group"))
		if reason != "" {
			return refuse(at, reason)
		}
		if slices.ContainsFunc(rule.Grants, func(g proposedGrant) bool { return same(g.User, grant.User) && same(g.Group, grant.Group) }) {
			return refuse(at, "duplicate_assignment")
		}
		var err error
		if grant.Values, err = rowaccess.Values(values(raw(entry)), native, p.source.Engine, field+at+".values"); err != nil {
			return rule, 0, err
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

// reader finds who a grant is for, and the members it reaches.
func (p *proposal) reader(user, group *string) (proposedGrant, []int64, string) {
	if (user == nil) == (group == nil) {
		return proposedGrant{}, nil, "assignment_subject_required"
	}
	if user != nil {
		for _, m := range p.state.Members {
			if m.ULID == *user {
				return proposedGrant{User: &m.ID}, []int64{m.ID}, ""
			}
		}
	} else {
		for _, g := range p.state.Groups {
			if g.ULID == *group {
				return proposedGrant{Group: &g.ID}, g.Members, ""
			}
		}
	}

	return proposedGrant{}, nil, "subject_not_active"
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
