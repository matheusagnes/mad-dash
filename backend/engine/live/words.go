package live

import "strings"

type said struct {
	quotes                      map[string]string
	today, tomorrow, wind, rain string
	skies                       map[string]string
}

var languages = map[string]said{
	"pt": {
		quotes: map[string]string{
			"usd": "Dólar (venda)", "eur": "Euro (venda)", "gbp": "Libra (venda)", "selic": "Selic (meta ao ano)", "cdi": "CDI (ao ano)",
			"ipca": "IPCA no mês", "ipca12": "IPCA em 12 meses", "igpm": "IGP-M no mês",
		},
		today: "Hoje", tomorrow: "Amanhã", wind: "vento %s km/h", rain: "%s mm de chuva",
		skies: map[string]string{
			"thunder": "Trovoada", "snow": "Neve", "sleet": "Chuva com neve", "heavyrain": "Chuva forte", "lightrain": "Chuva fraca", "rain": "Chuva",
			"fog": "Neblina", "partlycloudy": "Parcialmente nublado", "cloudy": "Nublado", "fair": "Poucas nuvens", "clearsky": "Céu limpo",
		},
	},
	"en": {
		quotes: map[string]string{
			"usd": "US dollar (selling)", "eur": "Euro (selling)", "gbp": "Pound (selling)", "selic": "Selic (yearly target)", "cdi": "CDI (yearly)",
			"ipca": "IPCA in the month", "ipca12": "IPCA in 12 months", "igpm": "IGP-M in the month",
		},
		today: "Today", tomorrow: "Tomorrow", wind: "wind %s km/h", rain: "%s mm of rain",
		skies: map[string]string{
			"thunder": "Thunder", "snow": "Snow", "sleet": "Sleet", "heavyrain": "Heavy rain", "lightrain": "Light rain", "rain": "Rain",
			"fog": "Fog", "partlycloudy": "Partly cloudy", "cloudy": "Cloudy", "fair": "Fair", "clearsky": "Clear sky",
		},
	},
	"es": {
		quotes: map[string]string{
			"usd": "Dólar (venta)", "eur": "Euro (venta)", "gbp": "Libra (venta)", "selic": "Selic (meta anual)", "cdi": "CDI (anual)",
			"ipca": "IPCA en el mes", "ipca12": "IPCA en 12 meses", "igpm": "IGP-M en el mes",
		},
		today: "Hoy", tomorrow: "Mañana", wind: "viento %s km/h", rain: "%s mm de lluvia",
		skies: map[string]string{
			"thunder": "Tormenta", "snow": "Nieve", "sleet": "Aguanieve", "heavyrain": "Lluvia fuerte", "lightrain": "Lluvia débil", "rain": "Lluvia",
			"fog": "Niebla", "partlycloudy": "Parcialmente nublado", "cloudy": "Nublado", "fair": "Pocas nubes", "clearsky": "Cielo despejado",
		},
	},
	"fr": {
		quotes: map[string]string{
			"usd": "Dollar (vente)", "eur": "Euro (vente)", "gbp": "Livre (vente)", "selic": "Selic (cible annuelle)", "cdi": "CDI (annuel)",
			"ipca": "IPCA du mois", "ipca12": "IPCA sur 12 mois", "igpm": "IGP-M du mois",
		},
		today: "Aujourd’hui", tomorrow: "Demain", wind: "vent %s km/h", rain: "%s mm de pluie",
		skies: map[string]string{
			"thunder": "Orage", "snow": "Neige", "sleet": "Neige fondue", "heavyrain": "Forte pluie", "lightrain": "Pluie faible", "rain": "Pluie",
			"fog": "Brouillard", "partlycloudy": "Partiellement nuageux", "cloudy": "Nuageux", "fair": "Peu nuageux", "clearsky": "Ciel dégagé",
		},
	},
}

func wordsOf(language string) said {
	language, _, _ = strings.Cut(strings.ReplaceAll(language, "_", "-"), "-")
	if words, isKnown := languages[language]; isKnown {
		return words
	}

	return languages["en"]
}

// skies in the order that they are looked for: "heavyrainshowersandthunder_day" is thunder.
var skies = []string{"thunder", "snow", "sleet", "heavyrain", "lightrain", "rain", "fog", "partlycloudy", "cloudy", "fair", "clearsky"}

func (s said) sky(symbol string) string {
	for _, one := range skies {
		if strings.Contains(symbol, one) {
			return s.skies[one]
		}
	}

	return ""
}
