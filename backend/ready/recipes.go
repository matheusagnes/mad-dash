package ready

import (
	"app/engine/connector"
	"app/engine/widget"
)

// card is a chart of a ready dashboard: numbers of a table, by something. A number is a column, or
// one of the ratios.
type card struct {
	table   string
	as      widget.Type
	numbers []string
	by      []string
	width   int
	height  int
	on      string // the column with the day of the row, when it is not the date
	only    string // a column that says which rows count
	current bool   // it is about now, whatever the period of the dashboard
}

// at takes another column for the period, and for the days.
func (c card) at(column string) card {
	c.on = column

	return c
}

// when counts only the rows where a column says yes.
func (c card) when(column string) card {
	c.only = column

	return c
}

func (c card) day() string {
	if c.on == "" {
		return day
	}

	return c.on
}

func summary(table string, numbers ...string) card { return tile(table, 12, numbers...) }

func tile(table string, width int, numbers ...string) card {
	return card{table: table, as: widget.KPIs, numbers: numbers, width: width, height: 2}
}

func daily(table string, width int, numbers ...string) card {
	return card{table: table, as: widget.Area, numbers: numbers, by: []string{day}, width: width, height: 4}
}

// each is for numbers that cannot be added up: a line for each account.
func each(table string, width int, number string) card {
	return split(table, account, width, number)
}

func top(table, by string, width int, number string) card {
	return card{table: table, as: widget.Bar, numbers: []string{number}, by: []string{by}, width: width, height: 4}
}

func share(table, by string, width int, number string) card {
	return card{table: table, as: widget.Donut, numbers: []string{number}, by: []string{by}, width: width, height: 4}
}

func list(table string, by []string, numbers ...string) card {
	return card{table: table, as: widget.Table, numbers: numbers, by: by, width: 12, height: 5}
}

func split(table, by string, width int, number string) card {
	return card{table: table, as: widget.Line, numbers: []string{number}, by: []string{day, by}, width: width, height: 4}
}

const (
	day     = "date"
	account = "account_name"
	// count is the number of rows of any table.
	count = "count"
)

// shop is for the services with orders in one currency.
func shop(more ...card) []card {
	return append([]card{
		summary("orders", "total", count, "average_order", "discount").when("is_paid"),
		daily("orders", 8, "total").when("is_paid"), share("orders", "payment_method", 4, count).when("is_paid"),
		top("order_items", "product", 6, "total").when("is_paid"), top("orders", "region", 6, "total").when("is_paid"),
		list("order_items", []string{"product", "sku"}, "quantity", "total").when("is_paid"),
	}, more...)
}

// store is for the services that sell in many currencies. Money is only added where the currency is
// one of the groups.
func store(more ...card) []card {
	return append([]card{
		tile("sales", 4, count).when("is_paid"), split("sales", "currency", 8, "total").when("is_paid"),
		top("sales", "product", 6, count).when("is_paid"), share("sales", "payment_method", 6, count).when("is_paid"),
		list("sales", []string{"product", "currency"}, count, "total").when("is_paid"),
		list("sales", []string{"net_currency"}, "net", count).when("is_paid"),
		top("sales", "source", 6, count).when("is_paid"), share("sales", "status", 6, count),
	}, more...)
}

// crm shows the money of the deals that were won, which are of the day when each one closed.
func crm(more ...card) []card {
	return append([]card{
		tile("deals", 4, count).at("created_at"), tile("deals", 4, count, "amount").at("closed_at").when("is_won"), tile("deals", 4, count).at("closed_at").when("is_lost"),
		daily("deals", 8, "amount").at("closed_at").when("is_won"), share("deals", "lost_reason", 4, count).at("closed_at").when("is_lost"),
		top("deals", "owner", 6, "amount").at("closed_at").when("is_won"), top("deals", "stage", 6, count).at("created_at"),
		list("deals", []string{"pipeline", "stage"}, count, "amount").at("created_at"),
		daily("contacts", 12, count).at("created_at"),
	}, more...)
}

