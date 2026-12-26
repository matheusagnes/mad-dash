package connector

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	hubspotAPI  = "https://api.hubapi.com"
	hubspotDate = "2026-09" // the version, which is in every address
)

var hubspot = &lister{
	spec: Spec{
		Name: "hubspot", Title: "HubSpot CRM", Category: CRM, Version: hubspotDate, Docs: "https://developers.hubspot.com/docs/api-reference/latest/crm/search-the-crm",
		// The search takes five requests in a second from the whole account.
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 4, Per: time.Second}}, Hours: 1,
	},
	who:      hubspotWho,
	accounts: hubspotAccounts,
	feeds: []feed{{
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "properties.createdate"}, {Name: "updated_at", Type: Moment, From: "properties.hs_lastmodifieddate"},
			{Name: "closed_at", Type: Moment, From: "properties.closedate"}, {Name: "expected_close_date", Type: Date, From: "properties.closedate"},
			{Name: "is_won", Type: Boolean, From: "properties.hs_is_closed_won"}, {Name: "is_lost", Type: Boolean, From: "properties.hs_is_closed_lost"},
			{Name: "amount", Type: Number, Money: true, From: "properties.amount_in_home_currency"},
			{Name: "currency", Type: Text, From: "properties.deal_currency_code"}, {Name: "original_amount", Type: Number, From: "properties.amount"},
			{Name: "pipeline", Type: Text, From: "properties.pipeline"}, {Name: "stage", Type: Text, From: "properties.dealstage"}, {Name: "owner", Type: Text, From: "properties.hubspot_owner_id"},
			{Name: "deal_type", Type: Text, From: "properties.dealtype"}, {Name: "source", Type: Text, From: "properties.hs_analytics_source"},
			{Name: "lost_reason", Type: Text, From: "properties.closed_lost_reason"}, {Name: "deal_name", Type: Text, From: "properties.dealname", Personal: true},
		}},
		changes: hubspotSearch("deals", "hs_lastmodifieddate", "hs_is_closed", "amount", "deal_currency_code"), records: "results",
		made: values{
			// The date of an open deal is only a plan.
			"closed_at":           when(is("properties.hs_is_closed", "true"), "properties.closedate"),
			"expected_close_date": when(is("properties.hs_is_closed", "false"), "properties.closedate"),
			"amount":              hubspotAmount,
		},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			pipelines, stages := map[string]string{}, map[string]string{}
			if r.Wants("pipeline") || r.Wants("stage") {
				answer, err := s.Ask(ctx, hubspotCall(s, "/crm/pipelines/"+hubspotDate+"/deals"))
				if err != nil && !Is(err, Forbidden) {
					return nil, err
				}
				pipelines, stages = funnels(answer, "results", "label", "stages")
			}
			owners, err := hubspotOwners(ctx, s, r)
			if err != nil {
				return nil, err
			}

			return values{
				"pipeline": named("properties.pipeline", pipelines), "stage": named("properties.dealstage", stages), "owner": named("properties.hubspot_owner_id", owners),
			}, nil
		},
	}, {
		Table: Table{Name: "contacts", Mode: Changed, Key: []string{"contact_id"}, Columns: []Column{
			{Name: "contact_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "properties.createdate"}, {Name: "updated_at", Type: Moment, From: "properties.lastmodifieddate"},
			{Name: "lifecycle_stage", Type: Text, From: "properties.lifecyclestage"}, {Name: "lead_status", Type: Text, From: "properties.hs_lead_status"},
			{Name: "became_customer_at", Type: Moment, From: "properties.hs_lifecyclestage_customer_date"},
			{Name: "source", Type: Text, From: "properties.hs_analytics_source"}, {Name: "owner", Type: Text, From: "properties.hubspot_owner_id"},
			{Name: "city", Type: Text, From: "properties.city"}, {Name: "region", Type: Text, From: "properties.state"}, {Name: "country", Type: Text, From: "properties.country"},
			{Name: "contact_name", Type: Text, From: "properties.firstname", Personal: true}, {Name: "contact_email", Type: Text, From: "properties.email", Personal: true},
			{Name: "contact_phone", Type: Text, From: "properties.phone", Personal: true},
		}},
		changes: hubspotSearch("contacts", "lastmodifieddate"), records: "results",
		made: values{"contact_name": func(_, item any) any {
			return orNothing(strings.TrimSpace(plain(At(item, "properties.firstname")) + " " + plain(At(item, "properties.lastname"))))
		}},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			owners, err := hubspotOwners(ctx, s, r)

			return values{"owner": named("properties.hubspot_owner_id", owners)}, err
		},
	}},
}

func hubspotCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(hubspotAPI) + path, Sign: bearer(s.Fields["token"])}
}

func hubspotDetails(ctx context.Context, s *Session) (any, error) {
	return s.Ask(ctx, hubspotCall(s, "/account-info/"+hubspotDate+"/details"))
}

func hubspotWho(ctx context.Context, s *Session) (*Identity, error) {
	details, err := hubspotDetails(ctx, s)
	if err != nil {
		return nil, err
	}

	return &Identity{ID: plain(At(details, "portalId"))}, nil
}

func hubspotAccounts(ctx context.Context, s *Session) ([]Account, error) {
	details, err := hubspotDetails(ctx, s)
	if err != nil {
		return nil, err
	}
	id := plain(At(details, "portalId"))

	return []Account{{ID: id, Name: "HubSpot " + id, Currency: plain(At(details, "companyCurrency")), Timezone: plain(At(details, "timeZone"))}}, nil
}

// hubspotSearch asks only for the properties of the columns, and for the others that they need.
func hubspotSearch(object, changed string, others ...string) *changes {
	const size = 200

	return &changes{field: "properties." + changed, size: size, step: time.Millisecond, call: func(s *Session, r *Request, since time.Time, page int) *Call {
		call := hubspotCall(s, "/crm/objects/"+hubspotDate+"/"+object+"/search")
		body := map[string]any{
			"limit": size, "sorts": []any{map[string]any{"propertyName": changed, "direction": "ASCENDING"}}, "properties": hubspotProperties(r, append([]string{changed}, others...)),
		}
		if !since.IsZero() {
			body["filterGroups"] = []any{map[string]any{"filters": []any{
				map[string]any{"propertyName": changed, "operator": "GTE", "value": strconv.FormatInt(since.UnixMilli(), 10)},
			}}}
		}
		if page > 0 {
			body["after"] = strconv.Itoa(page * size)
		}
		call.JSON = body

		return call
	}}
}

func hubspotProperties(r *Request, names []string) []string {
	if r.Wants("contact_name") {
		names = append(names, "lastname")
	}
	for _, column := range r.Columns {
		if name, ok := strings.CutPrefix(column.From, "properties."); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}

func hubspotOwners(ctx context.Context, s *Session, r *Request) (map[string]string, error) {
	if !r.Wants("owner") {
		return nil, nil
	}
	call := hubspotCall(s, "/crm/owners/"+hubspotDate)
	call.Query = url.Values{"limit": {"500"}}

	return namesOf(ctx, s, call, "results", Paging{Kind: ByCursor, Param: "after", Next: "paging.next.after"}, func(owner any) string {
		return strings.TrimSpace(plain(At(owner, "firstName")) + " " + plain(At(owner, "lastName")))
	})
}

// hubspotAmount is in the currency of the account. A deal without a currency has only that one.
func hubspotAmount(_, item any) any {
	if home := At(item, "properties.amount_in_home_currency"); plain(home) != "" || plain(At(item, "properties.deal_currency_code")) != "" {
		return home
	}

	return At(item, "properties.amount")
}

// funnels are the names of the pipelines and of the stages that are inside of each one.
func funnels(answer any, list, name, stages string) (map[string]string, map[string]string) {
	pipelines, inside := map[string]string{}, map[string]string{}
	found, _ := List(answer, list)
	for _, pipeline := range found {
		pipelines[plain(At(pipeline, "id"))] = plain(At(pipeline, name))
		steps, _ := List(pipeline, stages)
		for _, stage := range steps {
			inside[plain(At(stage, "id"))] = plain(At(stage, name))
		}
	}

	return pipelines, inside
}

func orNothing(text string) any {
	if text == "" {
		return nil
	}

	return text
}

// is tells whether a path has a value, as text.
func is(path, value string) func(record, item any) any {
	return func(_, item any) any { return plain(At(item, path)) == value }
}
