package connector

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	hotmartAPI   = "https://developers.hotmart.com"
	hotmartLogin = "https://api-sec-vlc.hotmart.com/security/oauth/token"
)

// hotmartStatuses are asked for one by one. Without one the service only gives the sales that are
// approved, and it does not say that it takes many.
var hotmartStatuses = []string{
	"APPROVED", "COMPLETE", "REFUNDED", "PARTIALLY_REFUNDED", "CHARGEBACK", "CANCELLED", "WAITING_PAYMENT", "PRINTED_BILLET", "OVERDUE", "EXPIRED",
	"NO_FUNDS", "BLOCKED", "PROTESTED", "PRE_ORDER", "PROCESSING_TRANSACTION", "STARTED", "UNDER_ANALISYS",
}

var hotmart = &lister{
	spec: Spec{
		Name: "hotmart", Title: "Hotmart", Category: Sales, Version: "v1", Docs: "https://developers.hotmart.com/docs/en/v1/sales/sales-history/",
		Auth: Auth{Fields: typed("clientId", "clientSecret!"), Enter: enter(hotmartLogin, func(s *Session) *Call {
			return &Call{
				Method: http.MethodPost,
				Query:  url.Values{"grant_type": {"client_credentials"}, "client_id": {s.Fields["clientId"]}, "client_secret": {s.Fields["clientSecret"]}},
				Sign:   func(r *http.Request) { r.SetBasicAuth(s.Fields["clientId"], s.Fields["clientSecret"]) },
			}
		})},
		Limits: []Limit{{Requests: 300, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		_, err := s.Ask(ctx, hotmartCall(s, "/products/api/v1/products", url.Values{"max_results": {"1"}}))

		return &Identity{ID: s.Fields["clientId"]}, err
	},
	accounts: func(_ context.Context, s *Session) ([]Account, error) {
		return []Account{{ID: s.Fields["clientId"], Name: "Hotmart", Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "sales", Mode: Window, Date: "date", Key: []string{"order_id"}, Again: 90, History: 730, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "purchase.order_date"}, {Name: "order_id", Type: Text, From: "purchase.transaction"},
			{Name: "created_at", Type: Moment, From: "purchase.order_date"}, {Name: "paid_at", Type: Moment, From: "purchase.approved_date"},
			{Name: "status", Type: Text, From: "purchase.status"}, {Name: "is_paid", Type: Boolean},
			{Name: "product_id", Type: Text, From: "product.id"}, {Name: "product", Type: Text, From: "product.name"}, {Name: "offer", Type: Text, From: "purchase.offer.code"},
			{Name: "currency", Type: Text, From: "purchase.price.currency_code"}, {Name: "total", Type: Number, Money: true, From: "purchase.price.value"},
			{Name: "fee", Type: Number, Money: true, From: "purchase.hotmart_fee.total"}, {Name: "net", Type: Number, Money: true}, {Name: "net_currency", Type: Text},
			{Name: "payment_method", Type: Text, From: "purchase.payment.type"}, {Name: "installments", Type: Integer, From: "purchase.payment.installments_number"},
			{Name: "is_subscription", Type: Boolean, From: "purchase.is_subscription"}, {Name: "charge_number", Type: Integer, From: "purchase.recurrency_number"},
			{Name: "role", Type: Text, From: "purchase.commission_as"}, {Name: "source", Type: Text, From: "purchase.tracking.source"},
			{Name: "source_code", Type: Text, From: "purchase.tracking.source_sck"}, {Name: "customer_id", Type: Text, From: "buyer.ucode"},
			{Name: "customer_name", Type: Text, From: "buyer.name", Personal: true}, {Name: "customer_email", Type: Text, From: "buyer.email", Personal: true},
		}},
		calls: hotmartDays("/payments/api/v1/sales/history"), records: "items", paging: hotmartPages,
		made: values{"is_paid": oneOf("purchase.status", "APPROVED", "COMPLETE", "PARTIALLY_REFUNDED")}, learn: hotmartNet,
	}, {
		Table: Table{Name: "subscriptions", Mode: Whole, Key: []string{"subscription_id"}, Columns: []Column{
			{Name: "subscription_id", Type: Text}, {Name: "started_at", Type: Moment, From: "accession_date"}, {Name: "ended_at", Type: Moment, From: "end_accession_date", Rare: true},
			{Name: "next_charge_at", Type: Moment, From: "date_next_charge", Rare: true}, {Name: "status", Type: Text}, {Name: "is_trial", Type: Boolean, From: "trial"},
			{Name: "product_id", Type: Text, From: "product.id"}, {Name: "product", Type: Text, From: "product.name"}, {Name: "plan", Type: Text, From: "plan.name"},
			{Name: "charge_days", Type: Integer, From: "plan.recurrency_period"}, {Name: "currency", Type: Text, From: "price.currency_code"},
			{Name: "price", Type: Number, Money: true, From: "price.value"}, {Name: "customer_id", Type: Text, From: "subscriber.ucode"},
			{Name: "customer_name", Type: Text, From: "subscriber.name", Personal: true}, {Name: "customer_email", Type: Text, From: "subscriber.email", Personal: true},
		}},
		// Without the first day, it is only the last thirty.
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{hotmartCall(s, "/payments/api/v1/subscriptions", url.Values{"accession_date": {"0"}, "end_accession_date": {strconv.FormatInt(r.Now.UnixMilli(), 10)}})}
		},
		records: "items", paging: hotmartPages,
	}, {
		Table: Table{Name: "products", Mode: Whole, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "name"}, {Name: "status", Type: Text}, {Name: "format", Type: Text},
			{Name: "is_subscription", Type: Boolean}, {Name: "created_at", Type: Moment},
		}},
		calls:   func(s *Session, _ *Request) []*Call { return []*Call{hotmartCall(s, "/products/api/v1/products", nil)} },
		records: "items", paging: hotmartPages,
	}},
}