// mail is for the services of e-mail. More are the cards of what else each one has.
func mail(more ...card) []card {
	return append([]card{
		summary("mailings", "recipients", "open_rate", "people_click_rate", "unsubscribe_rate"),
		daily("mailings", 6, "recipients"), top("mailings", "mailing", 6, "unique_opens"),
		list("mailings", []string{day, "mailing"}, "recipients", "delivered", "open_rate", "people_click_rate", "bounces", "unsubscribes"),
		top("mailings", "mailing", 6, "unique_clicks"), daily("mailings", 6, "unsubscribes"),
	}, more...)
}

// campaigns is for the networks of ads that are read by campaign.
func campaigns(more ...card) []card {
	return append([]card{
		summary("totals", "spend", "impressions", "clicks", "click_through"),
		daily("totals", 8, "spend"), share("by_campaign", "campaign", 4, "spend"),
		top("by_campaign", "campaign", 6, "clicks"), daily("totals", 6, "clicks"),
	}, more...)
}

// health is at the end of the dashboard of every service whose accounts have a score.
var health = []card{
	each(connector.Health, 12, "health_score"),
	{table: connector.Findings, as: widget.Table, numbers: []string{"points"}, by: []string{account, "severity", "finding", "campaign", "evidence", "advice"}, width: 12, height: 5, current: true},
}

