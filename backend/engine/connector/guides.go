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
	"youtube":               {[]string{"youtube", "canal", "video", "videos"}, `The days are the ones of Los Angeles, and the last three are not whole. Followers is a photo of each day, which began when the account was connected, and YouTube rounds it: for how much a channel grew, use new followers less lost followers. The numbers of a video are of its whole life, on the day when it was published. The views of the days and the ones of the videos are counted at different moments, and do not match.`},
	"threads":               {[]string{"threads"}, `Followers is a photo of each day, which began when the account was connected. The numbers of a post are of its whole life, on the day when it was published, so they do not match the ones of the days. Only the last year of posts is here.`},
	"tiktok":                {[]string{"tiktok", "video", "videos"}, `The network only says how each video is until now, on the day when it was published: there are no views by day. Say so when somebody asks how the views went from one day to another. Followers is a photo of each day, which began when the account was connected.`},
	"tiktok_ads":            {[]string{"tiktok", "ads", "anuncio", "anuncios"}, `A conversion is what each campaign was made for, so the ones of two campaigns may be different things: name the objective. Purchases and leads are of the website, by the attribution of the account, and change for up to 28 days. Never add up reach. The same sale may be counted by another network too.`},
	"cardapio_web":          {[]string{"cardapio", "restaurante", "delivery", "pedidos", "ifood"}, `Only finished orders are counted, by the day when they were made. The channel ifood has the orders that came through that integration: do not add them to another source of iFood. The products add up to less than the days, because the delivery is not a product.`},
	"repediu":               {[]string{"repediu", "restaurante", "delivery", "campanhas", "whatsapp"}, `The table of days has every sale of the restaurant, from campaigns or not. The list of conversions has only the ones that a campaign brought: divide its amount by the spend of the campaigns for the return. An empty number of clicks means that the channel does not measure them, and not zero. The same sale is in the ordering system too: never add the two.`},
	"ifood":                 {[]string{"ifood", "restaurante", "delivery", "pedidos", "repasse", "taxas"}, `Sales are the orders where is_concluded is true: the canceled ones are in the list too. The total is what the store and iFood sold, and net is what is left for the store. In the charges, only the ones where is_in_payout is true change what is paid. In the payouts, only the ones where is_payout is true reached the store: the others are balances and debts. The same sale may also be in the ordering system: never add the two.`},
	"kwai_ads":              {[]string{"kwai", "ads", "anuncio", "anuncios"}, `Conversions are the ones of the goal of each campaign, so they are not compared between campaigns with different goals. A video view is one of 3 seconds.`},
	"microsoft_ads":         {[]string{"microsoft", "bing", "ads", "anuncio", "anuncios"}, `Conversions are the ones of the goals that the account bids for, and arrive for up to 30 days. The same sale may be counted by Google and by Meta too.`},
	"spotify_ads":           {[]string{"spotify", "ads", "anuncio", "anuncios", "audio"}, `The days are in UTC. From 1 to 4 conversions in a day the network does not say the number, and the value is empty: say that it is small, and not that it is zero. How many people heard the ad is not here, for it is never added up between days.`},
	"linkedin_pages":        {[]string{"linkedin", "pagina", "page"}, `The numbers are of the organic posts of the page, not of the ads. Reach is never added up between days. Likes of a day may be negative, when more people took theirs back than gave one. Followers is a photo of each day, which began when the account was connected; what was gained by day goes back a year. The days are in UTC.`},
	"business_profile":      {[]string{"google", "perfil", "mapa", "maps", "negocio", "local"}, `Each account is a place. A view counts a person once a day in each of the four ways to see the profile, so the sum of the four is not a number of people. The last five days are still incomplete.`},
	"local_services":        {[]string{"google", "local", "services", "leads"}, `Count rows for leads, by the day when they came. Only the ones with is_charged true were paid for, and a credit gives the money back. Divide the spend by the charged leads for the cost of one. Health businesses do not have their leads here. The campaigns of Performance Max for local services are in Google Ads, not here.`},
	"linkedin_ads":          {[]string{"linkedin", "ads", "anuncio", "anuncios"}, `Leads are of the forms of the network, and conversions of the website. The engagement has the clicks in it. The numbers of the last days still change, and conversions arrive for up to 30 days. The same sale may be counted by another network too.`},
	"x_ads":                 {[]string{"twitter", "x", "ads", "anuncio", "anuncios"}, `Clicks have the likes and the other taps in them: use link clicks for visits to the site. The network has no purchases here. The spend of the last three days is an estimate.`},
	"chatgpt_ads":           {[]string{"chatgpt", "openai", "ads", "anuncio", "anuncios"}, `Conversions are the goals of each campaign, after a click or a view, and arrive for up to 30 days. The purchase value is of the purchases that the site told the network about. The same sale may be counted by another network too.`},
	"pinterest":             {[]string{"pinterest", "pin", "pins"}, `The network keeps 90 days. The numbers of a pin are of its whole life, on the day when it was made, and do not match the ones of the days. Clicks open the pin, and link clicks go to the site. Followers is a photo of each day, which began when the account was connected.`},
	"pinterest_ads":         {[]string{"pinterest", "ads", "anuncio", "anuncios"}, `Clicks are the ones that went to the site. Purchases and their value count the views too, by the attribution of the account, and arrive for up to 30 days. The network keeps 90 days. The same sale may be counted by another network too.`},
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
	"callrail":              {[]string{"callrail", "ligacao", "ligacoes", "chamadas", "llamadas", "calls"}, `Count rows for calls. An answered call has is_answered true, and a new lead is_first_call true. The answer rate is of the inbound calls only. The judgement of a lead may come days later.`},
	"twilio":                {[]string{"twilio", "sms", "ligacoes", "llamadas", "calls"}, `The table of totals has everything that was spent. The one by service has only the main services, which do not add up to the total. The days are in GMT. Uses are calls in one service and messages in another: never add two services.`},
	"ahrefs":                {[]string{"ahrefs", "seo", "backlinks", "posicao", "posicoes"}, `Visits are an estimate of a whole month made on each day: take the last day of a period, and never add up the days. They do not match Google Analytics nor Search Console, which count what happened. A lower position is better. Compare the average position only with the number of words that have one.`},
	"keyword_com":           {[]string{"keyword", "seo", "posicao", "posicoes", "ranking"}, `Each day has the position of each word. A lower one is better, and it is empty for a word that was not found. Compare the average position only with the number of words that have one. The history begins on the day of the connection.`},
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
