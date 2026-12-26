package connector

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	nuvemshopAPI     = "https://api.nuvemshop.com.br/2025-03"
	nuvemshopVersion = "2025-03"
)

var nuvemshop = &lister{
	spec: Spec{
		Name: "nuvemshop", Title: "Nuvemshop", Category: Sales, Version: nuvemshopVersion,
		Docs: "https://tiendanube.github.io/api-documentation/intro",
		Auth: Auth{OAuth: &OAuth{
			App: "nuvemshop", Authorize: "https://www.nuvemshop.com.br/apps/{client_id}/authorize", Token: "https://www.nuvemshop.com.br/apps/authorize/token",
			JSON: true, Keep: map[string]string{"user_id": "store"},
		}, Asks: []Ask{
			// What the app may do is chosen when it is registered.
			{http.MethodGet, nuvemshopAPI, "/*/store"}, {http.MethodGet, nuvemshopAPI, "/*/orders"},
			{http.MethodGet, nuvemshopAPI, "/*/products"}, {http.MethodGet, nuvemshopAPI, "/*/customers"},
		}},
		Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		store, err := s.Ask(ctx, nuvemshopCall(s, "/store"))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(store, "id")), Name: localized(At(store, "name"), plain(At(store, "main_language")))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		store, err := s.Ask(ctx, nuvemshopCall(s, "/store"))
		if err != nil {
			return nil, err
		}

		return []Account{{
			ID: plain(At(store, "id")), Name: localized(At(store, "name"), plain(At(store, "main_language"))),
			Currency: plain(At(store, "main_currency")), Timezone: zones[plain(At(store, "country"))],
		}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "orders", Mode: Changed, Key: []string{"order_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "created_at"}, {Name: "order_id", Type: Text, From: "id"}, {Name: "order_number", Type: Text, From: "number"},
			{Name: "created_at", Type: Moment}, {Name: "paid_at", Type: Moment, Rare: true}, {Name: "cancelled_at", Type: Moment, Rare: true}, {Name: "updated_at", Type: Moment},
			{Name: "status", Type: Text}, {Name: "payment_status", Type: Text}, {Name: "shipping_status", Type: Text}, {Name: "is_paid", Type: Boolean}, {Name: "currency", Type: Text},
			{Name: "total", Type: Number, Money: true}, {Name: "subtotal", Type: Number, Money: true}, {Name: "discount", Type: Number, Money: true},
			{Name: "shipping", Type: Number, Money: true, From: "shipping_cost_customer"},
			{Name: "payment_method", Type: Text, From: "payment_details.method"}, {Name: "installments", Type: Integer, From: "payment_details.installments"},
			{Name: "sales_channel", Type: Text, From: "storefront"}, {Name: "customer_id", Type: Text, From: "customer.id"},
			{Name: "city", Type: Text, From: "billing_city"}, {Name: "region", Type: Text, From: "billing_province"}, {Name: "country", Type: Text, From: "billing_country"},
			{Name: "customer_name", Type: Text, From: "contact_name", Personal: true}, {Name: "customer_email", Type: Text, From: "contact_email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "contact_phone", Personal: true}, {Name: "customer_document", Type: Text, From: "contact_identification", Personal: true},
		}},
		calls: nuvemshopList("/orders", url.Values{"status": {"any"}, "since_id": {"0"}}), paging: nuvemshopPages, made: values{"is_paid": oneOf("payment_status", "paid", "partially_refunded")},
	}, {
		Table: Table{Name: "order_items", Mode: Changed, Key: []string{"order_id", "item_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "^created_at"}, {Name: "order_id", Type: Text, From: "^id"}, {Name: "item_id", Type: Text, From: "id"},
			{Name: "status", Type: Text, From: "^status"}, {Name: "is_paid", Type: Boolean},
			{Name: "product_id", Type: Text}, {Name: "variant_id", Type: Text}, {Name: "product", Type: Text, From: "name"}, {Name: "sku", Type: Text},
			{Name: "quantity", Type: Number}, {Name: "price", Type: Number, Money: true}, {Name: "total", Type: Number, Money: true},
		}},
		calls: nuvemshopList("/orders", url.Values{"status": {"any"}, "since_id": {"0"}}), paging: nuvemshopPages, items: inside("products"),
		made: values{"is_paid": oneOf("payment_status", "paid", "partially_refunded"), "total": times("quantity", "price")},
	}, {
		Table: Table{Name: "products", Mode: Changed, Key: []string{"variant_id"}, Columns: []Column{
			{Name: "variant_id", Type: Text, From: "id"}, {Name: "product_id", Type: Text, From: "^id"}, {Name: "product", Type: Text}, {Name: "sku", Type: Text},
			{Name: "status", Type: Text, From: "^visibility"}, {Name: "price", Type: Number, Money: true}, {Name: "sale_price", Type: Number, Money: true, From: "promotional_price"},
			{Name: "stock", Type: Number}, {Name: "created_at", Type: Moment, From: "^created_at"}, {Name: "updated_at", Type: Moment, From: "^updated_at"},
		}},
		calls: nuvemshopList("/products", url.Values{"since_id": {"0"}}), paging: nuvemshopPages, items: inside("variants"),
		made: values{"product": func(record, _ any) any { return localized(At(record, "name"), "") }},
	}, {
		Table: Table{Name: "customers", Mode: Changed, Key: []string{"customer_id"}, Columns: []Column{
			{Name: "customer_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment}, {Name: "total_spent", Type: Number, Money: true},
			{Name: "city", Type: Text, From: "default_address.city"}, {Name: "region", Type: Text, From: "default_address.province"}, {Name: "country", Type: Text, From: "default_address.country"},
			{Name: "customer_name", Type: Text, From: "name", Personal: true}, {Name: "customer_email", Type: Text, From: "email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "phone", Personal: true}, {Name: "customer_document", Type: Text, From: "identification", Personal: true},
		}},
		calls: nuvemshopList("/customers", url.Values{"since_id": {"0"}}), paging: nuvemshopPages,
	}},
}

// nuvemshopPages asks for what comes after the last id. By the number of the page the service stops
// at ten thousand.
var nuvemshopPages = Paging{Kind: ByLastItem, Param: "since_id", SizeParam: "per_page", Size: 200, ID: "id"}

func nuvemshopCall(s *Session, path string) *Call {
	return &Call{
		URL: s.Base(nuvemshopAPI) + "/" + url.PathEscape(s.Fields["store"]) + path, Sign: s.Bearer,
		// It refuses who does not say where to be found.
		Header: http.Header{"User-Agent": {"mad-dash (" + s.Site + ")"}},
		Judge: func(answer *Answer) error {
			err := judge(answer)
			if Is(err, Limited) {
				if reset, wrong := strconv.Atoi(answer.Header.Get("X-Rate-Limit-Reset")); wrong == nil {
					err.(*Failure).After = time.Duration(reset) * time.Millisecond
				}
			}

			return err
		},
	}
}

func nuvemshopList(path string, fixed url.Values) func(*Session, *Request) []*Call {
	return ask(nuvemshopCall, path, "updated_at_min", time.RFC3339, fixed)
}

// localized is a text that the service has in many languages.
func localized(texts any, language string) string {
	if text := plain(texts); text != "" {
		return text
	}
	if text := plain(At(texts, language)); language != "" && text != "" {
		return text
	}
	for _, text := range entriesOf(texts) {
		if found := plain(text); found != "" {
			return found
		}
	}

	return ""
}

// zones are for the services that only say the country of an account.
var zones = map[string]string{
	"BR": "America/Sao_Paulo", "AR": "America/Argentina/Buenos_Aires", "MX": "America/Mexico_City", "CL": "America/Santiago", "CO": "America/Bogota",
	"PE": "America/Lima", "UY": "America/Montevideo", "PT": "Europe/Lisbon", "ES": "Europe/Madrid", "US": "America/New_York",
}

// times multiplies two columns of an item.
func times(a, b string) func(record, item any) any {
	return func(_, item any) any {
		x, first := strconv.ParseFloat(plain(At(item, a)), 64)
		y, second := strconv.ParseFloat(plain(At(item, b)), 64)
		if first != nil || second != nil {
			return nil
		}

		return x * y
	}
}
