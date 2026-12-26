package adhealth

import (
	"strings"

	"app/engine/locale"
	"app/engine/model"
)

// words are in English, Portuguese, Spanish and French.
type words [4]string

var languages = map[string]int{"en": 0, "pt": 1, "es": 2, "fr": 3}

func (w words) in(language string) string {
	return w[languages[language[:min(2, len(language))]]]
}

// said is what a rule tells people: what is wrong, what to do, and what it looks for.
type said struct{ title, advice, looks words }

// Title says what a rule found.
func Title(code, language string) string { return texts[code].title.in(language) }

// Advice says what to do about it.
func Advice(code, language string) string { return texts[code].advice.in(language) }

// Looks says when a rule finds something, for who wants to know how the score is made.
func Looks(code, language string) string { return texts[code].looks.in(language) }

func (s Severity) In(language string) string { return severities[s].in(language) }

// GradeIn is the word of a grade.
func GradeIn(grade, language string) string { return grades[grade].in(language) }

// Label is the name of a figure.
func Label(figure, language string) string { return figures[figure].in(language) }

// Written is a figure as people read it.
func (f Figure) Written(language, currency string) string {
	format := &model.Format{Kind: "number"}
	switch f.Unit {
	case Percent:
		two := 2
		format = &model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: &two}}
	case Money:
		two := 2
		if format.Decimals = &two; currency != "" {
			format = &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: currency}}
		}
	}

	return locale.Of(language).Number(f.Value, format)
}

// Sentence has all the figures of a finding in a line.
func (f *Finding) Sentence(language, currency string) string {
	parts := make([]string, len(f.Evidence))
	for i, figure := range f.Evidence {
		parts[i] = Label(figure.Name, language) + ": " + figure.Written(language, currency)
	}

	return strings.Join(parts, " · ")
}

var severities = map[Severity]words{
	High:   {"High", "Alta", "Alta", "Haute"},
	Medium: {"Medium", "Média", "Media", "Moyenne"},
	Low:    {"Low", "Baixa", "Baja", "Basse"},
}

var grades = map[string]words{
	"good": {"Good", "Boa", "Buena", "Bonne"},
	"fair": {"Needs attention", "Pede atenção", "Requiere atención", "À surveiller"},
	"poor": {"Poor", "Ruim", "Mala", "Mauvaise"},
}

var figures = map[string]words{
	Spend:          {"Spend", "Investimento", "Inversión", "Dépenses"},
	SpendWeek:      {"Spend in 7 days", "Investimento em 7 dias", "Inversión en 7 días", "Dépenses sur 7 jours"},
	SpendUsual:     {"Spend in a usual week", "Investimento de uma semana comum", "Inversión de una semana habitual", "Dépenses d’une semaine habituelle"},
	Results:        {"Results", "Resultados", "Resultados", "Résultats"},
	ResultsBefore:  {"Results in the 21 days before", "Resultados nos 21 dias anteriores", "Resultados en los 21 días anteriores", "Résultats des 21 jours précédents"},
	ResultsWeek:    {"Results in 7 days", "Resultados em 7 dias", "Resultados en 7 días", "Résultats sur 7 jours"},
	Cost:           {"Cost per result", "Custo por resultado", "Costo por resultado", "Coût par résultat"},
	CostBefore:     {"In the 28 days before", "Nos 28 dias anteriores", "En los 28 días anteriores", "Sur les 28 jours précédents"},
	CostOfAll:      {"Cost per result of the account", "Custo por resultado da conta", "Costo por resultado de la cuenta", "Coût par résultat du compte"},
	ClickRate:      {"Clicks per impression in 14 days", "Cliques por impressão em 14 dias", "Clics por impresión en 14 días", "Clics par impression sur 14 jours"},
	ClickRateWas:   {"In the 14 days before", "Nos 14 dias anteriores", "En los 14 días anteriores", "Sur les 14 jours précédents"},
	ClickCost:      {"Cost per click", "Custo por clique", "Costo por clic", "Coût par clic"},
	ClickCostWas:   {"In the 28 days before", "Nos 28 dias anteriores", "En los 28 días anteriores", "Sur les 28 jours précédents"},
	Value:          {"Value of the results", "Valor dos resultados", "Valor de los resultados", "Valeur des résultats"},
	DaysWithoutAds: {"Days without ads", "Dias sem anúncios", "Días sin anuncios", "Jours sans annonces"},
}

