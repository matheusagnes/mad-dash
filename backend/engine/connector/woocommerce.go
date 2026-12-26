package connector

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The tables of the shops have the same columns, so that the sales of two of them can be put side
// by side. What a service does not say is not a column of its table.

var woocommerce = &lister{
	spec: Spec{
		Name: "woocommerce", Title: "WooCommerce", Category: Sales, Version: "v3",
		Docs:   "https://woocommerce.github.io/woocommerce-rest-api-docs/",
		Auth:   Auth{Fields: append([]Field{{Name: "url", Address: true, Required: true}}, typed("consumerKey", "consumerSecret!")...)},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 1, // the server of a small shop is small too
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		if _, err := s.Ask(ctx, wooCall(s, "/wc/v3/data/currencies/current")); err != nil {
			return nil, err
		}

		return &Identity{Name: siteOf(s.Fields["url"])}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		site, err := s.Ask(ctx, wooCall(s, "/"))
		if err != nil {
			return nil, err
		}
		money, err := s.Ask(ctx, wooCall(s, "/wc/v3/data/currencies/current"))
		if err != nil {
			return nil, err
		}
		zone := plain(At(site, "timezone_string"))
		if offset, err := strconv.ParseFloat(plain(At(site, "gmt_offset")), 64); zone == "" && err == nil && offset == math.Trunc(offset) {
			zone = fmt.Sprintf("Etc/GMT%+d", -int(offset)) // these are named the other way around
		}
		name := plain(At(site, "name"))
		if name == "" {
			name = siteOf(s.Fields["url"])
		}

		return []Account{{ID: siteOf(s.Fields["url"]), Name: name, Currency: plain(At(money, "code")), Timezone: zone}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "orders", Mode: Changed, Key: []string{"order_id"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "order_id", Type: Text, From: "id"}, {Name: "order_number", Type: Text, From: "number"},
			{Name: "created_at", Type: Moment}, {Name: "paid_at", Type: Moment}, {Name: "updated_at", Type: Moment},
			{Name: "status", Type: Text}, {Name: "is_paid", Type: Boolean}, {Name: "currency", Type: Text},
			{Name: "total", Type: Number, Money: true}, {Name: "discount", Type: Number, Money: true, From: "discount_total"},
			{Name: "shipping", Type: Number, Money: true, From: "shipping_total"}, {Name: "tax", Type: Number, Money: true, From: "total_tax"},
			{Name: "refunded", Type: Number, Money: true}, {Name: "payment_method", Type: Text, From: "payment_method_title"},
			{Name: "sales_channel", Type: Text, From: "created_via"}, {Name: "customer_id", Type: Text},
			{Name: "city", Type: Text, From: "billing.city"}, {Name: "region", Type: Text, From: "billing.state"}, {Name: "country", Type: Text, From: "billing.country"},
			{Name: "customer_name", Type: Text, Personal: true}, {Name: "customer_email", Type: Text, From: "billing.email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "billing.phone", Personal: true},
		}},
		calls: wooList("/orders"), paging: wooPages,
		made: values{
			"date": gmt("date_created_gmt"), "created_at": gmt("date_created_gmt"), "paid_at": gmt("date_paid_gmt"), "updated_at": gmt("date_modified_gmt"),
			"is_paid": oneOf("status", "processing", "completed"), "customer_id": noZero("customer_id"), "customer_name": both("billing.first_name", "billing.last_name"),
			"refunded": func(record, _ any) any {
				total, list := 0.0, At(record, "refunds")
				refunds, _ := list.([]any)
				for _, one := range refunds {
					amount, err := strconv.ParseFloat(plain(At(one, "total")), 64)
					if err != nil {
						return nil
					}
					total += math.Abs(amount)
				}

				return total
			},
		},
	}, {
		Table: Table{Name: "order_items", Mode: Changed, Key: []string{"order_id", "item_id"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "order_id", Type: Text, From: "^id"}, {Name: "item_id", Type: Text, From: "id"},
			{Name: "status", Type: Text, From: "^status"}, {Name: "is_paid", Type: Boolean},
			{Name: "product_id", Type: Text}, {Name: "variant_id", Type: Text}, {Name: "product", Type: Text, From: "name"}, {Name: "sku", Type: Text},
			{Name: "quantity", Type: Number}, {Name: "total", Type: Number, Money: true},
		}},
		calls: wooList("/orders"), paging: wooPages, items: inside("line_items"),
		made: values{"date": gmt("date_created_gmt"), "is_paid": oneOf("status", "processing", "completed"), "variant_id": noZero("variation_id")},
	}, {
		Table: Table{Name: "products", Mode: Changed, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "name"}, {Name: "sku", Type: Text}, {Name: "category", Type: Text},
			{Name: "status", Type: Text}, {Name: "price", Type: Number, Money: true}, {Name: "stock", Type: Number, From: "stock_quantity"},
			{Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment},
		}},
		calls: wooList("/products"), paging: wooPages,
		made: values{"created_at": gmt("date_created_gmt"), "updated_at": gmt("date_modified_gmt"), "category": joined("categories", "name")},
	}, {
		// The service does not say which customers changed.
		Table: Table{Name: "customers", Mode: Whole, Key: []string{"customer_id"}, Columns: []Column{
			{Name: "customer_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "has_bought", Type: Boolean, From: "is_paying_customer"},
			{Name: "city", Type: Text, From: "billing.city"}, {Name: "region", Type: Text, From: "billing.state"}, {Name: "country", Type: Text, From: "billing.country"},
			{Name: "customer_name", Type: Text, Personal: true}, {Name: "customer_email", Type: Text, From: "email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "billing.phone", Personal: true},
		}},
		calls: func(s *Session, _ *Request) []*Call {
			call := wooCall(s, "/wc/v3/customers")
			call.Query = url.Values{"orderby": {"id"}, "order": {"asc"}, "role": {"all"}}

			return []*Call{call}
		},
		paging: wooPages, made: values{"created_at": gmt("date_created_gmt"), "customer_name": both("first_name", "last_name")},
	}},
}

