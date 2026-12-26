package cells

import (
	"maps"
	"math"
	"slices"
)

// names are the ones of the functions in the languages of the studio, for whoever learned them in
// another spreadsheet.
var names = map[string]string{
	"SOMA": "SUM", "SUMA": "SUM", "SOMME": "SUM",
	"MÉDIA": "AVERAGE", "MEDIA": "AVERAGE", "PROMEDIO": "AVERAGE", "MOYENNE": "AVERAGE", "AVG": "AVERAGE",
	"MÍNIMO": "MIN", "MINIMO": "MIN", "MÁXIMO": "MAX", "MAXIMO": "MAX",
	"CONT.NÚM": "COUNT", "CONT.NUM": "COUNT", "CONTAR": "COUNT", "NB": "COUNT",
	"SE": "IF", "SI": "IF",
	"ARRED": "ROUND", "REDONDEAR": "ROUND", "ARRONDI": "ROUND",
}

type function struct {
	fewest, most int // how many arguments
	apply        func(c *calculator, given []node) any
}

var functions = map[string]function{
	"IF":    {2, 3, choose},
	"ABS":   {1, 1, func(c *calculator, given []node) any { return rounded(c, given, math.Abs) }},
	"ROUND": {1, 2, func(c *calculator, given []node) any { return rounded(c, given, math.Round) }},
	"SUM":   {1, 30, summary(total)},
	"COUNT": {1, 30, summary(func(numbers []float64) any { return float64(len(numbers)) })},
	"AVERAGE": {1, 30, summary(func(numbers []float64) any {
		return calculate("/", total(numbers), float64(len(numbers)))
	})},
	"MIN": {1, 30, summary(func(numbers []float64) any {
		if len(numbers) == 0 {
			return 0.0
		}

		return slices.Min(numbers)
	})},
	"MAX": {1, 30, summary(func(numbers []float64) any {
		if len(numbers) == 0 {
			return 0.0
		}

		return slices.Max(numbers)
	})},
}

// Functions are the names in English.
func Functions() []string { return slices.Sorted(maps.Keys(functions)) }

// call reads what is in the parentheses, up to the last one.
func (p *parser) call(name string) node {
	if known, is := names[name]; is {
		name = known
	}
	function, is := functions[name]
	if !is {
		return p.fail(noName)
	}
	var given []node
	for !p.take(")") {
		if len(given) > 0 && !p.take(",") && !p.take(";") {
			return p.fail(wrong)
		}
		given = append(given, p.comparison())
		if p.why != "" {
			return nil
		}
	}
	if len(given) < function.fewest || len(given) > function.most {
		return p.fail(wrong)
	}

	return func(c *calculator) any { return function.apply(c, given) }
}

// choose only calculates what it gives: =IF(B1=0, 0, A1/B1) never divides by zero.
func choose(c *calculator, given []node) any {
	is, why := number(given[0](c))
	switch {
	case why != "":
		return why
	case is != 0:
		return given[1](c)
	case len(given) == 3:
		return given[2](c)
	}

	return nil
}

func rounded(c *calculator, given []node, round func(float64) float64) any {
	value, why := number(given[0](c))
	if why != "" {
		return why
	}
	by := 1.0
	if len(given) == 2 {
		decimals, why := number(given[1](c))
		if why != "" {
			return why
		}
		by = math.Pow(10, math.Trunc(decimals))
	}

	return round(value*by) / by
}

// summary leaves out the texts and the empty cells of a range, as every spreadsheet does.
func summary(of func(numbers []float64) any) func(*calculator, []node) any {
	return func(c *calculator, given []node) any {
		var numbers []float64
		for _, one := range given {
			value := one(c)
			many, isArea := value.(area)
			if !isArea {
				alone, why := number(value)
				if why != "" {
					return why
				}
				numbers = append(numbers, alone)
			}
			for _, value := range many {
				if number, is := value.(float64); is {
					numbers = append(numbers, number)
				}
			}
		}

		return of(numbers)
	}
}

func total(numbers []float64) any {
	sum := 0.0
	for _, number := range numbers {
		sum += number
	}

	return sum
}
