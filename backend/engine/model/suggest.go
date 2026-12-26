package model

import (
	"math"
	"strings"
)

// Suggest finds the name somebody probably meant: the nearest one at most three letters
// away, or none.
func Suggest(name string, candidates []string) string {
	best, nearest := "", 4
	for _, candidate := range candidates {
		if math.Abs(float64(len(name)-len(candidate))) >= float64(nearest) {
			continue
		}
		if d := distance(strings.ToLower(name), strings.ToLower(candidate)); d < nearest {
			best, nearest = candidate, d
		}
	}

	return best
}

// distance counts the letters to insert, remove or replace to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := 1
			if a[i] == b[j] {
				cost = 0
			}
			diagonal, row[j+1] = row[j+1], min(row[j+1]+1, row[j]+1, diagonal+cost)
		}
	}

	return row[len(b)]
}
