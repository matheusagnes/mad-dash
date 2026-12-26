package connector

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const shopifyVersion = "2026-10"

var shopify = &lister{
	spec: Spec{
		Name: "shopify", Title: "Shopify", Category: Sales, Version: shopifyVersion, Ends: "2027-10-16",
		Docs: "https://shopify.dev/docs/api/admin-graphql/latest/queries/orders",
		Auth: Auth{Fields: typed("shop", "clientId", "clientSecret!"), Enter: enter("", func(s *Session) *Call {
			return &Call{URL: s.Base(shopifyHost(s)) + "/admin/oauth/access_token", Form: url.Values{
				"grant_type": {"client_credentials"}, "client_id": {s.Fields["clientId"]}, "client_secret": {s.Fields["clientSecret"]},
			}}
		})},
		Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		shop, err := shopifyShop(ctx, s)
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(shop, "id")), Name: plain(At(shop, "name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		shop, err := shopifyShop(ctx, s)
		if err != nil {
			return nil, err
		}

		return []Account{{
			ID: plain(At(shop, "id")), Name: plain(At(shop, "name")), Currency: plain(At(shop, "currencyCode")), Timezone: plain(At(shop, "ianaTimezone")),
		}}, nil
	},
	feeds: []feed{
		shopifyFeed("orders", 40, Table{Name: "orders", Mode: Changed, Key: []string{"order_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "createdAt"}, {Name: "order_id", Type: Text, From: "id"}, {Name: "order_number", Type: Text, From: "name"},
			{Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
			{Name: "cancelled_at", Type: Moment, From: "cancelledAt"},
			{Name: "payment_status", Type: Text, From: "displayFinancialStatus"}, {Name: "shipping_status", Type: Text, From: "displayFulfillmentStatus"},
			{Name: "is_paid", Type: Boolean, From: "displayFinancialStatus"}, {Name: "currency", Type: Text, From: "currencyCode"},
			money("total", "totalPriceSet"), money("subtotal", "subtotalPriceSet"), money("discount", "totalDiscountsSet"),
			money("shipping", "totalShippingPriceSet"), money("tax", "totalTaxSet"), money("refunded", "totalRefundedSet"),
			{Name: "payment_method", Type: Text, From: "paymentGatewayNames.0"}, {Name: "sales_channel", Type: Text, From: "sourceName"},
			{Name: "customer_id", Type: Text, From: "customer.id"}, {Name: "city", Type: Text, From: "shippingAddress.city"},
			{Name: "region", Type: Text, From: "shippingAddress.provinceCode"}, {Name: "country", Type: Text, From: "shippingAddress.countryCodeV2"},
			{Name: "customer_name", Type: Text, From: "customer.displayName", Personal: true}, {Name: "customer_email", Type: Text, From: "email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "phone", Personal: true},
		}}, values{"is_paid": oneOf("displayFinancialStatus", "PAID", "PARTIALLY_REFUNDED")}, ""),
		shopifyItems(),
		shopifyFeed("products", 100, Table{Name: "products", Mode: Changed, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "title"}, {Name: "category", Type: Text, From: "productType"},
			{Name: "brand", Type: Text, From: "vendor"}, {Name: "status", Type: Text, From: "status"},
			{Name: "price", Type: Number, Money: true, From: "priceRangeV2.minVariantPrice.amount"}, {Name: "stock", Type: Number, From: "totalInventory"},
			{Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
		}}, nil, ""),
		shopifyFeed("customers", 100, Table{Name: "customers", Mode: Changed, Key: []string{"customer_id"}, Columns: []Column{
			{Name: "customer_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "createdAt"}, {Name: "updated_at", Type: Moment, From: "updatedAt"},
			{Name: "orders_count", Type: Integer, From: "numberOfOrders"}, {Name: "total_spent", Type: Number, Money: true, From: "amountSpent.amount"},
			{Name: "city", Type: Text, From: "defaultAddress.city"}, {Name: "region", Type: Text, From: "defaultAddress.provinceCode"},
			{Name: "country", Type: Text, From: "defaultAddress.countryCodeV2"},
			{Name: "customer_name", Type: Text, From: "displayName", Personal: true}, {Name: "customer_email", Type: Text, From: "defaultEmailAddress.emailAddress", Personal: true},
			{Name: "customer_phone", Type: Text, From: "defaultPhoneNumber.phoneNumber", Personal: true},
		}}, nil, ""),
	},
}

// money is an amount in the currency of the shop, and not in the one that the buyer saw.
func money(name, from string) Column {
	return Column{Name: name, Type: Number, Money: true, From: from + ".shopMoney.amount"}
}

func shopifyHost(s *Session) string {
	return "https://" + siteName(s.Fields["shop"], "myshopify.com") + ".myshopify.com"
}

func shopifyCall(s *Session, query string, variables map[string]any) *Call {
	return &Call{
		URL: s.Base(shopifyHost(s)) + "/admin/api/" + shopifyVersion + "/graphql.json", JSON: map[string]any{"query": query, "variables": variables},
		Sign:  func(r *http.Request) { r.Header.Set("X-Shopify-Access-Token", s.Token) },
		Judge: shopifyJudge,
	}
}

// shopifyJudge finds the errors, which come with a status of success.
func shopifyJudge(answer *Answer) error {
	if err := judge(answer); err != nil {
		return err
	}
	decoded, err := decode(answer.Body)
	if err != nil {
		return err
	}
	list, _ := At(decoded, "errors").([]any)
	if len(list) == 0 {
		return nil
	}
	switch code := reason(At(list[0], "extensions.code")); code {
	case "THROTTLED":
		cost := At(decoded, "extensions.cost")
		number := func(path string) float64 {
			found, _ := strconv.ParseFloat(plain(At(cost, path)), 64)

			return found
		}
		wait := 1.0
		if rate := number("throttleStatus.restoreRate"); rate > 0 {
			wait = max(1, (number("requestedQueryCost")-number("throttleStatus.currentlyAvailable"))/rate)
		}

		return &Failure{Code: Limited, Reason: code, After: time.Duration(math.Ceil(wait)) * time.Second}
	case "ACCESS_DENIED":
		return fail(Forbidden, code)
	case "INTERNAL_SERVER_ERROR", "TIMEOUT":
		return fail(Unavailable, code)
	default:
		return fail(Rejected, code)
	}
}

func shopifyShop(ctx context.Context, s *Session) (any, error) {
	answer, err := s.Ask(ctx, shopifyCall(s, "{ shop { id name currencyCode ianaTimezone } }", nil))
	if err != nil {
		return nil, err
	}

	return At(answer, "data.shop"), nil
}

// The sizes keep the cost of a question under the 1,000 points that the service takes.
//
// shopifyFeed asks only for the columns that are wanted: the ones about people are refused to an app
// that nobody allowed to see them.
func shopifyFeed(list string, size int, table Table, made values, more string) feed {
	return feed{
		Table: table, records: "data." + list + ".nodes", made: made,
		paging: Paging{Kind: ByCursor, Param: "variables.after", Next: "data." + list + ".pageInfo.endCursor", More: "data." + list + ".pageInfo.hasNextPage"},
		calls: func(s *Session, r *Request) []*Call {
			paths := []string{"id"}
			for _, column := range r.Columns {
				if path, above := strings.CutPrefix(column.From, "^"); column.From != "" && (above || more == "") {
					paths = append(paths, path)
				}
			}
			variables := map[string]any{"first": size}
			if !r.Since.IsZero() {
				variables["filter"] = "updated_at:>='" + r.Since.UTC().Format(time.RFC3339) + "'"
			}

			return []*Call{shopifyCall(s, "query($first: Int!, $after: String, $filter: String) { "+list+
				"(first: $first, after: $after, query: $filter, sortKey: UPDATED_AT) { pageInfo { hasNextPage endCursor } nodes { "+selection(paths)+" "+more+" } } }", variables)}
		},
	}
}

const shopifyItem = `pageInfo { hasNextPage endCursor } nodes { id name sku quantity variant { id } product { id }
	originalUnitPriceSet { shopMoney { amount } } discountedTotalSet { shopMoney { amount } } }`

func shopifyItems() feed {
	items := shopifyFeed("orders", 10, Table{Name: "order_items", Mode: Changed, Key: []string{"order_id", "item_id"}, Columns: []Column{
		{Name: "date", Type: Date, From: "^createdAt"}, {Name: "order_id", Type: Text, From: "^id"}, {Name: "item_id", Type: Text, From: "id"},
		{Name: "payment_status", Type: Text, From: "^displayFinancialStatus"}, {Name: "is_paid", Type: Boolean, From: "^displayFinancialStatus"},
		{Name: "product_id", Type: Text, From: "product.id"}, {Name: "variant_id", Type: Text, From: "variant.id"}, {Name: "product", Type: Text, From: "name"},
		{Name: "sku", Type: Text}, {Name: "quantity", Type: Number}, money("price", "originalUnitPriceSet"), money("total", "discountedTotalSet"),
	}}, values{"is_paid": oneOf("displayFinancialStatus", "PAID", "PARTIALLY_REFUNDED")}, "lineItems(first: 10) { "+shopifyItem+" }")
	// An order with more things than fit goes on in questions of its own.
	items.items = func(ctx context.Context, s *Session, order any) ([]any, error) {
		found, _ := At(order, "lineItems.nodes").([]any)
		if more, _ := At(order, "lineItems.pageInfo.hasNextPage").(bool); !more {
			return found, nil
		}
		call := shopifyCall(s, "query($id: ID!, $after: String) { order(id: $id) { lineItems(first: 100, after: $after) { "+shopifyItem+" } } }",
			map[string]any{"id": plain(At(order, "id"))})
		paging := Paging{Kind: ByCursor, Param: "variables.after", Next: "data.order.lineItems.pageInfo.endCursor", More: "data.order.lineItems.pageInfo.hasNextPage"}
		_, err := s.Each(ctx, call, "data.order.lineItems.nodes", paging, plain(At(order, "lineItems.pageInfo.endCursor")), func(_ any, more []any) (bool, error) {
			found = append(found, more...)

			return true, nil
		})

		return found, err
	}

	return items
}

// selection writes the fields of GraphQL that lead to some paths.
func selection(paths []string) string {
	var names []string
	deeper := map[string][]string{}
	for _, path := range paths {
		first, rest, nested := strings.Cut(path, ".")
		if !slices.Contains(names, first) {
			names = append(names, first)
		}
		if _, err := strconv.Atoi(rest); nested && err != nil {
			deeper[first] = append(deeper[first], rest)
		}
	}
	for i, name := range names {
		if inner := deeper[name]; inner != nil {
			names[i] = name + " { " + selection(inner) + " }"
		}
	}

	return strings.Join(names, " ")
}
