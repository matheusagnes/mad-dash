package connector

import "slices"

// All are the connectors, in the order of the screen.
var All = []Connector{
	metaAds{}, googleAds{}, instagram{}, facebookPages{}, analytics{}, searchConsole{}, businessProfile{}, localServices{},
	youtube{}, threads{}, tiktokAds{}, tiktok, linkedinPages, linkedinAds{}, pinterestAds{}, pinterest,
	microsoftAds{}, xAds{}, spotifyAds, chatgptAds, kwaiAds,
	hotmart, kiwify, eduzz, shopify, woocommerce, nuvemshop, olist, magazord, cardapioWeb, repediu, ifood,
	rdCRM, pipedrive, hubspot, kommo, highlevel,
	callrail, twilio, ahrefs, keywordCom,
	rdMarketing, activeCampaign, mailchimp, egoi, klaviyo, hubspotMarketing,
	phonetrack, greatPages, namtab, leaper,
	googleSheets{}, airtable{}, file{}, rest{},
}

// Destinations are the ones that take rows, and give none.
var Destinations = []Connector{sheetsOut{}, bigQueryOut{}}

// Every one, of both kinds.
func Every() []Connector { return slices.Concat(All, Destinations) }

// Find gives nil when there is none with the name.
func Find(name string) Connector {
	all := Every()
	i := slices.IndexFunc(all, func(c Connector) bool { return c.Spec().Name == name })
	if i < 0 {
		return nil
	}

	return all[i]
}

// OAuthOf gives the login of an app, with everything that its connectors have in common, or nil.
func OAuthOf(app string) *OAuth {
	for _, connector := range Every() {
		if login := connector.Spec().Auth.OAuth; login != nil && login.App == app {
			return login
		}
	}

	return nil
}
