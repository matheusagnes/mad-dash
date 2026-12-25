package result

import (
	"math"
	"regexp"
)

// Names that tell what the numbers of a column are, in English and Portuguese.
var (
	keyName = regexp.MustCompile(`(?i)(^|_)(id|uuid|ulid|guid|code|zip)$|^(cpf|cnpj|cep)$|^(postal|phone)|_phone$`)

	calendarName = regexp.MustCompile(`(?i)(^|_)(year|ano|month|mes|day|dia|week|semana|quarter|trimestre|hour|hora|period|periodo)$` +
		`|^(years|anos|anio|yr|months|meses|days|dias|weeks|semanas|quarters|semester|semestre|hours|horas|minute|minuto|second|segundo|weekday|dow|doy)$`)

	ratioName = regexp.MustCompile(`(?i)rate|ratio|percent|pct|taxa|margin|margem|share|convers[aã]o|conversion`)

	// The short ones are inside other words: arr in arrival, fee in coffee.
	moneyName = regexp.MustCompile(`(?i)total|amount|valor|revenue|receita|faturamento|price|pre[cç]o|cost|custo|sales|venda|balance|saldo|tarifa` +
		`|imposto|discount|desconto|profit|lucro|spend|budget|or[cç]amento|payment|pagamento|salary|sal[aá]rio` +
		`|(^|[^a-z])(tax|fee|mrr|arr|gmv|ticket)([^a-z]|$)`)

	measureName = regexp.MustCompile(`(?i)value|qty|quantity|quantidade|fee|tax|rate|ratio|percent|pct|score|average|m[eé]dia` +
		`|weight|peso|height|altura|temperature|latitude|longitude|^(lat|lng|lon)$`)
)

// Meaning is the semantic type a column of numbers gets when nobody chose one: "percent",
// "currency", "quantity", or empty when nothing proves that they measure something. Left
// as it is, a large number is a little harder to read; the year 2,026 is wrong.
func Meaning(name string, t Type, rows [][]any, column int) string {
	if t != Number || name == "" || keyName.MatchString(name) || calendarName.MatchString(name) {
		return ""
	}
	numbers := sample(rows, column)
	if len(numbers) == 0 {
		return ""
	}

	fractions, years, ratios := true, true, true
	for _, n := range numbers {
		fractions = fractions && n != math.Floor(n)
		years = years && n >= 1000 && n <= 9999
		ratios = ratios && n >= 0 && n <= 1
	}
	money := moneyName.MatchString(name)
	if !fractions && (years || !money && !measureName.MatchString(name)) {
		return ""
	}

	switch {
	case ratios && ratioName.MatchString(name):
		return "percent"
	case money:
		return "currency"
	}

	return "quantity"
}

const sampleSize = 200

func sample(rows [][]any, column int) []float64 {
	var numbers []float64
	for _, row := range rows {
		switch n := row[column].(type) {
		case int64:
			numbers = append(numbers, float64(n))
		case float64:
			numbers = append(numbers, n)
		}
		if len(numbers) == sampleSize {
			break
		}
	}

	return numbers
}