// recipes are the dashboards, by the name of the connector. A service without one has none to
// offer. A card is left out when its table is not read.
var recipes = map[string][]card{
	"meta_ads": {
		summary("totals", "spend", "impressions", "clicks", "click_through"),
		summary("totals", "leads", "cost_per_lead", "purchases", "purchase_return"),
		daily("totals", 8, "spend"), share("placements", "platform", 4, "spend"),
		top("performance", "campaign", 6, "spend"), each("totals", 6, "reach"),
		list("performance", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "cost_per_click", "leads", "cost_per_lead", "purchases", "purchase_return"),
		top("audience", "age", 6, "spend"), top("audience", "gender", 6, "spend"),
		list("performance", []string{"ad_group", "ad"}, "spend", "clicks", "click_through", "leads", "purchases"),
	},
	"google_ads": {
		summary("totals", "spend", "impressions", "clicks", "click_through"),
		summary("totals", "conversions", "cost_per_conversion", "conversion_value", "conversion_return"),
		daily("totals", 8, "spend"), share("by_campaign", "channel", 4, "spend"),
		top("by_campaign", "campaign", 6, "spend"), top("by_keyword", "keyword", 6, "clicks"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "cost_per_click", "conversions", "cost_per_conversion", "conversion_return"),
		list("by_keyword", []string{"keyword", "match_type"}, "spend", "clicks", "click_through", "conversions", "cost_per_conversion"),
	},
	"google_analytics": {
		summary("totals", "sessions", "page_views", "engagement_rate", "session_length"),
		summary("totals", "conversions", "conversion_rate", "purchases", "revenue"),
		daily("totals", 8, "sessions"), share("devices", "device", 4, "sessions"),
		top("channels", "channel", 6, "sessions"), each("totals", 6, "active_users"),
		list("channels", []string{"channel", "source", "medium"}, "sessions", "engagement_rate", "conversions", "conversion_rate", "revenue"),
		top("pages", "page", 6, "page_views"), top("places", "city", 6, "sessions"),
		list("events", []string{"event"}, "event_count"),
	},
	"google_search_console": {
		summary("totals", "clicks", "impressions", "click_through", "average_position"),
		daily("totals", 8, "clicks"), share("devices", "device", 4, "clicks"),
		daily("totals", 6, "impressions"), top("places", "country", 6, "clicks"),
		list("queries", []string{"query"}, "clicks", "impressions", "click_through", "average_position"),
		list("pages", []string{"page"}, "clicks", "impressions", "click_through", "average_position"),
	},
	"facebook_pages": {
		summary("days", "views", "engagement", "new_followers", "profile_views"),
		each("followers", 6, "followers"), each("days", 6, "reach"),
		daily("days", 6, "views"), daily("days", 6, "engagement"),
		list("posts", []string{day, "post"}, "views", "clicks", "reactions", "shares"),
	},
	"instagram": {
		summary("days", "views", "engagement", "profile_views", "link_clicks"),
		each("followers", 6, "followers"), each("days", 6, "reach"),
		daily("days", 6, "views"), daily("days", 6, "engagement"),
		share("posts", "format", 4, "views"), daily("days", 8, "new_followers"),
		list("posts", []string{day, "post"}, "views", "likes", "comments", "saves", "shares"),
		list("stories", []string{day}, "views", "replies", "shares"),
	},
	"youtube": {
		summary("days", "views", "watch_minutes", "new_followers", "lost_followers"),
		each("followers", 6, "followers"), daily("days", 6, "views"),
		share("traffic", "source", 6, "views"), share("devices", "device", 6, "watch_minutes"),
		list("posts", []string{day, "post"}, "views", "likes", "comments"),
	},
	"threads": {
		summary("days", "views", "likes", "replies", "reposts"),
		each("followers", 6, "followers"), daily("days", 6, "views"),
		share("posts", "format", 4, "views"), daily("days", 8, "link_clicks"),
		list("posts", []string{day, "post"}, "views", "likes", "replies", "reposts", "quotes", "shares"),
	},
	"tiktok": {
		summary("posts", "views", "likes", "comments", "shares"),
		each("followers", 6, "followers"), daily("posts", 6, "views"),
		top("posts", "post", 6, "views"), top("posts", "post", 6, "likes"),
		list("posts", []string{day, "post"}, "views", "likes", "comments", "shares"),
	},
	"pinterest": {
		summary("days", "impressions", "engagement", "clicks", "link_clicks"),
		each("followers", 6, "followers"), daily("days", 6, "impressions"), daily("days", 6, "saves"), daily("days", 6, "link_clicks"),
		list("posts", []string{day, "post"}, "impressions", "clicks", "link_clicks", "reactions"),
	},
	"tiktok_ads": campaigns(
		summary("totals", "conversions", "cost_per_conversion", "purchases", "purchase_return"), each("totals", 6, "reach"), daily("totals", 6, "video_views"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "conversions", "cost_per_conversion", "leads", "purchases", "purchase_return"),
	),
	"microsoft_ads": campaigns(
		summary("totals", "conversions", "cost_per_conversion", "conversion_value", "conversion_return"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "conversions", "cost_per_conversion", "conversion_return"),
	),
	"spotify_ads": campaigns(
		summary("totals", "completes", "leads", "purchases", "purchase_value"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "completes", "clicks", "leads", "purchases"),
	),
	"linkedin_pages": {
		summary("days", "impressions", "clicks", "likes", "comments", "shares"),
		each("followers", 6, "followers"), each("days", 6, "reach"), daily("days", 6, "impressions"), daily("new_followers_by_day", 6, "organic_followers"),
		list("days", []string{day}, "impressions", "clicks", "likes", "comments", "shares"),
	},
	"business_profile": {
		summary("days", "website_clicks", "call_clicks", "direction_requests", "message_clicks"),
		daily("days", 6, "search_mobile_views", "search_desktop_views"), daily("days", 6, "map_mobile_views", "map_desktop_views"),
		daily("days", 6, "website_clicks"), daily("days", 6, "direction_requests"),
		list("days", []string{day}, "website_clicks", "call_clicks", "direction_requests", "message_clicks", "bookings"),
	},
	"local_services": {
		summary("leads", count), tile("leads", 6, count).when("is_charged"), tile("by_campaign", 6, "spend"),
		daily("leads", 8, count), share("leads", "lead_type", 4, count), top("leads", "campaign", 6, count), daily("by_campaign", 6, "spend"),
		list("leads", []string{"category", "lead_status"}, count),
	},
	"linkedin_ads": campaigns(
		summary("totals", "leads", "cost_per_lead", "conversions", "conversion_return"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "leads", "cost_per_lead", "conversions"),
	),
	"pinterest_ads": campaigns(
		summary("totals", "purchases", "cost_per_purchase", "purchase_value", "purchase_return"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "leads", "purchases", "purchase_return"),
	),
	"x_ads": campaigns(
		summary("totals", "link_clicks", "engagement", "video_views", "new_followers"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "link_clicks", "engagement", "video_views"),
	),
	"chatgpt_ads": campaigns(
		summary("totals", "conversions", "cost_per_conversion", "purchase_value", "purchase_return"),
		list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "click_through", "conversions", "cost_per_conversion", "purchase_return"),
	),
	"cardapio_web": {
		summary("days", "revenue", "orders", "revenue_per_order"), daily("days", 8, "revenue"), share("by_channel", "channel", 4, "revenue"),
		daily("days", 6, "orders"), top("products_by_day", "product", 6, "revenue"),
		list("products_by_day", []string{"product", "category"}, "quantity", "revenue"),
	},
	"repediu": {
		summary("days", "revenue", "orders", "revenue_per_order"), tile("conversions_list", 6, "amount", count), tile("conversions_list", 6, "amount").when("is_recovered"),
		daily("days", 6, "revenue"), daily("conversions_list", 6, "amount"),
		top("conversions_list", "campaign", 6, "amount"), daily("by_campaign", 6, "messages"),
		list("by_campaign", []string{"campaign"}, "messages", "delivered", "messages_read", "clicks", "spend"),
	},
	"ifood": {
		summary("orders", "total", count, "average_order", "net").when("is_concluded"), daily("orders", 8, "total").when("is_concluded"),
		share("by_channel", "channel", 4, "revenue"), top("orders", "payment_method", 6, "total").when("is_concluded"),
		daily("payouts", 6, "amount").when("is_payout"), top("charges", "charge", 6, "amount").when("is_in_payout"), top("orders", "status", 6, count),
	},
	"kwai_ads": campaigns(list("by_campaign", []string{"campaign"}, "spend", "impressions", "clicks", "conversions")),
	"callrail": {
		summary("calls", count, "duration_seconds"), tile("calls", 6, count).when("is_answered"), tile("calls", 6, count).when("is_first_call"),
		daily("calls", 8, count), share("calls", "direction", 4, count), top("calls", "source", 6, count), top("calls", "campaign", 6, count),
		list("calls", []string{"source", "campaign"}, count, "duration_seconds"),
	},
	"twilio": {
		summary("totals", "spend"), daily("totals", 8, "spend"), share("usage", "service", 4, "spend"),
		split("usage", "service", 6, "spend"), top("usage", "service", 6, "spend"),
		list("usage", []string{"service"}, "uses", "spend"),
	},
	"ahrefs": {
		each("search_traffic", 6, "organic_visits"), each("search_traffic", 6, "paid_visits"),
		each("referring_sites", 6, "domains"), each("authority", 6, "domain_rating"),
		list("keywords", []string{day}, "average_rank", "ranked"), list("mobile_keywords", []string{day}, "average_rank", "ranked"),
	},
	"keyword_com": {
		tile("keywords", 6, "average_rank"), tile("keywords", 6, "ranked"),
		split("keywords", account, 6, "average_rank"), daily("keywords", 6, "ranked"),
		top("keywords", "page", 12, "ranked"), list("keywords", []string{"keyword", "location"}, "average_rank"),
	},
	"shopify":     shop(share("orders", "sales_channel", 6, "total").when("is_paid"), top("order_items", "product", 6, "quantity").when("is_paid")),
	"woocommerce": shop(),
	"nuvemshop":   shop(share("orders", "sales_channel", 6, "total").when("is_paid"), share("orders", "shipping_status", 6, count)),
	"olist": {
		summary("orders", "total", count, "average_order"),
		daily("orders", 8, "total"), share("orders", "sales_channel", 4, "total"),
		top("orders", "seller", 6, "total"), top("orders", "region", 6, "total"),
		list("orders", []string{"status"}, count, "total"), daily("invoices", 12, "total"),
	},
	"hotmart": store(),
	"kiwify":  store(top("sales", "campaign", 12, count).when("is_paid")),
	"eduzz":   store(top("sales", "campaign", 12, count).when("is_paid")),
	"rd_crm":  crm(top("deals", "source", 6, "amount").at("closed_at").when("is_won"), top("deals", "campaign", 6, "amount").at("closed_at").when("is_won")),
	"hubspot": crm(top("deals", "source", 6, "amount").at("closed_at").when("is_won"), share("contacts", "lifecycle_stage", 6, count).at("created_at")),
	"kommo":   crm(),
	"gohighlevel": crm(
		top("deals", "source", 6, "amount").at("closed_at").when("is_won"), top("contacts", "source", 6, count).at("created_at"),
	),
	// Each deal has a currency of its own.
	"pipedrive": {
		tile("deals", 4, count).at("created_at"), tile("deals", 4, count).at("closed_at").when("is_won"), tile("deals", 4, count).at("closed_at").when("is_lost"),
		split("deals", "currency", 8, "amount").at("closed_at").when("is_won"), share("deals", "lost_reason", 4, count).at("closed_at").when("is_lost"),
		top("deals", "owner", 6, count).at("closed_at").when("is_won"), top("deals", "stage", 6, count).at("created_at"),
		list("deals", []string{"pipeline", "stage", "currency"}, count, "amount").at("created_at"),
		daily("contacts", 12, count).at("created_at"),
	},
	"rd_marketing": mail(
		summary("funnel", "visitors", "leads", "qualified_leads", "opportunities", "sales_count"), daily("funnel", 12, "leads"),
		list("conversion_pages", []string{"page", "format"}, "visits", "conversions", "visit_conversion"),
		list("automation_mailings", []string{"automation", "mailing"}, "delivered", "open_rate", "people_click_rate", "unsubscribes"),
	),
	"mailchimp": mail(split("email_lists", "list", 12, "subscribers")),
	"egoi":      mail(summary("mailings", "revenue", "orders_count")),
	"klaviyo": mail(
		summary("mailings", "revenue", "orders_count"),
		list("automation_mailings", []string{"automation", "mailing"}, "recipients", "open_rate", "people_click_rate", "revenue"), daily("automation_mailings", 12, "revenue"),
	),
	"activecampaign":    mail(tile("deals", 6, count).at("created_at"), tile("deals", 6, count).at("updated_at").when("is_won")),
	"hubspot_marketing": mail(top("mailings", "campaign", 12, "unique_clicks")),
}

