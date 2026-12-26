package kit

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"unicode/utf8"

	"app/engine/model"
	"app/engine/widget"
)

type words struct {
	metrics                 map[model.Aggregation]string
	group, category         string
	buckets                 map[string]string
	include, everything     string
	largest, latest, months string
	in, out, filter         string
	goal                    string
}

var locales = map[string]words{
	"en": {
		metrics: map[model.Aggregation]string{
			model.Count: "row count after filters",
			model.Sum:   "sum of non-null values of %s",
			model.Avg:   "average of non-null values of %s; nulls are excluded from both the sum and count used in the average",
		},
		group: "Grouped by %s (%s)", category: "category", buckets: map[string]string{"month": "month", "day": "day"},
		include: "Include only %s %s %s", everything: "The kit applies no fixed filter.",
		largest: "Shows up to %d groups with the largest values.", latest: "Shows up to %d days with records, newest first.",
		months: "Shows up to %d months with records, newest first.",
		in:     "sum of the values of %s above zero", out: "sum of the values of %s below zero, shown without the sign",
		goal:   "Illustrative target of %v from %s to %s, inclusive, using %s.",
		filter: "Active filters may restrict the rows. Review this definition if you change the calculation.",
	},
	"pt-BR": {
		metrics: map[model.Aggregation]string{
			model.Count: "contagem de linhas após os filtros",
			model.Sum:   "soma dos valores não nulos de %s",
			model.Avg:   "média dos valores não nulos de %s; valores nulos ficam fora da soma e da contagem usadas na média",
		},
		group: "Agrupamento por %s (%s)", category: "categoria", buckets: map[string]string{"month": "mês", "day": "dia"},
		include: "Incluir somente %s %s %s", everything: "O kit não aplica filtro fixo.",
		largest: "Exibe até %d grupos com os maiores valores.", latest: "Exibe até %d dias com registros, do mais recente ao mais antigo.",
		months: "Exibe até %d meses com registros, do mais recente ao mais antigo.",
		in:     "soma dos valores de %s acima de zero", out: "soma dos valores de %s abaixo de zero, sem o sinal",
		goal:   "Meta ilustrativa de %v no período de %s a %s, inclusive, usando %s.",
		filter: "Filtros ativos podem restringir as linhas. Revise esta definição se alterar o cálculo.",
	},
	"es": {
		metrics: map[model.Aggregation]string{
			model.Count: "conteo de filas después de los filtros",
			model.Sum:   "suma de los valores no nulos de %s",
			model.Avg:   "media de los valores no nulos de %s; los nulos se excluyen de la suma y del conteo usados en la media",
		},
		group: "Agrupación por %s (%s)", category: "categoría", buckets: map[string]string{"month": "mes", "day": "día"},
		include: "Incluir solo %s %s %s", everything: "El kit no aplica un filtro fijo.",
		largest: "Muestra hasta %d grupos con los mayores valores.", latest: "Muestra hasta %d días con registros, del más reciente al más antiguo.",
		months: "Muestra hasta %d meses con registros, del más reciente al más antiguo.",
		in:     "suma de los valores de %s por encima de cero", out: "suma de los valores de %s por debajo de cero, sin el signo",
		goal:   "Meta ilustrativa de %v del %s al %s, inclusive, usando %s.",
		filter: "Los filtros activos pueden restringir las filas. Revisa esta definición si cambias el cálculo.",
	},
	"fr": {
		metrics: map[model.Aggregation]string{
			model.Count: "nombre de lignes après les filtres",
			model.Sum:   "somme des valeurs non nulles de %s",
			model.Avg:   "moyenne des valeurs non nulles de %s ; les valeurs nulles ne comptent ni dans la somme ni dans le nombre utilisés pour la moyenne",
		},
		group: "Regroupement par %s (%s)", category: "catégorie", buckets: map[string]string{"month": "mois", "day": "jour"},
		include: "Inclure uniquement %s %s %s", everything: "Le kit n’applique aucun filtre fixe.",
		largest: "Affiche jusqu’à %d groupes avec les plus grandes valeurs.", latest: "Affiche jusqu’à %d jours avec des enregistrements, du plus récent au plus ancien.",
		months: "Affiche jusqu’à %d mois avec des enregistrements, du plus récent au plus ancien.",
		in:     "somme des valeurs de %s supérieures à zéro", out: "somme des valeurs de %s inférieures à zéro, sans le signe",
		goal:   "Objectif illustratif de %v du %s au %s inclus, d’après %s.",
		filter: "Les filtres actifs peuvent restreindre les lignes. Relisez cette définition si vous modifiez le calcul.",
	},
}

// Locales are the languages of the notes.
var Locales = []string{"pt-BR", "en", "es", "fr"}

// Explain tells the readers of a chart how its numbers are made, and who they come from.
func Explain(spec *widget.Spec, definition *model.Definition, locale, source string) (*widget.ReaderNotes, error) {
	notes, err := explain(spec, definition, locale)
	if err != nil {
		return nil, err
	}

	return &widget.ReaderNotes{Definition: notes, Source: strings.TrimSpace(source)}, nil
}

func explain(spec *widget.Spec, definition *model.Definition, locale string) (string, error) {
	const longest = 2000

	text, ok := locales[locale]
	if !ok {
		text = locales["en"]
	}
	labels := map[string]string{}
	for _, field := range definition.Fields {
		labels[field.Name] = field.Label
	}

	var lines []string
	for _, name := range spec.Query.Metrics {
		for _, metric := range definition.Metrics {
			if metric.Name != name {
				continue
			}
			how, of := text.metrics[metric.Agg], metric.Field
			switch metric.Name {
			case in:
				how, of = text.in, value
			case out:
				how, of = text.out, value
			}
			if metric.Agg != model.Count {
				how = fmt.Sprintf(how, labels[of])
			}
			lines = append(lines, metric.Label+": "+how+".")
		}
	}
	for _, dimension := range spec.Query.Dimensions {
		by := text.category
		if dimension.Bucket != "" {
			by = text.buckets[dimension.Bucket]
		}
		lines = append(lines, fmt.Sprintf(text.group, labels[dimension.Field], by)+".")
	}
	for _, filter := range spec.Query.Filters {
		written, err := json.Marshal(filter.Value)
		if err != nil {
			return "", err
		}
		lines = append(lines, fmt.Sprintf(text.include, labels[filter.Field], filter.Op, written)+".")
	}
	if len(spec.Query.Filters) == 0 {
		lines = append(lines, text.everything)
	}
	if limit := spec.Query.Limit; limit > 0 {
		most := text.latest
		if spec.Display.Type == widget.Bar {
			most = text.largest
		} else if spec.Query.Dimensions[0].Bucket == "month" {
			most = text.months
		}
		lines = append(lines, fmt.Sprintf(most, limit))
	}
	if goal := spec.Goal; goal != nil {
		lines = append(lines, fmt.Sprintf(text.goal, goal.Target, goal.From, goal.To, labels[goal.Field]))
	}
	notes := strings.Join(append(lines, text.filter), "\n")
	if utf8.RuneCountInString(notes) > longest {
		return "", refuse("The generated definition is too long. Shorten the metric labels or status value before reviewing the kit.", "readerNotes.definition")
	}

	return notes, nil
}
