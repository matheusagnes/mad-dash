package connector

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

var kommo = &lister{
	spec: Spec{
		Name: "kommo", Title: "Kommo", Category: CRM, Version: "v4", Docs: "https://developers.kommo.com/reference/leads-list",
		// Seven in a second, and who goes on after being told is blocked.
		Auth: Auth{Fields: typed("workspace", "token!")}, Limits: []Limit{{Requests: 5, Per: time.Second}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := s.Ask(ctx, kommoCall(s, "/account", nil))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(account, "id")), Name: plain(At(account, "name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := s.Ask(ctx, kommoCall(s, "/account", url.Values{"with": {"datetime_settings"}}))
		if err != nil {
			return nil, err
		}
		zone := plain(At(account, "_embedded.datetime_settings.timezone"))
		if zone == "" {
			zone = zones[plain(At(account, "country"))]
		}

		return []Account{{ID: plain(At(account, "id")), Name: plain(At(account, "name")), Currency: plain(At(account, "currency")), Timezone: zone}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment}, {Name: "closed_at", Type: Moment},
			{Name: "is_won", Type: Boolean, From: "status_id"}, {Name: "is_lost", Type: Boolean, From: "status_id"}, {Name: "amount", Type: Number, Money: true, From: "price"},
			{Name: "pipeline", Type: Text, From: "pipeline_id"}, {Name: "stage", Type: Text, From: "status_id"}, {Name: "owner", Type: Text, From: "responsible_user_id"},
			{Name: "source", Type: Text, From: "_embedded.source.name", Rare: true}, {Name: "lost_reason", Type: Text, From: "_embedded.loss_reason.0.name", Rare: true},
			{Name: "tags", Type: Text, From: "_embedded.tags"}, {Name: "contact_id", Type: Text, From: "_embedded.contacts.0.id", Rare: true},
			{Name: "company_id", Type: Text, From: "_embedded.companies.0.id", Rare: true}, {Name: "deal_name", Type: Text, From: "name", Personal: true},
		}},
		changes: kommoChanged("/leads", "contacts,loss_reason,source"), records: "_embedded.leads",
		// These two stages are the same in every pipeline of every account.
		made: values{"is_won": is("status_id", "142"), "is_lost": is("status_id", "143"), "tags": joined("_embedded.tags", "name")},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			pipelines, stages := map[string]string{}, map[string]string{}
			if r.Wants("pipeline") || r.Wants("stage") {
				answer, err := s.Ask(ctx, kommoCall(s, "/leads/pipelines", nil))
				if err != nil && !Is(err, Forbidden) {
					return nil, err
				}
				pipelines, stages = funnels(answer, "_embedded.pipelines", "name", "_embedded.statuses")
			}
			owners, err := kommoOwners(ctx, s, r)
			if err != nil {
				return nil, err
			}

			return values{"pipeline": named("pipeline_id", pipelines), "stage": named("status_id", stages), "owner": named("responsible_user_id", owners)}, nil
		},
	}, {
		Table: Table{Name: "contacts", Mode: Changed, Key: []string{"contact_id"}, Columns: []Column{
			{Name: "contact_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment}, {Name: "owner", Type: Text, From: "responsible_user_id"},
			{Name: "tags", Type: Text, From: "_embedded.tags"}, {Name: "company_id", Type: Text, From: "_embedded.companies.0.id", Rare: true},
			{Name: "contact_name", Type: Text, From: "name", Personal: true}, {Name: "contact_email", Type: Text, Personal: true, From: "custom_fields_values"},
			{Name: "contact_phone", Type: Text, Personal: true, From: "custom_fields_values"},
		}},
		changes: kommoChanged("/contacts", ""), records: "_embedded.contacts",
		made: values{"tags": joined("_embedded.tags", "name"), "contact_email": kommoField("EMAIL"), "contact_phone": kommoField("PHONE")},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			owners, err := kommoOwners(ctx, s, r)

			return values{"owner": named("responsible_user_id", owners)}, err
		},
	}},
}

func kommoCall(s *Session, path string, query url.Values) *Call {
	host := "https://" + siteName(s.Fields["workspace"], "kommo.com") + ".kommo.com"

	return &Call{URL: s.Base(host) + "/api/v4" + path, Query: query, Sign: bearer(s.Fields["token"])}
}

func kommoChanged(path, with string) *changes {
	const size = 250

	return &changes{field: "updated_at", size: size, call: func(s *Session, _ *Request, since time.Time, page int) *Call {
		query := url.Values{"order[updated_at]": {"asc"}, "limit": {strconv.Itoa(size)}, "page": {strconv.Itoa(page + 1)}}
		if with != "" {
			query.Set("with", with)
		}
		if !since.IsZero() {
			query.Set("filter[updated_at][from]", strconv.FormatInt(since.Unix(), 10))
		}

		return kommoCall(s, path, query)
	}}
}

func kommoOwners(ctx context.Context, s *Session, r *Request) (map[string]string, error) {
	if !r.Wants("owner") {
		return nil, nil
	}
	paging := Paging{Kind: ByPage, Param: "page", SizeParam: "limit", Size: 250, First: 1}

	return namesOf(ctx, s, kommoCall(s, "/users", nil), "_embedded.users", paging, field("name"))
}

// kommoField reads the first value of one of the fields that every account has.
func kommoField(code string) func(record, item any) any {
	return func(_, item any) any {
		fields, _ := At(item, "custom_fields_values").([]any)
		for _, one := range fields {
			if plain(At(one, "field_code")) == code {
				return At(one, "values.0.value")
			}
		}

		return nil
	}
}