// ratio is a number that cannot be added up, made of two that can: for a period, the sum of one
// divided by the sum of the other. With weigh, the numerator is each row times what it counts for.
type ratio struct {
	name        string
	part, whole string
	needs       string // another column that the table has to have
	weigh       bool
	times       int
	is          string // the meaning of the number, as in a model
	suffix      string
	lower       bool // going down is good
	titles      [4]string
}

// ratios go in every table that has both of their columns.
var ratios = []ratio{
	{name: "click_through", part: "clicks", whole: "impressions", is: "percent", titles: [4]string{"Click rate", "Taxa de cliques", "Tasa de clics", "Taux de clics"}},
	{name: "cost_per_click", part: "spend", whole: "clicks", is: "currency", lower: true, titles: [4]string{"Cost per click", "Custo por clique", "Costo por clic", "Coût par clic"}},
	{name: "cost_per_mille", part: "spend", whole: "impressions", times: 1000, is: "currency", lower: true, titles: [4]string{"Cost per thousand impressions", "Custo por mil impressões", "Costo por mil impresiones", "Coût pour mille impressions"}},
	{name: "cost_per_lead", part: "spend", whole: "leads", is: "currency", lower: true, titles: [4]string{"Cost per lead", "Custo por lead", "Costo por lead", "Coût par prospect"}},
	{name: "cost_per_purchase", part: "spend", whole: "purchases", is: "currency", lower: true, titles: [4]string{"Cost per purchase", "Custo por compra", "Costo por compra", "Coût par achat"}},
	{name: "cost_per_conversion", part: "spend", whole: "conversions", is: "currency", lower: true, titles: [4]string{"Cost per conversion", "Custo por conversão", "Costo por conversión", "Coût par conversion"}},
	{name: "purchase_return", part: "purchase_value", whole: "spend", is: "quantity", suffix: "x", titles: [4]string{"Return on ad spend", "Retorno do investimento", "Retorno de la inversión", "Retour sur les dépenses publicitaires"}},
	{name: "conversion_return", part: "conversion_value", whole: "spend", is: "quantity", suffix: "x", titles: [4]string{"Return on ad spend", "Retorno do investimento", "Retorno de la inversión", "Retour sur les dépenses publicitaires"}},
	{name: "conversion_rate", part: "conversions", whole: "sessions", is: "percent", titles: [4]string{"Conversions per session", "Conversões por sessão", "Conversiones por sesión", "Conversions par session"}},
	{name: "engagement_rate", part: "engaged_sessions", whole: "sessions", is: "percent", titles: [4]string{"Engaged sessions", "Sessões com interação", "Sesiones con interacción", "Sessions avec engagement"}},
	{name: "session_length", part: "session_seconds", whole: "sessions", weigh: true, is: "duration", titles: [4]string{"Average session", "Duração média da sessão", "Duración media de la sesión", "Durée moyenne de la session"}},
	{name: "average_order", part: "total", whole: count, needs: "order_number", is: "currency", titles: [4]string{"Average order", "Ticket médio", "Valor medio del pedido", "Panier moyen"}},
	{name: "open_rate", part: "unique_opens", whole: "delivered", is: "percent", titles: [4]string{"Open rate", "Taxa de abertura", "Tasa de apertura", "Taux d’ouverture"}},
	{name: "people_click_rate", part: "unique_clicks", whole: "delivered", is: "percent", titles: [4]string{"Click rate", "Taxa de cliques", "Tasa de clics", "Taux de clics"}},
	{name: "unsubscribe_rate", part: "unsubscribes", whole: "delivered", is: "percent", lower: true, titles: [4]string{"Unsubscribe rate", "Taxa de descadastro", "Tasa de bajas", "Taux de désabonnement"}},
	{name: "visit_conversion", part: "conversions", whole: "visits", is: "percent", titles: [4]string{"Conversion rate", "Taxa de conversão", "Tasa de conversión", "Taux de conversion"}},
	{name: "revenue_per_order", part: "revenue", whole: "orders", is: "currency", titles: [4]string{"Average order", "Ticket médio", "Valor medio del pedido", "Panier moyen"}},
	{name: "average_rank", part: "rank", whole: "ranked", weigh: true, is: "quantity", lower: true, titles: [4]string{"Average position", "Posição média", "Posición media", "Position moyenne"}},
	{name: "average_position", part: "position", whole: "impressions", weigh: true, is: "quantity", lower: true, titles: [4]string{"Average position", "Posição média", "Posición media", "Position moyenne"}},
}

var (
	summaryWord  = [4]string{"Summary", "Resumo", "Resumen", "Résumé"}
	beforeWord   = [4]string{"than the period before", "que no período anterior", "que en el período anterior", "par rapport à la période précédente"}
	periodWord   = [4]string{"Period", "Período", "Período", "Période"}
	accountWord  = [4]string{"Account", "Conta", "Cuenta", "Compte"}
	dayWord      = [4]string{"day", "dia", "día", "jour"}
	byWord       = [4]string{"by", "por", "por", "par"}
	perWeight    = [4]string{"%s weighed by %s", "%s ponderado por %s", "%s ponderado por %s", "%s pondéré par %s"}
	highestWords = [4]string{"%s (highest day)", "%s (maior dia)", "%s (día más alto)", "%s (jour le plus haut)"}
)
