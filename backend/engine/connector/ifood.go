package connector

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const (
	ifoodAPI       = "https://merchant-api.ifood.com.br"
	ifoodLogin     = ifoodAPI + "/authentication/v1.0/oauth/token"
	ifoodMerchants = ifoodAPI + "/merchant/v1.0"
	ifoodMoney     = ifoodAPI + "/financial/v3.0"
	ifoodNumbers   = ifoodAPI + "/analytics/v1.0"
)

// ifood reads what a store sold there, what was charged for it, and what was paid. The credential is of an
// app of who integrates, and opens the stores that allowed it.
var ifood = &lister{
	spec: Spec{
		Name: "ifood", Title: "iFood", Category: Sales, Version: "v3.0", Docs: "https://developer.ifood.com.br/pt-BR/docs/references#financial",
		Auth: Auth{Fields: typed("clientId", "clientSecret!"), Enter: enter(ifoodLogin, func(s *Session) *Call {
			return &Call{Form: url.Values{"grantType": {"client_credentials"}, "clientId": {s.Fields["clientId"]}, "clientSecret": {s.Fields["clientSecret"]}}}
		}), Asks: []Ask{
			// The module of the stores also closes them.
			{http.MethodPost, ifoodLogin, ""}, {http.MethodGet, ifoodMerchants, "/merchants"}, {http.MethodGet, ifoodMoney, "/merchants/*/sales"},
			{http.MethodGet, ifoodMoney, "/merchants/*/financial-events"}, {http.MethodGet, ifoodMoney, "/merchants/*/settlements"},
			{http.MethodPost, ifoodNumbers, "/merchants/*/orders/kpis"},
		}},
		// The one of the stores, which is the smallest.
		Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 6,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		stores, err := ifoodStores(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(stores) == 0 {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{Name: stores[0].Name}, nil
	},
	accounts: ifoodStores,
	feeds: []feed{{
		Table: Table{Name: "orders", Mode: Window, Date: "date", Key: []string{"order_id"}, Again: 7, History: 395, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "createdAt"}, {Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "order_id", Type: Text, From: "id"},
			{Name: "order_number", Type: Text, From: "shortId"}, {Name: "status", Type: Text, From: "currentStatus"}, {Name: "is_concluded", Type: Boolean},
			{Name: "sales_channel", Type: Text, From: "salesChannel"}, {Name: "category", Type: Text}, {Name: "delivery_type", Type: Text, From: "delivery.type"},
			{Name: "payment_method", Type: Text}, {Name: "total", Type: Number, Money: true}, {Name: "subtotal", Type: Number, Money: true, From: "saleGrossValue.bag"},
			{Name: "shipping", Type: Number, Money: true, From: "saleGrossValue.deliveryFee"}, {Name: "service_fee", Type: Number, Money: true, From: "saleGrossValue.serviceFee"},
			{Name: "net", Type: Number, Money: true, From: "billingSummary.saleBalance", Rare: true},
		}},
		calls: ifoodPeriod("sales", "beginSalesDate", "endSalesDate"), records: "sales",
		paging: Paging{Kind: ByPage, Param: "page", Number: true, At: "page", Total: "pageCount"},
		made: values{
			"is_concluded": oneOf("currentStatus", "CONCLUDED"), "payment_method": joined("payments.methods", "method"),
			"total": sum("saleGrossValue.bag", "saleGrossValue.deliveryFee", "saleGrossValue.serviceFee"),
		},
	}, {
		Table: Table{Name: "charges", Mode: Window, Date: "date", Key: []string{"charge_id"}, Again: 14, History: 395, Part: 7, Columns: []Column{
			{Name: "date", Type: Date, From: "dateTime"}, {Name: "charge_id", Type: Text, From: "id"}, {Name: "charge", Type: Text, From: "name"},
			{Name: "description", Type: Text}, {Name: "reason", Type: Text, From: "trigger"}, {Name: "order_id", Type: Text, From: "reference.id"},
			{Name: "amount", Type: Number, Money: true, From: "amount.value"}, {Name: "is_in_payout", Type: Boolean, From: "hasTransferImpact"},
			{Name: "payout_on", Type: Date, From: "settlement.expectedDate", Rare: true}, {Name: "payment_method", Type: Text, From: "payment.method", Rare: true},
		}},
		calls: ifoodPeriod("financial-events", "beginDate", "endDate"), records: "financialEvents",
		paging: Paging{Kind: ByPage, Param: "page", First: 1, SizeParam: "size", Size: 100, More: "hasNextPage"},
	}, {
		// A payment that the bank refuses gets another day.
		Table: Table{Name: "payouts", Mode: Window, Date: "date", Key: []string{"payout_id"}, Again: 35, History: 395, Part: 31, Columns: []Column{
			{Name: "date", Type: Date, From: "paymentDate"}, {Name: "payout_id", Type: Text, From: "id"}, {Name: "kind", Type: Text, From: "type"},
			{Name: "is_payout", Type: Boolean}, {Name: "status", Type: Text}, {Name: "amount", Type: Number, Money: true},
			{Name: "from_day", Type: Date, From: "^startDateCalculation"}, {Name: "to_day", Type: Date, From: "^endDateCalculation"},
		}},
		calls: ifoodPeriod("settlements", "beginPaymentDate", "endPaymentDate"), records: "settlements", paging: Paging{Kind: OnePage}, items: inside("closingItems"),
		made: values{"is_payout": func(_, item any) any { return plain(At(item, "type")) == "REPASSE" }},
	}, {
		Table: Table{Name: "by_channel", Mode: Window, Date: "date", Key: []string{"date", "channel"}, Again: 2, History: 60, Part: 1, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "channel", Type: Text, From: "groupByKey.value.salesChannel"}, {Name: "orders", Type: Integer, From: "groupByKey.count"},
			{Name: "revenue", Type: Number, Money: true, From: "gmv.sum"},
		}},
		calls: ifoodChannels, records: "data", learn: onItsDay,
		paging: Paging{Kind: ByPage, Param: "page", Number: true, First: 1, SizeParam: "size", Size: 100, Total: "totalPages"},
	}},
}