var texts = map[string]said{
	"no_ads_running": {
		title: words{"No ad is running", "Nenhum anúncio está no ar", "No hay ningún anuncio activo", "Aucune annonce n’est diffusée"},
		advice: words{
			"Look for a payment that was refused, a budget that ended or ads that were rejected. If it was on purpose, there is nothing to do.",
			"Veja se um pagamento foi recusado, se a verba acabou ou se os anúncios foram reprovados. Se foi de propósito, não há o que fazer.",
			"Compruebe si se rechazó un pago, si se acabó el presupuesto o si se rechazaron los anuncios. Si fue a propósito, no hay nada que hacer.",
			"Vérifiez si un paiement a été refusé, si le budget est épuisé ou si les annonces ont été rejetées. Si c’est voulu, il n’y a rien à faire.",
		},
		looks: words{
			"The account spent in the last 28 days, and nothing in the last 3.",
			"A conta investiu nos últimos 28 dias, e nada nos últimos 3.",
			"La cuenta invirtió en los últimos 28 días, y nada en los últimos 3.",
			"Le compte a dépensé au cours des 28 derniers jours, et rien au cours des 3 derniers.",
		},
	},
	"results_not_measured": {
		title: words{"The network counts no result", "A rede não conta nenhum resultado", "La red no cuenta ningún resultado", "Le réseau ne compte aucun résultat"},
		advice: words{
			"Set up the tag or the pixel of the network in the site, or choose which conversions it counts. Messages and calls may not be counted here.",
			"Instale a tag ou o pixel da rede no site, ou escolha quais conversões ela conta. Mensagens e ligações podem não ser contadas aqui.",
			"Instale la etiqueta o el píxel de la red en el sitio, o elija qué conversiones cuenta. Es posible que los mensajes y las llamadas no se cuenten aquí.",
			"Installez la balise ou le pixel du réseau sur le site, ou choisissez les conversions qu’il compte. Les messages et les appels peuvent ne pas être comptés ici.",
		},
		looks: words{
			"There is spend, a campaign that is after results, and none in 56 days.",
			"Há investimento, uma campanha que busca resultados, e nenhum em 56 dias.",
			"Hay inversión, una campaña que busca resultados, y ninguno en 56 días.",
			"Il y a des dépenses, une campagne qui vise des résultats, et aucun en 56 jours.",
		},
	},
	"results_stopped": {
		title: words{"The results stopped arriving", "Os resultados pararam de chegar", "Los resultados dejaron de llegar", "Les résultats n’arrivent plus"},
		advice: words{
			"See if the page of the ads opens and if the tag or the pixel is still in the site. Pause the campaigns until it is mended.",
			"Veja se a página dos anúncios abre e se a tag ou o pixel continua no site. Pause as campanhas até resolver.",
			"Compruebe que la página de los anuncios se abre y que la etiqueta o el píxel sigue en el sitio. Pause las campañas hasta resolverlo.",
			"Vérifiez que la page des annonces s’ouvre et que la balise ou le pixel est toujours sur le site. Mettez les campagnes en pause en attendant.",
		},
		looks: words{
			"No result in 7 days, at least 10 in the 21 days before, and at least half of the usual spend.",
			"Nenhum resultado em 7 dias, pelo menos 10 nos 21 dias anteriores, e pelo menos metade do investimento comum.",
			"Ningún resultado en 7 días, al menos 10 en los 21 días anteriores, y al menos la mitad de la inversión habitual.",
			"Aucun résultat en 7 jours, au moins 10 dans les 21 jours précédents, et au moins la moitié des dépenses habituelles.",
		},
	},
	"campaign_without_results": {
		title: words{"A campaign spends and brings no result", "Uma campanha gasta e não traz resultado", "Una campaña gasta y no trae resultados", "Une campagne dépense sans résultat"},
		advice: words{
			"Pause it, or change its audience and its ads. If its results are messages or calls, which may not be counted here, leave it.",
			"Pause a campanha, ou troque o público e os anúncios. Se os resultados dela são mensagens ou ligações, que podem não ser contadas aqui, deixe como está.",
			"Páusela, o cambie su público y sus anuncios. Si sus resultados son mensajes o llamadas, que quizá no se cuenten aquí, déjela.",
			"Mettez-la en pause, ou changez son audience et ses annonces. Si ses résultats sont des messages ou des appels, qui peuvent ne pas être comptés ici, laissez-la.",
		},
		looks: words{
			"It spent what 3 results of the account cost, and brought none in 28 days.",
			"Ela gastou o que custam 3 resultados da conta, e não trouxe nenhum em 28 dias.",
			"Gastó lo que cuestan 3 resultados de la cuenta, y no trajo ninguno en 28 días.",
			"Elle a dépensé le coût de 3 résultats du compte, sans en apporter aucun en 28 jours.",
		},
	},
	"cost_per_result_rose": {
		title: words{"Each result costs more than before", "Cada resultado custa mais que antes", "Cada resultado cuesta más que antes", "Chaque résultat coûte plus qu’avant"},
		advice: words{
			"See which campaign got more expensive, and change its ads or its audience before you spend more.",
			"Veja qual campanha encareceu, e troque os anúncios ou o público dela antes de investir mais.",
			"Vea qué campaña se encareció, y cambie sus anuncios o su público antes de invertir más.",
			"Voyez quelle campagne est devenue plus chère, et changez ses annonces ou son audience avant de dépenser plus.",
		},
		looks: words{
			"30% more than in the 28 days before, with at least 10 results in each period. From 60% on it is high.",
			"30% a mais que nos 28 dias anteriores, com pelo menos 10 resultados em cada período. A partir de 60% é alta.",
			"30% más que en los 28 días anteriores, con al menos 10 resultados en cada período. A partir del 60% es alta.",
			"30 % de plus que sur les 28 jours précédents, avec au moins 10 résultats par période. À partir de 60 %, elle est haute.",
		},
	},
	"campaign_costs_more": {
		title: words{"The results of a campaign cost twice the ones of the account", "Os resultados de uma campanha custam o dobro dos da conta", "Los resultados de una campaña cuestan el doble que los de la cuenta", "Les résultats d’une campagne coûtent le double de ceux du compte"},
		advice: words{
			"Move part of its budget to the campaigns that bring results for less, or change its ads. If its results are worth more, leave it.",
			"Passe parte da verba para as campanhas que trazem resultado por menos, ou troque os anúncios. Se os resultados dela valem mais, deixe como está.",
			"Pase parte de su presupuesto a las campañas que traen resultados por menos, o cambie sus anuncios. Si sus resultados valen más, déjela.",
			"Déplacez une partie de son budget vers les campagnes moins chères, ou changez ses annonces. Si ses résultats valent plus, laissez-la.",
		},
		looks: words{
			"Twice the cost per result of the account, with at least 5 results and 10% of the spend.",
			"O dobro do custo por resultado da conta, com pelo menos 5 resultados e 10% do investimento.",
			"El doble del costo por resultado de la cuenta, con al menos 5 resultados y el 10% de la inversión.",
			"Le double du coût par résultat du compte, avec au moins 5 résultats et 10 % des dépenses.",
		},
	},
	"cost_per_click_rose": {
		title: words{"Each click costs more than before", "Cada clique custa mais que antes", "Cada clic cuesta más que antes", "Chaque clic coûte plus qu’avant"},
		advice: words{
			"Try other ads and a wider audience. A date with many advertisers also makes it rise.",
			"Teste outros anúncios e um público maior. Uma data com muitos anunciantes também faz subir.",
			"Pruebe otros anuncios y un público más amplio. Una fecha con muchos anunciantes también lo hace subir.",
			"Essayez d’autres annonces et une audience plus large. Une période avec beaucoup d’annonceurs le fait aussi monter.",
		},
		looks: words{
			"40% more than in the 28 days before, with at least 100 clicks in each period, in an account without results.",
			"40% a mais que nos 28 dias anteriores, com pelo menos 100 cliques em cada período, em uma conta sem resultados.",
			"40% más que en los 28 días anteriores, con al menos 100 clics en cada período, en una cuenta sin resultados.",
			"40 % de plus que sur les 28 jours précédents, avec au moins 100 clics par période, dans un compte sans résultats.",
		},
	},
	"click_rate_fell": {
		title: words{"Fewer people click on a campaign", "Menos gente clica em uma campanha", "Menos personas hacen clic en una campaña", "Moins de gens cliquent sur une campagne"},
		advice: words{
			"People may be tired of its ads. Change the picture, the video or the text.",
			"O público pode ter se cansado dos anúncios. Troque a imagem, o vídeo ou o texto.",
			"El público puede haberse cansado de los anuncios. Cambie la imagen, el vídeo o el texto.",
			"Le public s’est peut-être lassé de ses annonces. Changez l’image, la vidéo ou le texte.",
		},
		looks: words{
			"30% fewer clicks per impression than in the 14 days before, with at least 5,000 impressions in each period and 10% of the spend.",
			"30% menos cliques por impressão que nos 14 dias anteriores, com pelo menos 5.000 impressões em cada período e 10% do investimento.",
			"30% menos clics por impresión que en los 14 días anteriores, con al menos 5.000 impresiones en cada período y el 10% de la inversión.",
			"30 % de clics par impression en moins que sur les 14 jours précédents, avec au moins 5 000 impressions par période et 10 % des dépenses.",
		},
	},
	"sells_less_than_it_spends": {
		title: words{"The results are worth less than the spend", "Os resultados valem menos que o investimento", "Los resultados valen menos que la inversión", "Les résultats valent moins que les dépenses"},
		advice: words{
			"Compare with the sales of the shop: the network may not count all of them. If it is right, lower the budget of the campaigns that sell the least.",
			"Compare com as vendas da loja: a rede pode não contar todas. Se estiver certo, reduza a verba das campanhas que menos vendem.",
			"Compare con las ventas de la tienda: la red puede no contarlas todas. Si es correcto, reduzca el presupuesto de las campañas que menos venden.",
			"Comparez avec les ventes de la boutique : le réseau peut ne pas toutes les compter. Si c’est exact, réduisez le budget des campagnes qui vendent le moins.",
		},
		looks: words{
			"The value that the network counted is under the spend, with at least 10 results in 28 days.",
			"O valor que a rede contou é menor que o investimento, com pelo menos 10 resultados em 28 dias.",
			"El valor que contó la red es menor que la inversión, con al menos 10 resultados en 28 días.",
			"La valeur comptée par le réseau est inférieure aux dépenses, avec au moins 10 résultats en 28 jours.",
		},
	},
	"spend_jumped": {
		title: words{"The account spends much more than usual", "A conta está gastando bem mais que o comum", "La cuenta gasta mucho más de lo habitual", "Le compte dépense bien plus que d’habitude"},
		advice: words{
			"Check that somebody raised the budget on purpose.",
			"Confira se alguém aumentou a verba de propósito.",
			"Compruebe que alguien aumentó el presupuesto a propósito.",
			"Vérifiez que quelqu’un a augmenté le budget volontairement.",
		},
		looks: words{
			"50% more in 7 days than in a week of the 3 before.",
			"50% a mais em 7 dias que em uma semana das 3 anteriores.",
			"50% más en 7 días que en una semana de las 3 anteriores.",
			"50 % de plus en 7 jours que sur une semaine des 3 précédentes.",
		},
	},
}
