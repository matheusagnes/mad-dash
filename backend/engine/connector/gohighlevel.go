package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const highlevelAPI = "https://services.leadconnectorhq.com"

var highlevel = &lister{
	spec: Spec{
		Name: "gohighlevel", Title: "GoHighLevel", Category: CRM, Version: "2021-07-28", Docs: "https://marketplace.gohighlevel.com/docs/ghl/opportunities/search-opportunity-advanced",
		Auth: Auth{Fields: typed("location", "token!")}, Limits: []Limit{{Requests: 80, Per: 10 * time.Second}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		place, err := s.Ask(ctx, highlevelCall(s, "/locations/"+url.PathEscape(s.Fields["location"])))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: s.Fields["location"], Name: plain(At(place, "location.name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		place, err := s.Ask(ctx, highlevelCall(s, "/locations/"+url.PathEscape(s.Fields["location"])))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: s.Fields["location"], Name: plain(At(place, "location.name")), Timezone: plain(At(place, "location.timezone"))}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
			{Name: "closed_at", Type: Moment, From: "lastStatusChangeAt"}, {Name: "stage_changed_at", Type: Moment, From: "lastStageChangeAt", Rare: true},
			{Name: "expected_close_date", Type: Date, From: "forecastExpectedCloseDate", Rare: true}, {Name: "status", Type: Text}, {Name: "is_won", Type: Boolean}, {Name: "is_lost", Type: Boolean},
			{Name: "amount", Type: Number, Money: true, From: "monetaryValue"}, {Name: "pipeline", Type: Text, From: "pipelineId"}, {Name: "stage", Type: Text, From: "pipelineStageId"},
			{Name: "owner", Type: Text, From: "assignedTo", Rare: true}, {Name: "source", Type: Text, Rare: true}, {Name: "lost_reason", Type: Text, From: "lostReasonId", Rare: true},
			{Name: "contact_id", Type: Text, From: "contactId"}, {Name: "deal_name", Type: Text, From: "name", Personal: true},
		}},
		changes: highlevelChanged("/opportunities/search", "updatedAt", "date_updated", "limit"), records: "opportunities",
		made: values{
			"is_won": oneOf("status", "won"), "is_lost": oneOf("status", "lost", "abandoned"),
			"closed_at": when(oneOf("status", "won", "lost", "abandoned"), "lastStatusChangeAt"),
		},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			pipelines, stages := map[string]string{}, map[string]string{}
			place := url.Values{"locationId": {s.Fields["location"]}}
			if r.Wants("pipeline") || r.Wants("stage") {
				call := highlevelCall(s, "/opportunities/pipelines")
				call.Query = place
				answer, err := s.Ask(ctx, call)
				if err != nil && !Is(err, Forbidden) {
					return nil, err
				}
				pipelines, stages = funnels(answer, "pipelines", "name", "stages")
			}
			owners, err := highlevelOwners(ctx, s, r)
			if err != nil {
				return nil, err
			}

			return values{"pipeline": named("pipelineId", pipelines), "stage": named("pipelineStageId", stages), "owner": named("assignedTo", owners)}, nil
		},
	}, {
		Table: Table{Name: "contacts", Mode: Changed, Key: []string{"contact_id"}, Columns: []Column{
			{Name: "contact_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "dateAdded"}, {Name: "updated_at", Type: Moment, From: "dateUpdated"},
			{Name: "contact_type", Type: Text, From: "type", Rare: true}, {Name: "source", Type: Text, Rare: true}, {Name: "owner", Type: Text, From: "assignedTo", Rare: true},
			{Name: "tags", Type: Text, From: "tags", Rare: true}, {Name: "city", Type: Text, Rare: true}, {Name: "region", Type: Text, From: "state", Rare: true}, {Name: "country", Type: Text, Rare: true},
			{Name: "contact_name", Type: Text, From: "firstName", Personal: true, Rare: true}, {Name: "contact_email", Type: Text, From: "email", Personal: true, Rare: true},
			{Name: "contact_phone", Type: Text, From: "phone", Personal: true, Rare: true},
		}},
		changes: highlevelChanged("/contacts/search", "dateUpdated", "dateUpdated", "pageLimit"), records: "contacts",
		made: values{
			"tags": joined("tags", ""),
			"contact_name": func(_, item any) any {
				return orNothing(strings.TrimSpace(plain(At(item, "firstName")) + " " + plain(At(item, "lastName"))))
			},
		},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			owners, err := highlevelOwners(ctx, s, r)

			return values{"owner": named("assignedTo", owners)}, err
		},
	}},
}

func highlevelCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(highlevelAPI) + path, Sign: bearer(s.Fields["token"]), Header: http.Header{"Version": {"2021-07-28"}}}
}

func highlevelChanged(path, field, name, limit string) *changes {
	const size = 500

	return &changes{field: field, size: size, step: time.Millisecond, call: func(s *Session, _ *Request, since time.Time, page int) *Call {
		call := highlevelCall(s, path)
		body := map[string]any{
			"locationId": s.Fields["location"], limit: size, "page": page + 1, "sort": []any{map[string]any{"field": name, "direction": "asc"}},
		}
		if !since.IsZero() {
			body["filters"] = []any{map[string]any{"field": name, "operator": "range", "value": map[string]any{"gte": since.UTC().Format("2006-01-02T15:04:05.000Z")}}}
		}
		call.JSON = body

		return call
	}}
}

func highlevelOwners(ctx context.Context, s *Session, r *Request) (map[string]string, error) {
	if !r.Wants("owner") {
		return nil, nil
	}
	call := highlevelCall(s, "/users/")
	call.Query = url.Values{"locationId": {s.Fields["location"]}}

	return namesOf(ctx, s, call, "users", Paging{Kind: OnePage}, field("name"))
}
