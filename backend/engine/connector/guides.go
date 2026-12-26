package connector

import "strings"

// guide is what an assistant has to know before it reads the numbers of a service. Said are the
// words that people call the service by, without accents and in lower case.
type guide struct {
	said []string
	text string
}

var guides = map[string]guide{
	"meta_ads":              {[]string{"meta", "facebook", "instagram", "ads", "anuncio", "anuncios"}, `Leads and purchases are counted by the attribution window chosen for the account, so they change for up to 28 days: compare only days with is_complete true, and say so when a period has others. Never add up or average reach and frequency: the same person is in many rows. Rates are the sum of one column divided by the sum of the other. The purchases that Meta counts are not the sales of the shop, and Google may count the same ones.`},
	"google_ads":            {[]string{"google", "ads", "anuncio", "anuncios", "adwords"}, `Conversions are of the day of the click, not of the sale, and arrive for up to 30 days: the last days look worse than they are. Keywords add up to less than the totals, because some campaigns have none: use the table of totals for an amount of the whole account. Rates are the sum of one column divided by the sum of the other. The same sale may be counted by Meta too.`},
	"google_analytics":      {[]string{"analytics", "ga4", "ga", "site", "sessoes", "sesiones", "sessions"}, `Users and active users are never added up between days, pages or channels: the same person is in many rows. Sessions, views and conversions are. The detailed tables may have less than the totals, because Google groups and hides small groups. Conversions here are the key events of the property, and do not match the ones of the ad networks, which count in another way.`},
	"google_search_console": {[]string{"search", "seo", "console", "busca", "buscas", "pesquisa", "pesquisas", "busqueda", "busquedas"}, `The average position is weighed by the impressions, and a lower one is better. Google leaves out rare searches, so the queries add up to less than the totals. The last three days are not whole. Clicks here are only of the results of Google, without ads.`},
	"facebook_pages":        {[]string{"facebook", "pagina", "page"}, `Reach is never added up between days or posts. Followers is a photo of each day, which began when the account was connected: for a period, take the last day, and new followers for how much it grew. The numbers of a post are of its whole life, on the day when it was published.`},
	"instagram":             {[]string{"instagram", "insta", "reels", "stories"}, `Reach and accounts engaged are never added up between days or posts. Followers is a photo of each day, which began when the account was connected: for a period, take the last day. The numbers of a post are of its whole life, on the day when it was published. Stories are only here from the day of the connection on.`},
	"shopify":               {[]string{"shopify", "loja", "tienda", "shop", "pedidos", "orders"}, orders + ` The refunded amount is in a column of its own, and total still has it.`},
	"woocommerce":           {[]string{"woocommerce", "woo", "loja", "tienda", "shop", "pedidos", "orders"}, orders + ` The refunded amount is in a column of its own, and total still has it.`},
	"nuvemshop":             {[]string{"nuvemshop", "tiendanube", "loja", "tienda", "shop", "pedidos", "orders"}, orders},
	"olist":                 {[]string{"olist", "tiny", "erp", "pedidos", "orders", "notas"}, `An order here has no column that says whether it was paid: look at status, and say which ones you counted. Orders and invoices are two views of the same sales, so never add one to the other. The items of the orders are not here.`},
	"hotmart":               {[]string{"hotmart", "infoproduto", "curso", "cursos"}, courses + ` What was left for whoever connected depends on role, which says whether they are the producer, a co-producer or an affiliate.`},
	"kiwify":                {[]string{"kiwify", "infoproduto", "curso", "cursos"}, courses},
	"eduzz":                 {[]string{"eduzz", "infoproduto", "curso", "cursos"}, courses},
	"rd_crm":                {[]string{"rd", "crm", "negociacao", "negociacoes", "negocio", "negocios", "deals", "vendedor", "vendedores"}, deals},
	"hubspot":               {[]string{"hubspot", "crm", "negociacao", "negociacoes", "negocio", "negocios", "deals", "vendedor", "vendedores"}, deals + ` The column amount is in the currency of the account, and original_amount in the one of each deal.`},
	"kommo":                 {[]string{"kommo", "amocrm", "crm", "negociacao", "negociacoes", "negocio", "negocios", "deals", "vendedor", "vendedores"}, deals},
	"gohighlevel":           {[]string{"gohighlevel", "highlevel", "ghl", "crm", "oportunidade", "oportunidades", "deals"}, deals},
	"pipedrive":             {[]string{"pipedrive", "crm", "negociacao", "negociacoes", "negocio", "negocios", "deals", "vendedor", "vendedores"}, deals + ` Each deal is in its own currency: group by currency before you add up amount.`},
	"rd_marketing":          {[]string{"rd", "email", "emails", "marketing", "leads", "funil"}, mailings + ` The funnel counts what happened in each day, and not the same people all the way down: opportunities divided by leads of a day is only an estimate.`},
	"activecampaign":        {[]string{"activecampaign", "email", "emails", "automacao", "automacoes"}, mailings + ` An e-mail of an automation has the numbers of its whole life. The amount of a deal is in its own currency: group by currency before you add up.`},
	"mailchimp":             {[]string{"mailchimp", "email", "emails", "newsletter"}, mailings + ` The subscribers are a photo of each day, which began when the account was connected. Revenue is in the currency of each row.`},
	"egoi":                  {[]string{"egoi", "email", "emails", "newsletter"}, mailings},
	"klaviyo":               {[]string{"klaviyo", "email", "emails", "newsletter"}, mailings + ` Revenue is what the service gives credit to the message for, and not all the sales of the shop. The people of an automation are counted once in each day, so a sum of days may count somebody twice.`},
	"hubspot_marketing":     {[]string{"hubspot", "email", "emails", "newsletter"}, mailings + ` An e-mail of an automation has the numbers of its whole life.`},
}

const (
	orders   = `Only orders with is_paid true are sales. The table of items has the same column, and one order in many rows: count orders in the table of orders. An order belongs to the day when it was made, and may be paid or refunded later, so the last days still change.`
	courses  = `Only rows with is_paid true are sales. The sales are in many currencies: group by currency before you add up total, and by net_currency before you add up net. Net is what was left for whoever connected, and total what the buyer paid. A refund changes a sale of the past.`
	deals    = `Use is_won and is_lost, because the words of the stages are of each company. The sales of a period are the deals with is_won true by closed_at, and what came in is by created_at: say which one you used. The win rate is won divided by won plus lost, without the open ones. A deal with no closed_at is open.`
	mailings = `Rates are the sum of one column divided by the sum of another: unique_opens or unique_clicks by delivered. Never average the rates of the e-mails. Some mail apps open every message on their own, so opens are more than the people who read: prefer clicks to compare. An e-mail goes on being opened for days after it was sent.`
)

// Guide says how to read the numbers of a service, or nothing.
func Guide(name string) string { return guides[name].text }

// IsSaid tells whether somebody speaks of the service. Message has only lower case words, with a space
// around each one.
func IsSaid(name, message string) bool {
	for _, word := range guides[name].said {
		if strings.Contains(message, " "+word+" ") {
			return true
		}
	}

	return false
}
