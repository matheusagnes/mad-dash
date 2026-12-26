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
}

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
