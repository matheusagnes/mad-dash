// Package timezone knows the time zones an organization can choose.
package timezone

import (
	_ "embed"
	"slices"
	"strings"
)

// The names PHP lists, those most used in our markets first.
//
//go:embed identifiers.txt
var list string

var identifiers = strings.Fields(list)

func Identifiers() []string { return slices.Clone(identifiers) }