func ifoodStores(ctx context.Context, s *Session) ([]Account, error) {
	var stores []Account
	pages := Paging{Kind: ByPage, Param: "page", First: 1, SizeParam: "size", Size: 100}
	_, err := s.Each(ctx, &Call{URL: s.Base(ifoodMerchants) + "/merchants", Sign: s.Bearer}, "", pages, "", func(_ any, found []any) (bool, error) {
		for _, one := range found {
			stores = append(stores, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Currency: "BRL", Timezone: zones["BR"]})
		}

		return true, nil
	})

	return stores, err
}

func ifoodPeriod(of, first, last string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		return []*Call{{
			URL: s.Base(ifoodMoney) + "/merchants/" + url.PathEscape(r.Account.ID) + "/" + of, Sign: s.Bearer, Alone: true,
			Query: url.Values{first: {Day(r.Since)}, last: {Day(r.Until.AddDate(0, 0, -1))}},
		}}
	}
}

// ifoodChannels asks for one day, because the service groups by everything but the day.
func ifoodChannels(s *Session, r *Request) []*Call {
	day := Day(r.Since)

	return []*Call{{URL: s.Base(ifoodNumbers) + "/merchants/" + url.PathEscape(r.Account.ID) + "/orders/kpis", Sign: s.Bearer, JSON: map[string]any{
		"agg":    map[string]any{"groupBy": map[string]any{"fields": []string{"salesChannel"}}, "metrics": map[string]any{"gmv": []string{"sum"}}},
		"filter": map[string]any{"referenceDate": map[string]any{"gte": day + " 00:00:00", "lte": day + " 23:59:59"}, "orderStatus": []string{"CONCLUDED"}},
	}}}
}