var wooPages = Paging{Kind: ByPage, Param: "page", SizeParam: "per_page", Size: 100, First: 1}

func wooCall(s *Session, path string) *Call {
	return &Call{URL: strings.TrimRight(s.Fields["url"], "/") + "/wp-json" + path, Sign: func(r *http.Request) {
		r.SetBasicAuth(s.Fields["consumerKey"], s.Fields["consumerSecret"])
	}}
}

// wooList goes by the number of each thing: an order that changes while the pages are read would
// push another one out of the next page, if they were by the date of the change.
func wooList(path string) func(*Session, *Request) []*Call {
	return ask(func(s *Session, path string) *Call { return wooCall(s, "/wc/v3"+path) }, path, "modified_after", "2006-01-02T15:04:05",
		url.Values{"orderby": {"id"}, "order": {"asc"}, "status": {"any"}, "dates_are_gmt": {"true"}})
}

// gmt is for a moment that is written without saying that it is in UTC.
func gmt(path string) func(record, item any) any {
	return func(record, _ any) any {
		if text := plain(At(record, path)); text != "" {
			return text + "Z"
		}

		return nil
	}
}

// noZero is for an id that is 0 when there is none.
func noZero(path string) func(record, item any) any {
	return func(_, item any) any {
		if id := plain(At(item, path)); id != "0" && id != "" {
			return id
		}

		return nil
	}
}

func both(first, last string) func(record, item any) any {
	return func(_, item any) any {
		if name := strings.TrimSpace(plain(At(item, first)) + " " + plain(At(item, last))); name != "" {
			return name
		}

		return nil
	}
}

func siteOf(address string) string {
	at, err := url.Parse(address)
	if err != nil {
		return ""
	}

	return at.Hostname() + strings.TrimRight(at.Path, "/")
}
