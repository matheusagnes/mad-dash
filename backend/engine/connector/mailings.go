package connector

import (
	"math"
	"strconv"
)

// The tables of the services of e-mail have the same columns, so that two of them can be put side by
// side. A row is an e-mail that was sent to many people, with what became of it until now.

// mailed are the columns of a mailing, each one with where the service has it. The ones without a
// path are not at the service, or are worked out.
func mailed(date Column, others []Column, counts ...string) []Column {
	columns := append([]Column{date}, others...)
	for i := 0; i < len(counts); i += 2 {
		columns = append(columns, Column{Name: counts[i], Type: Integer, From: counts[i+1]})
	}

	return columns
}

// sum adds the numbers of some paths. It is nothing when the record has none of them.
func sum(paths ...string) func(record, item any) any {
	return func(_, item any) any {
		var total any
		for _, path := range paths {
			if number, err := strconv.ParseFloat(plain(At(item, path)), 64); err == nil {
				before, _ := total.(float64)
				total = before + number
			}
		}

		return total
	}
}

// less is what is left of a number after the others are taken from it.
func less(from string, others ...string) func(record, item any) any {
	taken := sum(others...)

	return func(record, item any) any {
		whole, err := strconv.ParseFloat(plain(At(item, from)), 64)
		out, ok := taken(record, item).(float64)
		if err != nil || !ok {
			return nil
		}

		return math.Max(0, whole-out)
	}
}