var hotmartPages = Paging{Kind: ByCursor, Param: "page_token", SizeParam: "max_results", Size: 100, Next: "page_info.next_page_token"}

func hotmartCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(hotmartAPI) + path, Query: query, Sign: s.Bearer}
}

func hotmartDays(path string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		calls := make([]*Call, len(hotmartStatuses))
		for i, status := range hotmartStatuses {
			first, last := edges(r)
			calls[i] = hotmartCall(s, path, url.Values{
				"transaction_status": {status}, "start_date": {strconv.FormatInt(first.UnixMilli(), 10)}, "end_date": {strconv.FormatInt(last.UnixMilli(), 10)},
			})
		}

		return calls
	}
}

// edges are the first and the last moment of the days of a request, where the account is.
func edges(r *Request) (first, last time.Time) {
	begin := func(day time.Time) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, r.Account.Zone())
	}

	return begin(r.Since), begin(r.Until).Add(-time.Millisecond)
}

// hotmartNet reads what was left of each sale for whoever connected, which is another list.
func hotmartNet(ctx context.Context, s *Session, r *Request) (values, error) {
	if !r.Wants("net") && !r.Wants("net_currency") {
		return nil, nil
	}
	mine := map[string]any{} // by the sale and the part of whoever connected in it
	for _, call := range hotmartDays("/payments/api/v1/sales/commissions")(s, r) {
		_, err := s.Each(ctx, call, "items", hotmartPages, "", func(_ any, sales []any) (bool, error) {
			for _, sale := range sales {
				parts, _ := At(sale, "commissions").([]any)
				for _, part := range parts {
					key := plain(At(sale, "transaction")) + " " + plain(At(part, "source"))
					if _, twice := mine[key]; twice {
						mine[key] = nil // of two people, and nobody says which one is this
					} else {
						mine[key] = At(part, "commission")
					}
				}
			}

			return true, nil
		})
		if err != nil {
			return nil, err
		}
	}
	of := func(name string) func(record, item any) any {
		return func(record, _ any) any {
			return At(mine[plain(At(record, "purchase.transaction"))+" "+plain(At(record, "purchase.commission_as"))], name)
		}
	}

	return values{"net": of("value"), "net_currency": of("currency_value")}, nil
}
