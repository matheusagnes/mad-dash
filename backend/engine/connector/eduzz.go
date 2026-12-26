package connector

import (
	"context"
	"net/url"
	"time"
)

const (
	eduzzAPI   = "https://api.eduzz.com"
	eduzzLogin = "https://accounts-api.eduzz.com/oauth/token"
)

var eduzz = &lister{
	spec: Spec{
		Name: "eduzz", Title: "Eduzz", Category: Sales, Version: "v1", Docs: "https://developers.eduzz.com/swagger",
		// Each token that the service gives ends the one from before, so one is kept for every reading.
		Auth: Auth{Fields: typed("clientId", "clientSecret!"), Enter: enter(eduzzLogin, func(s *Session) *Call {
			return &Call{JSON: map[string]any{"grant_type": "client_credentials", "client_id": s.Fields["clientId"], "client_secret": s.Fields["clientSecret"]}}
		})},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		person, err := s.Ask(ctx, eduzzCall(s, "/accounts/v1/me"))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(person, "id")), Name: plain(At(person, "name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		person, err := s.Ask(ctx, eduzzCall(s, "/accounts/v1/me"))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: plain(At(person, "id")), Name: plain(At(person, "name")), Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "sales", Mode: Window, Date: "date", Key: []string{"order_id"}, Again: 90, History: 730, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "createdAt"}, {Name: "order_id", Type: Text, From: "id"}, {Name: "subscription_id", Type: Text, From: "contractId", Rare: true},
			{Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "paid_at", Type: Moment, From: "paidAt", Rare: true},
			{Name: "refunded_at", Type: Moment, From: "refund.refundedAt", Rare: true}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
			{Name: "status", Type: Text}, {Name: "is_paid", Type: Boolean},
			{Name: "product_id", Type: Text, From: "product.id"}, {Name: "product", Type: Text, From: "product.name"}, {Name: "sku", Type: Text, From: "product.sku", Rare: true},
			{Name: "offer", Type: Text, From: "offer.name", Rare: true}, {Name: "currency", Type: Text, From: "total.currency"}, {Name: "total", Type: Number, Money: true, From: "total.value"},
			{Name: "fee", Type: Number, Money: true, From: "fee.value"}, {Name: "net", Type: Number, Money: true, From: "netGain.value"}, {Name: "net_currency", Type: Text, From: "netGain.currency"},
			{Name: "refunded", Type: Number, Money: true, From: "refund.value.value", Rare: true},
			{Name: "payment_method", Type: Text, From: "payment.method"}, {Name: "installments", Type: Integer},
			{Name: "source", Type: Text, From: "utm.source", Rare: true}, {Name: "medium", Type: Text, From: "utm.medium", Rare: true}, {Name: "campaign", Type: Text, From: "utm.campaign", Rare: true},
			{Name: "source_code", Type: Text, From: "tracker", Rare: true}, {Name: "customer_id", Type: Text, From: "buyer.id"},
			{Name: "customer_name", Type: Text, From: "buyer.name", Personal: true}, {Name: "customer_email", Type: Text, From: "buyer.email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "buyer.phone", Personal: true}, {Name: "customer_document", Type: Text, From: "buyer.document", Personal: true},
		}},
		calls: func(s *Session, r *Request) []*Call {
			first, last := edges(r)
			call := eduzzCall(s, "/myeduzz/v1/sales")
			call.Query = url.Values{"startDate": {first.UTC().Format(kiwifyMoment)}, "endDate": {last.UTC().Format(kiwifyMoment)}, "referenceDate": {"createdAt"}}

			return []*Call{call}
		},
		records: "items", paging: eduzzPages, made: values{"is_paid": oneOf("status", "paid")},
	}, {
		Table: Table{Name: "products", Mode: Whole, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "name"}, {Name: "status", Type: Text}, {Name: "format", Type: Text, From: "type"},
			{Name: "payment_type", Type: Text, From: "payment.type"}, {Name: "currency", Type: Text, From: "payment.price.currency"},
			{Name: "price", Type: Number, Money: true, From: "payment.price.value"}, {Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
		}},
		calls:   func(s *Session, _ *Request) []*Call { return []*Call{eduzzCall(s, "/myeduzz/v1/products")} },
		records: "items", paging: eduzzPages,
	}},
}

var eduzzPages = Paging{Kind: ByPage, Param: "page", SizeParam: "itemsPerPage", Size: 100, First: 1, Total: "pages"}

func eduzzCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(eduzzAPI) + path, Sign: s.Bearer}
}
