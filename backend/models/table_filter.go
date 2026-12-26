package models

import (
	"regexp"
	"slices"
	"strings"
)

// TableFilter chooses the tables of a source that people see, by names where * is any text. It is
// for order: whoever writes SQL still reads the others.
type TableFilter struct {
	Only   []string `json:"only"` // all of them when it is empty
	Except []string `json:"except"`
}

// Keeps tells whether a table is shown. The case of the letters does not matter.
func (f TableFilter) Keeps(table string) bool {
	named := func(pattern string) bool {
		written := strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*")

		return regexp.MustCompile("(?is)^" + written + "$").MatchString(table)
	}

	return (len(f.Only) == 0 || slices.ContainsFunc(f.Only, named)) && !slices.ContainsFunc(f.Except, named)
}
