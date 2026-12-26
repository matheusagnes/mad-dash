package ready

import "app/engine/widget"

// card is a chart of a ready dashboard: numbers of a table, by something. A number is a column, or
// one of the ratios.
type card struct {
	table   string
	as      widget.Type
	numbers []string
	by      []string
	width   int
	height  int
}

func summary(table string, numbers ...string) card {
	return card{table, widget.KPIs, numbers, nil, 12, 2}
}

func daily(table string, width int, numbers ...string) card {
	return card{table, widget.Area, numbers, []string{day}, width, 4}
}

// each is for numbers that cannot be added up: a line for each account.
func each(table string, width int, number string) card {
	return card{table, widget.Line, []string{number}, []string{day, account}, width, 4}
}

func top(table, by string, width int, number string) card {
	return card{table, widget.Bar, []string{number}, []string{by}, width, 4}
}

func share(table, by string, width int, number string) card {
	return card{table, widget.Donut, []string{number}, []string{by}, width, 4}
}

func list(table string, by []string, numbers ...string) card {
	return card{table, widget.Table, numbers, by, 12, 5}
}

const (
	day     = "date"
	account = "account_name"
)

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
}

// ratio is a number that cannot be added up, made of two that can: for a period, the sum of one
// divided by the sum of the other. With weigh, the numerator is each row times what it counts for.
type ratio struct {
	name        string
	part, whole string
	weigh       bool
	times       int
	is          string // the meaning of the number, as in a model
	suffix      string
	lower       bool // going down is good
	titles      [3]string
}

// ratios go in every table that has both of their columns.
var ratios = []ratio{
	{name: "click_through", part: "clicks", whole: "impressions", is: "percent", titles: [3]string{"Click rate", "Taxa de cliques", "Tasa de clics"}},
	{name: "cost_per_click", part: "spend", whole: "clicks", is: "currency", lower: true, titles: [3]string{"Cost per click", "Custo por clique", "Costo por clic"}},
	{name: "cost_per_mille", part: "spend", whole: "impressions", times: 1000, is: "currency", lower: true, titles: [3]string{"Cost per thousand impressions", "Custo por mil impressões", "Costo por mil impresiones"}},
	{name: "cost_per_lead", part: "spend", whole: "leads", is: "currency", lower: true, titles: [3]string{"Cost per lead", "Custo por lead", "Costo por lead"}},
	{name: "cost_per_purchase", part: "spend", whole: "purchases", is: "currency", lower: true, titles: [3]string{"Cost per purchase", "Custo por compra", "Costo por compra"}},
	{name: "cost_per_conversion", part: "spend", whole: "conversions", is: "currency", lower: true, titles: [3]string{"Cost per conversion", "Custo por conversão", "Costo por conversión"}},
	{name: "purchase_return", part: "purchase_value", whole: "spend", is: "quantity", suffix: "x", titles: [3]string{"Return on ad spend", "Retorno do investimento", "Retorno de la inversión"}},
	{name: "conversion_return", part: "conversion_value", whole: "spend", is: "quantity", suffix: "x", titles: [3]string{"Return on ad spend", "Retorno do investimento", "Retorno de la inversión"}},
	{name: "conversion_rate", part: "conversions", whole: "sessions", is: "percent", titles: [3]string{"Conversions per session", "Conversões por sessão", "Conversiones por sesión"}},
	{name: "engagement_rate", part: "engaged_sessions", whole: "sessions", is: "percent", titles: [3]string{"Engaged sessions", "Sessões com interação", "Sesiones con interacción"}},
	{name: "session_length", part: "session_seconds", whole: "sessions", weigh: true, is: "duration", titles: [3]string{"Average session", "Duração média da sessão", "Duración media de la sesión"}},
	{name: "average_position", part: "position", whole: "impressions", weigh: true, is: "quantity", lower: true, titles: [3]string{"Average position", "Posição média", "Posición media"}},
}

var (
	summaryWord  = [3]string{"Summary", "Resumo", "Resumen"}
	beforeWord   = [3]string{"than the period before", "que no período anterior", "que en el período anterior"}
	periodWord   = [3]string{"Period", "Período", "Período"}
	accountWord  = [3]string{"Account", "Conta", "Cuenta"}
	dayWord      = [3]string{"day", "dia", "día"}
	byWord       = [3]string{"by", "por", "por"}
	perWeight    = [3]string{"%s weighed by %s", "%s ponderado por %s", "%s ponderado por %s"}
	highestWords = [3]string{"%s (highest day)", "%s (maior dia)", "%s (día más alto)"}
)
