package connector

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const kiwifyAPI = "https://public-api.kiwify.com/v1"

var kiwify = &lister{
	spec: Spec{
		Name: "kiwify", Title: "Kiwify", Category: Sales, Version: "v1", Docs: "https://docs.kiwify.com.br/api-reference/sales/list",
		Auth: Auth{Fields: typed("clientId", "clientSecret!", "accountId"), Enter: enter("", func(s *Session) *Call {
			return &Call{URL: s.Base(kiwifyAPI) + "/oauth/token", Form: url.Values{"client_id": {s.Fields["clientId"]}, "client_secret": {s.Fields["clientSecret"]}}}
		})},
		Limits: []Limit{{Requests: 90, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		_, err := s.Ask(ctx, kiwifyCall(s, "/products", url.Values{"page_size": {"1"}, "page_number": {"1"}}))

		return &Identity{ID: s.Fields["accountId"]}, err
	},
	accounts: func(_ context.Context, s *Session) ([]Account, error) {
		return []Account{{ID: s.Fields["accountId"], Name: "Kiwify", Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "sales", Mode: Window, Date: "date", Key: []string{"order_id"}, Again: 90, History: 730, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "created_at"}, {Name: "order_id", Type: Text, From: "id"}, {Name: "order_number", Type: Text, From: "reference"},
			{Name: "created_at", Type: Moment}, {Name: "paid_at", Type: Moment, From: "approved_date", Rare: true}, {Name: "refunded_at", Type: Moment, Rare: true}, {Name: "updated_at", Type: Moment},
			{Name: "status", Type: Text}, {Name: "is_paid", Type: Boolean},
			{Name: "product_id", Type: Text, From: "product.id"}, {Name: "product", Type: Text, From: "product.name"},
			{Name: "currency", Type: Text, From: "payment.charge_currency"}, cents("total", "payment.charge_amount"), cents("fee", "payment.fee"),
			cents("net", "payment.net_amount"), {Name: "net_currency", Type: Text, From: "currency"},
			{Name: "payment_method", Type: Text}, {Name: "installments", Type: Integer, Rare: true}, {Name: "role", Type: Text, From: "sale_type"},
			{Name: "source", Type: Text, From: "tracking.utm_source"}, {Name: "medium", Type: Text, From: "tracking.utm_medium"}, {Name: "campaign", Type: Text, From: "tracking.utm_campaign"},
			{Name: "source_code", Type: Text, From: "tracking.src"}, {Name: "customer_id", Type: Text, From: "customer.id"},
			{Name: "city", Type: Text, From: "customer.address.city"}, {Name: "region", Type: Text, From: "customer.address.state"}, {Name: "country", Type: Text, From: "customer.country"},
			{Name: "customer_name", Type: Text, From: "customer.name", Personal: true}, {Name: "customer_email", Type: Text, From: "customer.email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "customer.mobile", Personal: true}, {Name: "customer_document", Type: Text, Personal: true},
		}},
		calls: func(s *Session, r *Request) []*Call {
			first, last := edges(r)

			return []*Call{kiwifyCall(s, "/sales", url.Values{
				"start_date": {first.UTC().Format(kiwifyMoment)}, "end_date": {last.UTC().Format(kiwifyMoment)}, "view_full_sale_details": {"true"},
			})}
		},
		records: "data", paging: kiwifyPages,
		made: values{"is_paid": oneOf("status", "paid", "approved"), "customer_document": func(record, _ any) any {
			if document := At(record, "customer.cpf"); document != nil {
				return document
			}

			return At(record, "customer.cnpj")
		}},
	}, {
		Table: Table{Name: "products", Mode: Whole, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "name"}, {Name: "status", Type: Text}, {Name: "format", Type: Text, From: "type"},
			{Name: "payment_type", Type: Text}, {Name: "currency", Type: Text}, cents("price", "price"), {Name: "created_at", Type: Moment},
		}},
		calls:   func(s *Session, _ *Request) []*Call { return []*Call{kiwifyCall(s, "/products", nil)} },
		records: "data", paging: kiwifyPages,
	}},
}

const kiwifyMoment = "2006-01-02T15:04:05.000Z"

var kiwifyPages = Paging{Kind: ByPage, Param: "page_number", SizeParam: "page_size", Size: 100, First: 1, Given: "pagination.page_size"}

// cents is an amount without its point: the examples of the documentation have whole numbers.
func cents(name, from string) Column {
	return Column{Name: name, Type: Number, Money: true, From: from, Divide: 100}
}

func kiwifyCall(s *Session, path string, query url.Values) *Call {
	return &Call{
		URL: s.Base(kiwifyAPI) + path, Query: query,
		Sign: func(r *http.Request) {
			s.Bearer(r)
			r.Header.Set("x-kiwify-account-id", s.Fields["accountId"])
		},
		Judge: func(answer *Answer) error {
			err := judge(answer)
			if failure, ok := err.(*Failure); ok && failure.Code == Rejected && failure.Reason == "auth_error" {
				failure.Code = Unauthorized // which it says with a 400
			}

			return err
		},
	}
}
