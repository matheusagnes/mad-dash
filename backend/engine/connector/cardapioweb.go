package connector

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const cardapioAPI = "https://integracao.cardapioweb.com/api/partner"

// cardapioWeb reads the sales of a restaurant, already added up by the service. The orders one by
// one do not come with their value, and asking for each would take hours.
var cardapioWeb = &lister{
	spec: Spec{
		Name: "cardapio_web", Title: "Cardápio Web", Category: Sales, Version: "v1", Docs: "https://docs.cardapioweb.com/llms.txt",
		// What the app may do is chosen when it is registered, and the permission of the orders also
		// changes them: https://docs.cardapioweb.com/autenticacao/oauth
		Auth: Auth{OAuth: &OAuth{
			App: "cardapio_web", Authorize: "https://portal.cardapioweb.com/cw-apps", Token: cardapioAPI + "/oauth/token", Revoke: cardapioAPI + "/oauth/revoke",
			PKCE: true, Public: true, WritesToo: true,
		}, Asks: []Ask{
			{http.MethodGet, cardapioAPI, "/v1/identity/context"}, {http.MethodGet, cardapioAPI, "/v1/orders/summary/grouped"},
			{http.MethodGet, cardapioAPI, "/v1/orders/summary/items"},
		}},
		// It is of each address, and this is the smallest one.
		Limits: []Limit{{Requests: 5, Per: time.Minute}}, Hours: 6,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		found, err := cardapioStore(ctx, s)
		if err != nil {
			return nil, err
		}

		return &Identity{ID: found[0].ID, Name: found[0].Name}, nil
	},
	accounts: cardapioStore,
	feeds: []feed{{
		Table: Table{Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 730, Part: 90, Columns: []Column{
			{Name: "date", Type: Date, From: "key"}, {Name: "orders", Type: Integer, From: "total_order_count"}, {Name: "revenue", Type: Number, Money: true, From: "total_revenue"},
		}},
		calls: cardapioSales("grouped", "day"), records: "groups", paging: Paging{Kind: OnePage},
	}, {
		Table: Table{Name: "by_channel", Mode: Window, Date: "date", Key: []string{"date", "channel"}, Again: 2, History: 60, Part: 1, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "channel", Type: Text, From: "label"}, {Name: "orders", Type: Integer, From: "total_order_count"},
			{Name: "revenue", Type: Number, Money: true, From: "total_revenue"},
		}},
		calls: cardapioSales("grouped", "sales_channel"), records: "groups", paging: Paging{Kind: OnePage}, learn: onItsDay,
	}, {
		Table: Table{Name: "products_by_day", Mode: Window, Date: "date", Key: []string{"date", "product", "category"}, Again: 2, History: 60, Part: 1, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "product", Type: Text, From: "name"}, {Name: "category", Type: Text, From: "category_name"},
			{Name: "quantity", Type: Number, From: "total_quantity"}, {Name: "revenue", Type: Number, Money: true, From: "total_revenue"},
		}},
		calls: cardapioSales("items", ""), records: "data", learn: onItsDay,
		paging: Paging{Kind: ByPage, Param: "page", SizeParam: "per_page", Size: 100, First: 1, Total: "meta.total_pages"},
	}},
}

func cardapioStore(ctx context.Context, s *Session) ([]Account, error) {
	answer, err := s.Ask(ctx, &Call{URL: s.Base(cardapioAPI) + "/v1/identity/context", Sign: s.Bearer})
	if err != nil {
		return nil, err
	}
	id := plain(At(answer, "company.id"))
	if id == "" {
		return nil, fail(Unexpected, "company")
	}

	return []Account{{ID: id, Name: plain(At(answer, "company.name")), Currency: "BRL", Timezone: zones["BR"]}}, nil
}

// cardapioSales asks about the orders that were finished, by the day when they were made.
func cardapioSales(path, by string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		first, last := edges(r)
		query := url.Values{"start_date": {first.Format(time.RFC3339)}, "end_date": {last.Format(time.RFC3339)}, "filters[status_in]": {"closed"}}
		if by != "" {
			query.Set("group_by", by)
		}

		return []*Call{{URL: s.Base(cardapioAPI) + "/v1/orders/summary/" + path, Query: query, Sign: s.Bearer}}
	}
}
